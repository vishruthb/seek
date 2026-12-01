package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	historypkg "seek/internal/history"
)

func key(t tea.KeyType) tea.KeyMsg { return tea.KeyMsg{Type: t} }

func TestArrowsWalkEarlierQuestionsAndRestoreTheDraft(t *testing.T) {
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"one": "1", "two": "2", "three": "3"}}
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, llm, ModelOptions{})
	m.Init()
	for _, q := range []string{"one", "two", "three", "two"} {
		ask(t, m, q)
	}
	steps := []struct {
		key  tea.KeyMsg
		want string
	}{
		{key(tea.KeyUp), "two"}, // a repeat moves to the newest
		{key(tea.KeyUp), "three"},
		{key(tea.KeyUp), "one"},
		{key(tea.KeyUp), "one"}, // stays at the oldest
		{key(tea.KeyDown), "three"},
		{key(tea.KeyDown), "two"},
		{key(tea.KeyDown), ""}, // past the newest: the draft, empty here
	}
	for i, step := range steps {
		m.handleKey(step.key)
		if got := m.input.Value(); got != step.want {
			t.Fatalf("step %d: got %q, want %q", i, got, step.want)
		}
	}

	// ctrl+p keeps a draft and gives it back.
	typeText(m, "dra")
	m.handleKey(key(tea.KeyCtrlP))
	m.handleKey(key(tea.KeyCtrlN))
	if got := m.input.Value(); got != "dra" {
		t.Fatalf("expected the draft back, got %q", got)
	}
	// ↑ with a draft typed does nothing inline; it is not browsing.
	m.handleKey(key(tea.KeyUp))
	if got := m.input.Value(); got != "dra" {
		t.Fatalf("↑ should not replace a typed draft, got %q", got)
	}
	// Editing a recalled question ends browsing.
	m.setInput("")
	m.handleKey(key(tea.KeyUp))
	typeText(m, "!")
	m.handleKey(key(tea.KeyDown))
	if got := m.input.Value(); got != "two!" {
		t.Fatalf("↓ after an edit should leave the edit alone, got %q", got)
	}
}

func TestEarlierSessionsQuestionsComeAfterThisSessions(t *testing.T) {
	store := newHistoryStore(t)
	for _, q := range []string{"old one", "old two"} {
		store.Save(&historypkg.SearchRecord{Query: q, Response: "r"})
	}
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"new": "n"}}
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, llm, ModelOptions{HistoryStore: store})
	m.Init()
	drive(m, m.beginQuery("new"))
	var got []string
	for i := 0; i < 3; i++ {
		m.handleKey(key(tea.KeyUp))
		got = append(got, m.input.Value())
	}
	if strings.Join(got, ",") != "new,old two,old one" {
		t.Fatalf("expected this session first, then saved ones, got %v", got)
	}
}

func TestFullscreenCtrlPRecallsWhileArrowsScroll(t *testing.T) {
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"q": strings.Repeat("line.\n\n", 50)}}
	m := fullscreenModel(t, llm, nil)
	ask(t, m, "q")
	m.handleKey(key(tea.KeyUp))
	if m.input.Value() != "" {
		t.Fatalf("↑ should scroll in full screen, not recall")
	}
	m.handleKey(key(tea.KeyCtrlP))
	if m.input.Value() != "q" {
		t.Fatalf("ctrl+p should recall in full screen, got %q", m.input.Value())
	}
}

// startStreaming starts a turn and leaves it mid-answer.
func startStreaming(t *testing.T, m *model, query string) {
	t.Helper()
	m.beginQuery(query)
	m.phase = phaseWriting
}

func TestEnterWhileAnsweringAsksNext(t *testing.T) {
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"two": "second answer"}}
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, llm, ModelOptions{})
	m.Init()
	startStreaming(t, m, "one")
	typeText(m, "two")
	m.handleKey(key(tea.KeyEnter))
	if m.queued != "two" || m.input.Value() != "" || len(m.turns) != 1 {
		t.Fatalf("expected two queued, got queued=%q input=%q turns=%d", m.queued, m.input.Value(), len(m.turns))
	}
	if view := stripANSI(m.View()); !strings.Contains(view, "next › two") {
		t.Fatalf("the queued question should show:\n%s", view)
	}
	assertViewFits(t, m.View(), m.width, m.height)

	_, cmd := m.Update(streamBatchMsg{RequestID: m.requestID, Text: "first answer", Done: true})
	printed := stripANSI(drive(m, cmd))
	if len(m.turns) != 2 || m.turns[1].Response != "second answer" || m.queued != "" {
		t.Fatalf("the queued question should run after the answer, got %v", queries(m.turns))
	}
	if first, second := strings.Index(printed, "first answer"), strings.Index(printed, "› two"); first < 0 || second < first {
		t.Fatalf("the first answer should print before the queued question:\n%s", printed)
	}
}

func TestQueuedQuestionComesBackWhenTheAnswerStops(t *testing.T) {
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "x"}, ModelOptions{})
	m.Init()
	startStreaming(t, m, "one")
	typeText(m, "two")
	m.handleKey(key(tea.KeyEnter))
	m.handleKey(key(tea.KeyEsc))
	if m.busy() || m.queued != "" || m.input.Value() != "two" {
		t.Fatalf("esc should stop and hand the queued question back, got busy=%v queued=%q input=%q", m.busy(), m.queued, m.input.Value())
	}

	m.setInput("")
	startStreaming(t, m, "three")
	typeText(m, "four")
	m.handleKey(key(tea.KeyEnter))
	m.Update(streamBatchMsg{RequestID: m.requestID, Err: errTest("down")})
	if m.queued != "" || m.input.Value() != "four" || len(m.turns) != 2 {
		t.Fatalf("a failed answer should hand the queued question back, got queued=%q input=%q", m.queued, m.input.Value())
	}
}

func TestCtrlCStopsThenClearsThenQuits(t *testing.T) {
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "x"}, ModelOptions{})
	m.Init()
	startStreaming(t, m, "one")
	m.handleKey(key(tea.KeyCtrlC))
	if m.busy() || m.quitting {
		t.Fatalf("ctrl+c should stop the answer first")
	}
	typeText(m, "draft")
	m.handleKey(key(tea.KeyCtrlC))
	if m.input.Value() != "" || m.quitting {
		t.Fatalf("ctrl+c should clear the input next")
	}
	m.handleKey(key(tea.KeyCtrlC))
	if !m.quitting {
		t.Fatalf("ctrl+c on an empty input should quit")
	}
}

func TestCtrlYCopiesFromTheInput(t *testing.T) {
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "x"}, ModelOptions{})
	m.Init()
	m.handleKey(key(tea.KeyCtrlY))
	if m.input.Value() != "" || !strings.Contains(m.flashText, "Nothing to copy") {
		t.Fatalf("ctrl+y should try to copy, got input=%q flash=%q", m.input.Value(), m.flashText)
	}
}
