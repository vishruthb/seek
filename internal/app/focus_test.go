package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	searchpkg "seek/internal/search"
)

// typeText sends each rune through the key handler, the way a terminal
// delivers typing.
func typeText(m *model, text string) {
	for _, r := range text {
		m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

// assertTypingReachesInput types a probe and checks it lands in the input,
// then clears it.
func assertTypingReachesInput(t *testing.T, m *model, when string) {
	t.Helper()
	m.setInput("")
	typeText(m, "qz")
	if got := m.input.Value(); got != "qz" {
		t.Fatalf("%s: typing should reach the input, got %q (focus=%v)", when, got, m.focus)
	}
	m.setInput("")
}

func fullscreenModel(t *testing.T, llm *fakeLLMProvider, search *fakeSearchProvider) *model {
	t.Helper()
	cfg := DefaultConfig()
	cfg.Display = "fullscreen"
	if search == nil {
		search = &fakeSearchProvider{}
	}
	m := newTestModel(t, cfg, search, llm, ModelOptions{})
	m.Init() // focuses the input, as the program does at start
	return m
}

func TestFullscreenInputKeepsFocusThroughATurn(t *testing.T) {
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"one": "first answer", "two": "second answer"}}
	m := fullscreenModel(t, llm, nil)
	assertTypingReachesInput(t, m, "at start")

	typeText(m, "one")
	cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if m.focus != focusInput || !m.input.Focused() {
		t.Fatalf("submitting should keep the input focused, focus=%v", m.focus)
	}
	drive(m, cmd)
	if m.turns[0].Response != "first answer" {
		t.Fatalf("expected the answer, got %#v", m.turns[0])
	}
	assertTypingReachesInput(t, m, "after an answer")

	// The next question goes straight in, no f or enter first.
	typeText(m, "two")
	drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyEnter}))
	if len(m.turns) != 2 || m.turns[1].Response != "second answer" {
		t.Fatalf("expected a second turn, got %d turns", len(m.turns))
	}
	assertTypingReachesInput(t, m, "after a follow-up")
}

func TestFullscreenInputKeepsFocusAfterErrorsOverlaysAndPickers(t *testing.T) {
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"q": "```go\na\n```\n\n```go\nb\n```"}}
	m := fullscreenModel(t, llm, nil)

	llm.err = errTest("boom")
	drive(m, m.beginQuery("bad"))
	assertTypingReachesInput(t, m, "after an error")
	if !strings.Contains(stripANSI(strings.Join(m.reader.lines, "\n")), "ctrl+r to retry") {
		t.Fatalf("the retry hint should name ctrl+r, which works from the input")
	}
	llm.err = nil

	drive(m, m.runSlashCommand("/help"))
	if m.overlay == "" {
		t.Fatalf("expected the help overlay")
	}
	assertTypingReachesInput(t, m, "with help open")
	m.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	if m.overlay != "" || m.focus != focusInput {
		t.Fatalf("esc on an empty input should close the overlay, overlay=%v focus=%v", m.overlay != "", m.focus)
	}

	ask(t, m, "q")
	drive(m, m.runSlashCommand("/code"))
	if m.focus != focusCodes {
		t.Fatalf("expected the code picker, focus=%v", m.focus)
	}
	drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyEsc}))
	assertTypingReachesInput(t, m, "after closing the code picker")

	drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlO}))
	drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlO}))
	if !m.fullscreen {
		t.Fatalf("expected full screen after two toggles")
	}
	assertTypingReachesInput(t, m, "after leaving and re-entering full screen")
}

func TestFullscreenReaderModeTypingReturnsToInput(t *testing.T) {
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"q": "answer"}}
	m := fullscreenModel(t, llm, nil)
	ask(t, m, "q")
	m.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	if m.focus != focusReader {
		t.Fatalf("esc should open reader mode, focus=%v", m.focus)
	}
	// w is not a reader key, so it starts a question.
	m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	if m.focus != focusInput || m.input.Value() != "w" {
		t.Fatalf("a letter with no reader binding should be typed into the input, focus=%v input=%q", m.focus, m.input.Value())
	}
	m.setInput("")
	m.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	m.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	if m.quitting || m.focus != focusInput {
		t.Fatalf("esc in reader mode should go back to the input, not quit (quitting=%v focus=%v)", m.quitting, m.focus)
	}
}

func TestFullscreenTabOpensSourcesAndReturnsToInput(t *testing.T) {
	search := &fakeSearchProvider{results: map[string][]searchpkg.SearchResult{
		"q": {{Title: "One", URL: "https://example.com/1", Content: "c"}},
	}}
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"q": "answer [1]"}}
	m := fullscreenModel(t, llm, search)
	ask(t, m, "q")
	m.handleKey(tea.KeyMsg{Type: tea.KeyTab})
	if m.focus != focusSources {
		t.Fatalf("tab on an empty input should open sources, focus=%v", m.focus)
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	assertTypingReachesInput(t, m, "after closing sources")
}

func TestFullscreenScrollKeysLeaveTheInputAlone(t *testing.T) {
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"q": strings.Repeat("a line of answer.\n\n", 60)}}
	m := fullscreenModel(t, llm, nil)
	ask(t, m, "q")
	m.setInput("draft")
	bottom := m.reader.offset
	m.handleKey(tea.KeyMsg{Type: tea.KeyPgUp})
	if m.reader.offset >= bottom || m.autoScroll {
		t.Fatalf("pgup should scroll up and stop following, offset %d -> %d", bottom, m.reader.offset)
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyUp})
	m.handleKey(tea.KeyMsg{Type: tea.KeyPgDown})
	m.handleKey(tea.KeyMsg{Type: tea.KeyPgDown})
	m.handleKey(tea.KeyMsg{Type: tea.KeyPgDown})
	if !m.reader.AtBottom() || !m.autoScroll {
		t.Fatalf("paging back to the bottom should follow new output again")
	}
	if m.input.Value() != "draft" {
		t.Fatalf("scrolling changed the draft: %q", m.input.Value())
	}
}

type errTest string

func (e errTest) Error() string { return string(e) }

func TestEmptyInputSaysHowToBrowseTheAnswer(t *testing.T) {
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"q": "answer"}}
	m := fullscreenModel(t, llm, nil)
	if view := stripANSI(m.View()); !strings.Contains(view, "Ask anything") {
		t.Fatalf("a fresh session should invite a question:\n%s", view)
	}
	ask(t, m, "q")
	if view := stripANSI(m.View()); !strings.Contains(view, "esc to browse the answer") {
		t.Fatalf("after an answer the empty input should say esc browses it:\n%s", view)
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	if m.focus != focusReader {
		t.Fatalf("esc should do what the input says")
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	drive(m, m.runSlashCommand("/help"))
	if view := stripANSI(m.View()); !strings.Contains(view, "esc to close") {
		t.Fatalf("with an overlay open the input should say esc closes it:\n%s", view)
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	if m.overlay != "" {
		t.Fatalf("esc should close the overlay, as the input says")
	}

	inline := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, llm, ModelOptions{})
	inline.Init()
	ask(t, inline, "q")
	if view := stripANSI(inline.View()); !strings.Contains(view, "Ask a follow-up") || !strings.Contains(view, "ctrl+o full screen") {
		t.Fatalf("inline, the input should invite a follow-up and the status line offer full screen:\n%s", view)
	}
	startStreaming(t, inline, "q2")
	if view := stripANSI(inline.View()); !strings.Contains(view, "Ask next") {
		t.Fatalf("while answering, the input should say a question goes next:\n%s", view)
	}
}
