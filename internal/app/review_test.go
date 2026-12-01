package app

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	tea "github.com/charmbracelet/bubbletea"

	historypkg "seek/internal/history"
	searchpkg "seek/internal/search"
)

// A side question must not wait on the input's cursor blink, which sleeps
// about half a second before it returns.
func TestSideQuestionDoesNotWaitOnTheCursor(t *testing.T) {
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"one": "1", "two": "2"}}
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, llm, ModelOptions{})
	ask(t, m, "one")
	m.input.Cursor.SetMode(cursor.CursorBlink)
	batch, ok := m.runSlashCommand("/side two")().(tea.BatchMsg)
	if !ok {
		t.Fatalf("expected a batch")
	}
	for _, cmd := range batch {
		if cmd == nil {
			continue
		}
		start := time.Now()
		msg := cmd()
		if v := reflect.ValueOf(msg); v.Kind() == reflect.Slice && v.Type().Elem() == reflect.TypeOf(tea.Cmd(nil)) {
			// The ordered part: the marker, then the question.
			for i := 0; i < v.Len(); i++ {
				if c := v.Index(i).Interface().(tea.Cmd); c != nil {
					c()
				}
			}
			if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
				t.Fatalf("the side question waited %v before starting", elapsed)
			}
		}
	}
}

func TestNotesSurviveSettingsThatRebuildTheOrchestrator(t *testing.T) {
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "fake/model"}, ModelOptions{})
	drive(m, m.runSlashCommand("/remember I use fish"))
	before := m.orchestrator
	drive(m, m.runSlashCommand("/mode learning"))
	if m.orchestrator == before {
		t.Fatalf("expected /mode to rebuild the orchestrator; this test needs another trigger")
	}
	if len(m.orchestrator.notes) != 1 || m.orchestrator.notes[0] != "I use fish" {
		t.Fatalf("notes were dropped after /mode: %v", m.orchestrator.notes)
	}
}

func TestQueuedQuestionInFullScreenKeepsTypingInTheInput(t *testing.T) {
	search := &fakeSearchProvider{results: map[string][]searchpkg.SearchResult{
		"one": {{Title: "One", URL: "https://example.com/1", Content: "c"}},
	}}
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"one": "first [1]", "two": "second"}}
	m := fullscreenModel(t, llm, search)
	ask(t, m, "one")
	startStreaming(t, m, "one again")
	m.turns[1].Sources = m.turns[0].Sources
	typeText(m, "two")
	m.handleKey(key(tea.KeyEnter))
	m.handleKey(key(tea.KeyTab))
	if m.focus != focusSources {
		t.Fatalf("expected the source list, focus=%v", m.focus)
	}
	_, cmd := m.Update(streamBatchMsg{RequestID: m.requestID, Text: "done", Done: true})
	drive(m, cmd)
	if len(m.turns) != 3 {
		t.Fatalf("expected the queued question to run, got %v", queries(m.turns))
	}
	assertTypingReachesInput(t, m, "after a queued question started from the source list")
}

func TestPointingBackStillNeedsASharedQuestionWord(t *testing.T) {
	store := newHistoryStore(t)
	store.Save(&historypkg.SearchRecord{Query: "makefile tips", Response: "Put the script in a target."})
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"run a script before each commit": "a hook"}}
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, llm, ModelOptions{HistoryStore: store})
	ask(t, m, "run a script before each commit")
	if sent := llm.calls[0][len(llm.calls[0])-1].Content; strings.Contains(sent, "[EARLIER]") {
		t.Fatalf("an ordinary question should not recall on one word in an old answer:\n%s", sent)
	}
}

func TestSwitchingToTheOldestKeptChatAtTheCap(t *testing.T) {
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{}}
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, llm, ModelOptions{})
	for i := 0; i <= maxThreads; i++ {
		q := "q" + string(rune('a'+i))
		llm.responses[q] = "a"
		ask(t, m, q)
		drive(m, m.runSlashCommand("/new"))
	}
	ask(t, m, "last")
	if len(m.threads) != maxThreads {
		t.Fatalf("expected %d kept chats, got %d", maxThreads, len(m.threads))
	}
	oldest := m.threads[maxThreads-1].turns[0].Query
	drive(m, m.switchToThread(maxThreads-1))
	if m.turns[0].Query != oldest || len(m.threads) != maxThreads {
		t.Fatalf("expected %q open with %d kept, got %v and %d", oldest, maxThreads, queries(m.turns), len(m.threads))
	}
}

func TestRefusedSwitchKeepsTheTypedCommand(t *testing.T) {
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"one": "1"}}
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, llm, ModelOptions{})
	m.Init()
	ask(t, m, "one")
	startStreaming(t, m, "two")
	typeText(m, "/side what about this")
	m.handleKey(key(tea.KeyEnter))
	if m.input.Value() != "/side what about this" || m.side != nil {
		t.Fatalf("a refused /side should keep the typed command, got %q", m.input.Value())
	}
	m.setInput("")
	typeText(m, "/help")
	m.handleKey(key(tea.KeyEnter))
	if m.input.Value() != "" {
		t.Fatalf("other commands clear the input, got %q", m.input.Value())
	}
}
