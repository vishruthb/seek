package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	projectctx "seek/internal/context"
	historypkg "seek/internal/history"
	llmpkg "seek/internal/llm"
	searchpkg "seek/internal/search"
)

type fakeSearchProvider struct {
	calls   []searchCall
	results map[string][]searchpkg.SearchResult
	err     error
}

type searchCall struct {
	Query      string
	MaxResults int
}

func (f *fakeSearchProvider) Search(ctx context.Context, query string, maxResults int) ([]searchpkg.SearchResult, error) {
	f.calls = append(f.calls, searchCall{Query: query, MaxResults: maxResults})
	return append([]searchpkg.SearchResult(nil), f.results[query]...), f.err
}

type fakeLLMProvider struct {
	name      string
	calls     [][]llmpkg.Message
	responses map[string]string
	err       error
}

func (f *fakeLLMProvider) StreamChat(ctx context.Context, messages []llmpkg.Message, onDelta llmpkg.StreamCallback) (string, error) {
	f.calls = append(f.calls, append([]llmpkg.Message(nil), messages...))
	if f.err != nil {
		return "", f.err
	}
	response := f.responses[extractQuestion(messages[len(messages)-1].Content)]
	if onDelta != nil {
		onDelta(llmpkg.Delta{Reasoning: "thinking"})
		mid := len(response) / 2
		onDelta(llmpkg.Delta{Content: response[:mid]})
		onDelta(llmpkg.Delta{Content: response[mid:]})
	}
	return response, nil
}

func (f *fakeLLMProvider) Name() string { return f.name }

func extractQuestion(payload string) string {
	const marker = "Question: "
	if idx := strings.LastIndex(payload, marker); idx >= 0 {
		return strings.TrimSpace(payload[idx+len(marker):])
	}
	return strings.TrimSpace(payload)
}

func newTestModel(t *testing.T, cfg Config, search *fakeSearchProvider, llm *fakeLLMProvider, opts ModelOptions) *model {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	m := NewModelWithOptions(cfg, "", search, llm, opts)
	// A blinking cursor's focus command sleeps half a second; drive runs
	// commands synchronously.
	for _, input := range []*textinput.Model{&m.input, &m.find, &m.edit} {
		input.Cursor.SetMode(cursor.CursorStatic)
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return m
}

var printLineType = reflect.TypeOf(tea.Println("x")())

// drive runs cmd and every command it produces, synchronously, and returns
// what inline mode printed to scrollback.
func drive(m *model, cmd tea.Cmd) string {
	var printed strings.Builder
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		cmd, queue = queue[0], queue[1:]
		if cmd == nil {
			continue
		}
		msg := cmd()
		if msg == nil {
			continue
		}
		value := reflect.ValueOf(msg)
		switch {
		case value.Type() == printLineType:
			printed.WriteString(value.Field(0).String() + "\n")
			continue
		case value.Kind() == reflect.Slice && value.Type().Elem() == reflect.TypeOf(tea.Cmd(nil)):
			for i := 0; i < value.Len(); i++ {
				queue = append(queue, value.Index(i).Interface().(tea.Cmd))
			}
			continue
		}
		switch msg.(type) {
		case tea.QuitMsg, flashClearMsg, releaseCheckMsg:
			continue
		}
		if name := value.Type().String(); strings.Contains(name, "spinner.") || strings.Contains(name, "cursor.") {
			continue
		}
		_, next := m.Update(msg)
		queue = append(queue, next)
	}
	return printed.String()
}

func ask(t *testing.T, m *model, query string) string {
	t.Helper()
	return drive(m, m.beginQuery(query))
}

func TestQueryLifecycleKeepsSourcesSeparateAndCarriesHistory(t *testing.T) {
	search := &fakeSearchProvider{results: map[string][]searchpkg.SearchResult{
		"what is a transformer":                            {{Title: "Attention Is All You Need", URL: "https://example.com/paper", Content: "Transformers use self-attention.", Score: 0.9}},
		"what is a transformer what about attention heads": {{Title: "Attention Heads", URL: "https://example.com/heads", Content: "Heads attend.", Score: 0.8}},
	}}
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{
		"what is a transformer":      "A transformer is a sequence model built around self-attention [1].\n\n## Sources\n- https://example.com/paper",
		"what about attention heads": "Attention heads track different token relationships in parallel [1].",
	}}
	m := newTestModel(t, DefaultConfig(), search, llm, ModelOptions{})

	printed := stripANSI(ask(t, m, "what is a transformer"))
	if m.busy() || len(m.turns) != 1 || len(m.turns[0].Sources) != 1 {
		t.Fatalf("expected one finished turn with a source, got busy=%v turns=%d", m.busy(), len(m.turns))
	}
	for _, want := range []string{"› what is a transformer", "self-attention [1].", "[1] Attention Is All You Need", "example.com"} {
		if !strings.Contains(printed, want) {
			t.Fatalf("expected %q in scrollback:\n%s", want, printed)
		}
	}
	if strings.Contains(printed, "## Sources") || strings.Contains(m.composeTranscript(), "## Sources") {
		t.Fatalf("the model's own sources section must be stripped:\n%s", printed)
	}

	printed = stripANSI(ask(t, m, "what about attention heads"))
	if strings.Contains(printed, "what is a transformer") {
		t.Fatalf("earlier turns must not print twice:\n%s", printed)
	}
	second := llm.calls[1]
	if len(second) != 4 || second[1].Content != "what is a transformer" || strings.Contains(second[2].Content, "## Sources") {
		t.Fatalf("expected sanitized history in the follow-up request, got %#v", second)
	}
	if !strings.Contains(second[3].Content, "Attention Heads") || !m.turns[1].IsFollowUp {
		t.Fatalf("expected fresh search context on the follow-up, got %#v", second[3])
	}
}

func TestQueryLifecycleIncludesAttachedFileContext(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	search := &fakeSearchProvider{results: map[string][]searchpkg.SearchResult{}}
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"explain @[main.go]": "It is an empty main [1]."}}
	m := newTestModel(t, DefaultConfig(), search, llm, ModelOptions{WorkingDir: dir})

	printed := stripANSI(ask(t, m, "explain @[main.go]"))
	if len(search.calls) != 1 || search.calls[0].Query != "explain main.go" {
		t.Fatalf("expected attachment-free search query, got %#v", search.calls)
	}
	if !strings.Contains(llm.calls[0][len(llm.calls[0])-1].Content, "func main() {}") {
		t.Fatalf("expected file contents in the prompt")
	}
	if !strings.Contains(printed, "with main.go") {
		t.Fatalf("expected the attachment under the question:\n%s", printed)
	}
}

func TestPipedQueryCarriesCommandOutput(t *testing.T) {
	search := &fakeSearchProvider{results: map[string][]searchpkg.SearchResult{}}
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{}}
	m := newTestModel(t, DefaultConfig(), search, llm, ModelOptions{})
	input := preparePipedInput("./main.go:42:15: cannot use x (variable of type string) as int value in assignment\n", "")
	printed := stripANSI(drive(m, m.beginPipedQuery(input)))
	if !strings.Contains(printed, "piped input (1 line)") || !strings.Contains(printed, "cannot use x") {
		t.Fatalf("expected piped input summary:\n%s", printed)
	}
	m.turns = append(m.turns, Turn{Query: "how do I fix it"})
	history := m.conversationHistory()
	if len(history) == 0 || !strings.Contains(history[0].Content, "Command output:") || !strings.Contains(history[0].Content, "./main.go:42:15") {
		t.Fatalf("expected piped output in follow-up history, got %#v", history)
	}
}

// Streaming never prints a block that the finished answer would change: for
// every cut point, what streaming printed plus what completion printed equals
// the one-shot output.
func TestInlineStreamingPrintsOnlyFinalBlocks(t *testing.T) {
	answer := "Intro paragraph [1].\n\n- item one\n- item two\n\n  nested continuation\n\n```go\nfmt.Println(1)\n\nfmt.Println(2)\n```\n\nClosing line.\n\n**Sources:**\n- https://example.com/a\n- https://example.com/b"
	var want string
	for cut := 0; cut <= len(answer); cut++ {
		m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "x"}, ModelOptions{})
		m.turns, m.printed = []Turn{{Query: "q"}}, []printState{{}}
		m.phase = phaseWriting
		m.turns[0].Response = answer[:cut]
		// Each collect is one tea.Println, which ends the text with a newline.
		printed := func() string {
			if out := m.collectInline(false); out != "" {
				return stripANSI(out) + "\n"
			}
			return ""
		}
		streamed := printed()
		m.turns[0].Response = answer
		m.phase = phaseIdle
		whole := streamed + printed()
		if cut == 0 {
			want = whole
		}
		if whole != want {
			t.Fatalf("cut %d: streamed output diverged\n--- got\n%s\n--- want\n%s", cut, whole, want)
		}
	}
	if strings.Contains(want, "Sources:") || strings.Contains(want, "example.com/a") {
		t.Fatalf("model-written sources leaked into scrollback:\n%s", want)
	}
}

func TestStreamErrorShowsRetryAndRetryReruns(t *testing.T) {
	llm := &fakeLLMProvider{name: "fake/model", err: errors.New("upstream down"), responses: map[string]string{"q": "fixed"}}
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, llm, ModelOptions{})
	printed := stripANSI(ask(t, m, "q"))
	if !strings.Contains(printed, "upstream down") || !strings.Contains(printed, "ctrl+r to retry") {
		t.Fatalf("expected the error in scrollback:\n%s", printed)
	}
	llm.err = nil
	drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlR}))
	if len(m.turns) != 1 || m.turns[0].Response != "fixed" || m.turns[0].Error != "" {
		t.Fatalf("expected retry to replace the failed turn, got %#v", m.turns)
	}
}

func TestFullscreenToggleAndReaderKeys(t *testing.T) {
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"q": strings.Repeat("line of answer text.\n\n", 40)}}
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, llm, ModelOptions{})
	ask(t, m, "q")
	drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlO}))
	if !m.fullscreen || m.focus != focusInput || len(m.reader.lines) == 0 {
		t.Fatalf("expected full screen with the input focused, got fullscreen=%v focus=%v", m.fullscreen, m.focus)
	}
	assertViewFits(t, m.View(), m.width, m.height)
	m.reader.Top()
	m.handleKey(tea.KeyMsg{Type: tea.KeyDown})
	if m.reader.offset != 1 || m.input.Value() != "" {
		t.Fatalf("expected down to scroll the reader, offset=%d input=%q", m.reader.offset, m.input.Value())
	}
	// esc opens reader mode, where single letters scroll.
	m.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	if m.focus != focusReader {
		t.Fatalf("expected esc on an empty input to open reader mode, focus=%v", m.focus)
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if m.reader.offset != 2 {
		t.Fatalf("expected j to scroll, offset=%d", m.reader.offset)
	}
	drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}}))
	if m.fullscreen || m.quitting || m.focus != focusInput {
		t.Fatalf("q in a reader opened from inline should return to inline, got fullscreen=%v quitting=%v", m.fullscreen, m.quitting)
	}
}

func TestFindInReaderMarksMatches(t *testing.T) {
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"q": "alpha line\n\nbeta line\n\nalpha again"}}
	cfg := DefaultConfig()
	cfg.Display = "fullscreen"
	m := newTestModel(t, cfg, &fakeSearchProvider{}, llm, ModelOptions{})
	ask(t, m, "q")
	m.focus = focusReader
	m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	for _, r := range "alpha" {
		m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.findMatches) != 2 || m.focus != focusReader {
		t.Fatalf("expected two matches, got %v", m.findMatches)
	}
	if !strings.Contains(stripANSI(m.statusLine(100)), "1/2") {
		t.Fatalf("expected match counter in status: %q", stripANSI(m.statusLine(100)))
	}
}

func TestEscStopsStreamingAndKeepsPartialAnswer(t *testing.T) {
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "x"}, ModelOptions{})
	m.startTurn(Turn{Query: "q"}, false)
	m.phase = phaseWriting
	m.turns[0].Response = "partial"
	m.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	if m.busy() || m.turns[0].Response != "partial" {
		t.Fatalf("expected esc to stop and keep the partial answer, got %#v", m.turns[0])
	}
}

func TestUpRecallsLastQuestion(t *testing.T) {
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "x", responses: map[string]string{"first q": "a"}}, ModelOptions{})
	ask(t, m, "first q")
	m.handleKey(tea.KeyMsg{Type: tea.KeyUp})
	if m.input.Value() != "first q" {
		t.Fatalf("expected recall, got %q", m.input.Value())
	}
}

func TestSlashSuggestionsNavigateAndAccept(t *testing.T) {
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "fake/model"}, ModelOptions{})
	m.setInput("/")
	m.handleKey(tea.KeyMsg{Type: tea.KeyDown})
	m.handleKey(tea.KeyMsg{Type: tea.KeyDown})
	m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if got := m.input.Value(); got != "/"+slashCommands()[2].Name+" " {
		t.Fatalf("expected enter to accept the highlighted command, got %q", got)
	}

	m.setInput("/mode ")
	if m.suggest.mode != suggestArg || len(m.suggest.items) == 0 || m.suggest.items[0].Value != "concise" {
		t.Fatalf("expected mode values, got %#v", m.suggest)
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyDown})
	m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if got := m.input.Value(); got != "/mode learning" {
		t.Fatalf("expected value insertion, got %q", got)
	}
}

// Enter on a command name completes it. It never swaps a fully typed name
// for a longer one, and never runs a command that still needs its argument.
func TestEnterCompletesCommandsWithoutErrors(t *testing.T) {
	newModel := func() *model {
		m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "fake/model"}, ModelOptions{})
		m.Init()
		return m
	}
	enter := func(m *model) { drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})) }

	// "/mode" is a whole name, so it is highlighted ahead of /model.
	m := newModel()
	typeText(m, "/mode")
	if got := m.suggest.items[m.suggest.index].Value; got != "mode" {
		t.Fatalf("typing /mode should highlight /mode, got /%s", got)
	}
	enter(m)
	if m.input.Value() != "/mode " || m.suggest.mode != suggestArg || len(m.suggest.items) == 0 {
		t.Fatalf("enter on /mode should list its styles, got %q with %d suggestions", m.input.Value(), len(m.suggest.items))
	}
	if m.flashKind == "error" {
		t.Fatalf("enter on /mode should not report an error, got %q", m.flashText)
	}
	enter(m)
	enter(m)
	if m.config.OutputFormat != "concise" || m.input.Value() != "" {
		t.Fatalf("two more enters should pick and run the first style, got format %q and input %q", m.config.OutputFormat, m.input.Value())
	}

	// A prefix still completes to the first match.
	m = newModel()
	typeText(m, "/mod")
	enter(m)
	if m.input.Value() != "/model " {
		t.Fatalf("enter on /mod should complete to /model, got %q", m.input.Value())
	}

	// A command that needs an argument is not run bare, typed with or
	// without the space, even when it has nothing to list.
	for _, typed := range []string{"/model", "/model "} {
		m = newModel()
		typeText(m, typed)
		enter(m)
		if m.input.Value() != "/model " || m.flashKind == "error" {
			t.Fatalf("enter on %q should keep %q and not report an error, got %q and %q (%s)", typed, "/model ", m.input.Value(), m.flashText, m.flashKind)
		}
	}

	// A command whose argument is optional still runs bare.
	m = newModel()
	typeText(m, "/context")
	enter(m)
	if m.input.Value() != "" {
		t.Fatalf("enter on /context should run it, got %q left in the input", m.input.Value())
	}
}

func TestAttachmentSuggestionsInsertSelectedFile(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"alpha.go", "beta.go"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("package main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "fake/model"}, ModelOptions{WorkingDir: dir})
	m.setInput("review @[")
	m.handleKey(tea.KeyMsg{Type: tea.KeyDown})
	m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if got := m.input.Value(); got != "review @[beta.go] " {
		t.Fatalf("expected file suggestion to be inserted, got %q", got)
	}
}

func TestExitAndNewCommands(t *testing.T) {
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "fake/model", responses: map[string]string{"q": "a"}}, ModelOptions{})
	if cmd := m.runSlashCommand("/exit"); cmd == nil || !m.quitting {
		t.Fatalf("expected /exit to quit")
	}
	m.quitting = false
	ask(t, m, "q")
	gen := m.generation
	drive(m, m.runSlashCommand("/new"))
	if len(m.turns) != 0 || m.generation == gen || m.focus != focusInput {
		t.Fatalf("expected a fresh chat, got %d turns", len(m.turns))
	}
}

func TestToggleAndModePersistOnlyTheirSetting(t *testing.T) {
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "fake/model"}, ModelOptions{})
	t.Setenv("TAVILY_API_KEY", "tvly-secret-from-env")
	m.config.TavilyAPIKey = "tvly-secret-from-env"
	drive(m, m.runSlashCommand("/toggle"))
	drive(m, m.runSlashCommand("/mode learning"))
	written, err := os.ReadFile(ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(written), "tvly-secret-from-env") {
		t.Fatalf("an env secret was persisted:\n%s", written)
	}
	cfg, _ := loadConfigFile(ConfigPath())
	if cfg.OutputFormat != "learning" || cfg.Theme != m.config.Theme {
		t.Fatalf("expected theme and mode saved, got %+v", cfg)
	}
}

func TestContextCommandShowsAndToggles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/test\nrequire github.com/go-chi/chi/v5 v5.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "fake/model"}, ModelOptions{ProjectContext: projectctx.DetectContext(dir), WorkingDir: dir})
	m.runSlashCommand("/context")
	if !strings.Contains(m.overlay, "Go project using chi") {
		t.Fatalf("expected context overlay, got %q", m.overlay)
	}
	m.runSlashCommand("/context off")
	if m.projectContext != nil || m.orchestrator.projectContext != nil || !strings.Contains(m.overlay, "Context is off") {
		t.Fatalf("expected context off, got %q", m.overlay)
	}
	m.runSlashCommand("/context on")
	if m.projectContext == nil || m.projectContext.Framework != "chi" {
		t.Fatalf("expected context on, got %#v", m.projectContext)
	}
}

func newHistoryStore(t *testing.T) *historypkg.HistoryStore {
	t.Helper()
	store, err := historypkg.NewHistoryStore(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func TestHistoryCommandsAndResume(t *testing.T) {
	store := newHistoryStore(t)
	rootID, _ := store.Save(&historypkg.SearchRecord{Query: "what is a transformer", Response: "Attention.", ProjectDir: "/workspace/project", ProjectStack: "go/chi"})
	childID, _ := store.Save(&historypkg.SearchRecord{Query: "what about heads", Response: "Heads.", ProjectDir: "/workspace/project", IsFollowUp: true, ParentID: &rootID})
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "fake/model"}, ModelOptions{HistoryStore: store})

	m.runSlashCommand("/history transformer")
	if !strings.Contains(m.overlay, "what is a transformer") || !strings.Contains(m.overlay, "seek --resume <id>") {
		t.Fatalf("expected history overlay, got %q", m.overlay)
	}
	m.runSlashCommand("/recent")
	if !strings.Contains(m.overlay, "Recent chats") {
		t.Fatalf("expected recent overlay, got %q", m.overlay)
	}

	printed := stripANSI(drive(m, m.runSlashCommand("/resume "+strconv.FormatInt(childID, 10))))
	if len(m.turns) != 2 || m.turns[1].HistoryID == nil || *m.turns[1].HistoryID != childID {
		t.Fatalf("expected the two-turn thread, got %#v", m.turns)
	}
	if !strings.Contains(printed, "› what is a transformer") || !strings.Contains(printed, "› what about heads") {
		t.Fatalf("expected the resumed thread in scrollback:\n%s", printed)
	}

	m.runSlashCommand("/resume")
	if m.focus != focusResume || len(m.resumeCandidates) != 1 || m.resumeCandidates[0].ID != childID {
		t.Fatalf("expected the picker with the thread leaf, got %#v", m.resumeCandidates)
	}
	if view := stripANSI(m.View()); !strings.Contains(view, "Resume a chat") || !strings.Contains(view, "what about heads") {
		t.Fatalf("expected picker view, got %q", view)
	}
	drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyEnter}))
	if m.focus != focusInput || len(m.turns) != 2 {
		t.Fatalf("expected picker to load the thread, got focus=%v turns=%d", m.focus, len(m.turns))
	}

	m.runSlashCommand("/clear-history")
	if m.turns[0].HistoryID != nil || !strings.Contains(m.overlay, "Removed 2") {
		t.Fatalf("expected cleared links, got %q", m.overlay)
	}
}

// A failed turn in the middle of a chat must not cut the saved thread.
func TestFollowUpAfterFailedTurnStillLinksThread(t *testing.T) {
	store := newHistoryStore(t)
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"one": "first", "three": "third"}}
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, llm, ModelOptions{HistoryStore: store})
	ask(t, m, "one")
	llm.err = errors.New("boom")
	ask(t, m, "two")
	llm.err = nil
	ask(t, m, "three")
	if m.turns[2].HistoryID == nil {
		t.Fatalf("third turn was not saved")
	}
	records, err := store.Thread(*m.turns[2].HistoryID)
	if err != nil || len(records) != 2 || records[0].Query != "one" {
		t.Fatalf("expected thread one -> three, got %#v %v", records, err)
	}
}

func TestStaleHistorySaveIsIgnoredAfterNewChat(t *testing.T) {
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "fake/model", responses: map[string]string{"a": "x", "b": "y"}}, ModelOptions{})
	ask(t, m, "a")
	gen := m.generation
	drive(m, m.runSlashCommand("/new"))
	ask(t, m, "b")
	m.Update(historySavedMsg{Generation: gen, TurnIndex: 0, ID: 99})
	if m.turns[0].HistoryID != nil && *m.turns[0].HistoryID == 99 {
		t.Fatalf("a save from the previous chat landed on the new chat")
	}
}

func TestOlderFlashTimerDoesNotClearNewerFlash(t *testing.T) {
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "x"}, ModelOptions{})
	m.flash("first", "success")
	m.flash("second", "success")
	m.Update(flashClearMsg{Seq: m.flashSeq - 1})
	if m.flashText != "second" {
		t.Fatalf("older timer cleared the newer flash")
	}
	m.Update(flashClearMsg{Seq: m.flashSeq})
	if m.flashText != "" {
		t.Fatalf("expected flash to clear")
	}
}

func TestReleaseNoticeFlashes(t *testing.T) {
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "x"}, ModelOptions{})
	m.Update(releaseCheckMsg{Latest: "v9.9.9"})
	if !strings.Contains(m.flashText, "v9.9.9") || !strings.Contains(m.flashText, "seek --update") {
		t.Fatalf("expected update notice, got %q", m.flashText)
	}
	// After the flash clears, the hint keeps the notice until the first
	// question, so a missed flash does not lose it.
	m.Update(flashClearMsg{Seq: m.flashSeq})
	if got := m.idleHint(); !strings.Contains(got, "v9.9.9") {
		t.Fatalf("expected the hint to keep the notice, got %q", got)
	}
}

// A cached answer older than the interval is checked again, so a release
// made just after a check is not hidden for long.
func TestUpdateCheckCacheExpires(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".config", "seek")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	original := latestReleaseLookup
	defer func() { latestReleaseLookup = original }()
	calls := 0
	latestReleaseLookup = func(context.Context) (string, error) { calls++; return "v2.0.1", nil }

	write := func(age time.Duration, latest string) {
		line := strconv.FormatInt(time.Now().Add(-age).Unix(), 10) + " " + latest + "\n"
		if err := os.WriteFile(filepath.Join(dir, "latest-release"), []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	write(10*time.Minute, "v2.0.0")
	if msg := cachedUpdateCheckCmd("v2.0.0")().(releaseCheckMsg); msg.Latest != "" || calls != 0 {
		t.Fatalf("a fresh cache should be used without a request, got %q after %d calls", msg.Latest, calls)
	}

	write(updateCheckInterval+time.Minute, "v2.0.0")
	if msg := cachedUpdateCheckCmd("v2.0.0")().(releaseCheckMsg); msg.Latest != "v2.0.1" || calls != 1 {
		t.Fatalf("a stale cache should be checked again, got %q after %d calls", msg.Latest, calls)
	}
}

// Thinking is shown as a short paragraph whose earlier lines keep their
// breaks as more text arrives, so it grows downward and does not reflow.
func TestReasoningPreviewIsAStableParagraph(t *testing.T) {
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "x"}, ModelOptions{})
	m.phase = phaseReading
	words := strings.Fields(strings.Repeat("the model weighs **each** source before it answers ", 12))

	var previous []string
	for n := 4; n <= len(words); n += 3 {
		m.reasoning = strings.Join(words[:n], " ")
		lines := m.reasoningLines(80)
		if len(lines) == 0 || len(lines) > maxReasoningLines {
			t.Fatalf("expected 1 to %d lines, got %d", maxReasoningLines, len(lines))
		}
		for _, line := range lines {
			plain := ansi.Strip(line)
			if ansi.StringWidth(plain) > 80 || strings.Contains(plain, "**") {
				t.Fatalf("line too wide or still marked up: %q", plain)
			}
		}
		// Until the window starts to scroll, every earlier line is unchanged.
		if len(previous) > 0 && len(lines) >= len(previous) && len(previous) < maxReasoningLines {
			for i := 0; i < len(previous)-1; i++ {
				if ansi.Strip(lines[i]) != ansi.Strip(previous[i]) {
					t.Fatalf("line %d reflowed from %q to %q", i, ansi.Strip(previous[i]), ansi.Strip(lines[i]))
				}
			}
		}
		previous = lines
	}

	m.phase = phaseWriting
	if lines := m.reasoningLines(80); lines != nil {
		t.Fatalf("the preview should go once the answer starts, got %d lines", len(lines))
	}
}

func TestTrimReasoningCutsAtAWord(t *testing.T) {
	text := strings.Repeat("word ", maxReasoningRunes)
	trimmed := trimReasoning(text)
	if len([]rune(trimmed)) > maxReasoningRunes || !strings.HasPrefix(trimmed, "word") {
		t.Fatalf("expected a shorter text that starts on a whole word, got %d runes starting %q", len([]rune(trimmed)), trimmed[:10])
	}
}

func TestShowCommandRendersSession(t *testing.T) {
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "fake/model"}, ModelOptions{ProjectContext: &projectctx.ProjectContext{Language: "go", Framework: "chi"}})
	m.runSlashCommand("/show")
	if !strings.Contains(m.overlay, "Answer style: concise") || !strings.Contains(m.overlay, "Project context: go/chi") {
		t.Fatalf("expected session details, got %q", m.overlay)
	}
}

func TestSanitizeAssistantResponse(t *testing.T) {
	if got := sanitizeAssistantResponse("Use X [1].\n\n## Sources\n- https://a.com\n- https://b.com"); got != "Use X [1]." {
		t.Fatalf("expected sources stripped, got %q", got)
	}
	if got := sanitizeAssistantResponse("Use X [1].\n\nSources matter because they ground answers."); !strings.Contains(got, "Sources matter") {
		t.Fatalf("prose about sources must stay, got %q", got)
	}
	if got := sanitizeAssistantResponse("A\n\n**Sources**:\n- https://a.com"); got != "A" {
		t.Fatalf("expected bold sources heading stripped, got %q", got)
	}
}

// Every view, in both modes and each focus, fits the terminal.
func TestViewsFitTerminal(t *testing.T) {
	answer := "## Heading\n\n" + strings.Repeat("A long paragraph of answer text that wraps several times. ", 20) + "\n\n```go\nfunc main() {}\n```"
	for _, size := range [][2]int{{42, 16}, {80, 24}, {120, 40}} {
		for _, display := range []string{"inline", "fullscreen"} {
			cfg := DefaultConfig()
			cfg.Display = display
			search := &fakeSearchProvider{results: map[string][]searchpkg.SearchResult{"q": {{Title: strings.Repeat("Very long source title ", 6), URL: "https://example.com/x", Content: "c"}}}}
			m := newTestModel(t, cfg, search, &fakeLLMProvider{name: "fake/model/with/a/very/long/name"}, ModelOptions{})
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			check := func(label string) {
				t.Helper()
				if view := m.View(); !viewFits(view, m.width, m.height) {
					t.Fatalf("%s %dx%d %s does not fit:\n%s", display, size[0], size[1], label, view)
				}
			}
			check("startup")
			m.setInput("/")
			check("slash suggestions")
			m.setInput("")
			drive(m, m.startTurn(Turn{Query: "q"}, false))
			m.phase = phaseWriting
			m.turns[0].Response = answer
			m.refreshReader(true)
			check("streaming")
			m.finishRequest()
			m.refreshReader(false)
			check("done")
			if display == "fullscreen" {
				m.focus = focusSources
				check("sources")
			}
		}
	}
}

func viewFits(view string, width, height int) bool {
	lines := strings.Split(view, "\n")
	if len(lines) > height {
		return false
	}
	for _, line := range lines {
		if ansi.StringWidth(line) > width {
			return false
		}
	}
	return true
}

func assertViewFits(t *testing.T, view string, width, height int) {
	t.Helper()
	if !viewFits(view, width, height) {
		t.Fatalf("view does not fit %dx%d:\n%s", width, height, view)
	}
}

func settingIndex(t *testing.T, label string) int {
	t.Helper()
	for i, item := range settingsList() {
		if item.Label == label {
			return i
		}
	}
	t.Fatalf("no setting %q", label)
	return -1
}

func TestSettingsChangeAndSaveDefaults(t *testing.T) {
	clearProviderEnv(t)
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "fake/model"}, ModelOptions{HistoryStore: newHistoryStore(t)})
	drive(m, m.runSlashCommand("/settings"))
	if m.focus != focusSettings || !strings.Contains(stripANSI(m.View()), "Start in") {
		t.Fatalf("expected the settings panel, got %q", stripANSI(m.View()))
	}

	// Start in: inline -> fullscreen, saved without switching this session.
	drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyRight}))
	if cfg, _ := loadConfigFile(ConfigPath()); cfg.Display != "fullscreen" || m.fullscreen {
		t.Fatalf("expected fullscreen saved as the default only, got %q fullscreen=%v", cfg.Display, m.fullscreen)
	}

	// Theme applies now and is saved.
	m.settingsIndex = settingIndex(t, "Theme")
	drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyRight}))
	if cfg, _ := loadConfigFile(ConfigPath()); cfg.Theme != "dark" || m.config.Theme != "dark" || m.styles.Name != "dark" {
		t.Fatalf("expected dark theme applied and saved, got file=%q session=%q", cfg.Theme, m.config.Theme)
	}

	// A provider key is typed masked and never shown.
	m.settingsIndex = settingIndex(t, "Provider")
	drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyLeft})) // ollama -> anthropic
	drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyLeft})) // anthropic -> openai, a hosted provider
	provider := m.config.resolveModel().Provider
	if provider != "openai" {
		t.Fatalf("expected openai, got %s", provider)
	}
	m.settingsIndex = settingIndex(t, "Provider key")
	drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyEnter}))
	for _, r := range "sk-secret-123" {
		m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	if strings.Contains(stripANSI(m.View()), "sk-secret-123") {
		t.Fatalf("the key was shown while typing")
	}
	drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyEnter}))
	cfg, _ := loadConfigFile(ConfigPath())
	if cfg.Keys[provider] != "sk-secret-123" || m.config.resolveModel().APIKey != "sk-secret-123" {
		t.Fatalf("expected the key saved for %s and used now, got %v", provider, cfg.Keys)
	}
	if strings.Contains(stripANSI(m.View()), "sk-secret-123") {
		t.Fatalf("the saved key is shown")
	}

	// History off stops saving immediately.
	m.settingsIndex = settingIndex(t, "History")
	drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyRight}))
	if m.historyStore != nil || m.config.HistoryEnabled {
		t.Fatalf("expected history off for this session")
	}

	drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyEsc}))
	if m.focus != focusInput {
		t.Fatalf("esc should close settings")
	}
}

func TestSettingsProviderCycleSkipsCustomWithoutBaseURL(t *testing.T) {
	clearProviderEnv(t)
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "fake/model"}, ModelOptions{})
	choices := settingsList()[settingIndex(t, "Provider")].Choices(m)
	for _, choice := range choices {
		if choice == "custom" {
			t.Fatalf("custom offered without a base_url")
		}
	}
}

func TestSettingsPanelFitsTerminal(t *testing.T) {
	for _, size := range [][2]int{{42, 16}, {80, 24}, {120, 40}} {
		for _, display := range []string{"inline", "fullscreen"} {
			cfg := DefaultConfig()
			cfg.Display = display
			m := newTestModel(t, cfg, &fakeSearchProvider{}, &fakeLLMProvider{name: "fake/model"}, ModelOptions{})
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			m.runSlashCommand("/settings")
			for i := range settingsList() {
				m.settingsIndex = i
				assertViewFits(t, m.View(), m.width, m.height)
			}
			m.settingsIndex = settingIndex(t, "Model")
			m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
			assertViewFits(t, m.View(), m.width, m.height)
		}
	}
}

// Asking the terminal for its theme blocks once Bubble Tea owns stdin, so
// it may only happen at startup, and only when the theme is auto.
func TestSettingsThemeRowNeverQueriesTheTerminal(t *testing.T) {
	clearProviderEnv(t)
	for _, tc := range []struct {
		theme     string
		wantAsked int
		wantQuiet int
	}{
		{theme: "dark", wantAsked: 0, wantQuiet: 1},
		{theme: "auto", wantAsked: 1, wantQuiet: 0},
	} {
		t.Run(tc.theme, func(t *testing.T) {
			asked, quiet := 0, 0
			oldDetector, oldQuiet := themeDetector, quietThemeDetector
			detectedThemeOnce, detectedTheme = sync.Once{}, ""
			themeDetector = func() string { asked++; return "light" }
			quietThemeDetector = func() string { quiet++; return "light" }
			t.Cleanup(func() {
				themeDetector, quietThemeDetector = oldDetector, oldQuiet
				detectedThemeOnce, detectedTheme = sync.Once{}, ""
			})

			cfg := DefaultConfig()
			cfg.Theme = tc.theme
			m := newTestModel(t, cfg, &fakeSearchProvider{}, &fakeLLMProvider{name: "fake/model"}, ModelOptions{HistoryStore: newHistoryStore(t)})
			if asked != tc.wantAsked {
				t.Fatalf("startup asked the terminal %d times, want %d", asked, tc.wantAsked)
			}
			drive(m, m.runSlashCommand("/settings"))
			m.settingsIndex = settingIndex(t, "Theme")
			for i := 0; i < 5; i++ {
				if view := stripANSI(m.View()); !strings.Contains(view, "now light") {
					t.Fatalf("expected the detected theme in the hint, got %q", view)
				}
			}
			// Cycle through every choice, redrawing each time.
			for i := 0; i < 3; i++ {
				drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyRight}))
				_ = m.View()
			}
			m.config.Theme = "auto"
			m.applyThemeStyles()
			if m.styles.Name != "light" {
				t.Fatalf("expected auto to resolve to light, got %q", m.styles.Name)
			}
			if asked != tc.wantAsked || quiet != tc.wantQuiet {
				t.Fatalf("asked the terminal %d times (want %d), quiet detection ran %d times (want %d)", asked, tc.wantAsked, quiet, tc.wantQuiet)
			}
		})
	}
}

func TestUpstreamRateLimitMessageNamesTheHostAndTheWayOut(t *testing.T) {
	clearProviderEnv(t)
	cfg := DefaultConfig()
	cfg.Provider, cfg.Model = "openrouter", "google/gemma-4-31b-it:free"
	got := friendlyError(&llmpkg.APIError{Provider: "openrouter", StatusCode: 429, Message: "Provider returned error", Upstream: "Google AI Studio", SharedPool: true}, cfg)
	want := "google/gemma-4-31b-it:free is rate limited at Google AI Studio, on free capacity shared by every OpenRouter user. Retry in a moment or switch models with /model."
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	// A provider's own reason is kept; a generic one is not repeated.
	if got := friendlyError(&llmpkg.APIError{Provider: "openrouter", StatusCode: 429, Message: "Rate limit exceeded: free-models-per-day."}, cfg); got != "OpenRouter rate limited the request (Rate limit exceeded: free-models-per-day). Try again in a moment." {
		t.Fatalf("got %q", got)
	}
	if got := friendlyError(&llmpkg.APIError{Provider: "openrouter", StatusCode: 429, Message: "Provider returned error"}, cfg); got != "OpenRouter rate limited the request. Try again in a moment." {
		t.Fatalf("got %q", got)
	}
}

type usageLLMProvider struct {
	fakeLLMProvider
	report llmpkg.Report
	facts  []llmpkg.Fact
}

func (p *usageLLMProvider) LastUsage() llmpkg.Report { return p.report }
func (p *usageLLMProvider) Account(context.Context) ([]llmpkg.Fact, error) {
	return p.facts, nil
}

func TestUsageCommandShowsWhatTheProviderReports(t *testing.T) {
	clearProviderEnv(t)
	cfg := DefaultConfig()
	cfg.Provider, cfg.Model = "openrouter", "vendor/model:free"
	provider := &usageLLMProvider{
		fakeLLMProvider: fakeLLMProvider{name: "openrouter/vendor/model:free"},
		facts:           []llmpkg.Fact{{Label: "Free model requests today", Value: "47 of 50 left"}},
	}
	m := newTestModel(t, cfg, &fakeSearchProvider{}, &provider.fakeLLMProvider, ModelOptions{})
	m.llmProvider = provider

	drive(m, m.runSlashCommand("/usage"))
	if !strings.Contains(m.overlay, "OpenRouter, vendor/model:free") || !strings.Contains(m.overlay, "No answers yet.") || !strings.Contains(m.overlay, "- Free model requests today: 47 of 50 left") {
		t.Fatalf("unexpected overlay before any answer:\n%s", m.overlay)
	}

	provider.report = llmpkg.Report{
		HasUsage: true,
		Usage:    llmpkg.Usage{InputTokens: 1200, OutputTokens: 300, Cost: 0.0004, HasCost: true},
		Limits:   []llmpkg.RateLimit{{Name: "requests", Limit: 50, Remaining: 49, HasLimit: true, HasRemaining: true, Reset: 90 * time.Second}},
	}
	m.recordUsage(true)
	m.recordUsage(true)
	provider.report.Limits[0].Remaining = 0
	m.recordUsage(false) // a failed request updates limits, not totals

	drive(m, m.runSlashCommand("/usage"))
	for _, want := range []string{"- Answers: 2", "- Tokens: 2,400 in, 600 out", "- Cost: $0.0008", "- Requests: 0 of 50 left, resets in 2m0s"} {
		if !strings.Contains(m.overlay, want) {
			t.Fatalf("missing %q in:\n%s", want, m.overlay)
		}
	}
}
