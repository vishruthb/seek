package app

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	historypkg "seek/internal/history"
)

func TestRememberNotesGoWithEveryQuestionAndPersist(t *testing.T) {
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"install a package": "pnpm add x"}}
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, llm, ModelOptions{})
	drive(m, m.runSlashCommand("/remember I use fish and pnpm"))
	drive(m, m.runSlashCommand("/remember on macOS"))
	if len(m.notes) != 2 {
		t.Fatalf("expected two notes, got %v", m.notes)
	}
	ask(t, m, "install a package")
	system := llm.calls[0][0].Content
	if !strings.Contains(system, "  - I use fish and pnpm") || !strings.Contains(system, "  - on macOS") {
		t.Fatalf("notes should be in the system prompt:\n%s", system)
	}

	// A new session reads them back.
	again := NewModelWithOptions(DefaultConfig(), "", &fakeSearchProvider{}, llm, ModelOptions{})
	if len(again.notes) != 2 || again.orchestrator.notes[1] != "on macOS" {
		t.Fatalf("notes should persist, got %v", again.notes)
	}
	drive(m, m.runSlashCommand("/memory"))
	if !strings.Contains(m.overlay, "1. I use fish and pnpm") {
		t.Fatalf("/memory should list notes:\n%s", m.overlay)
	}
	drive(m, m.runSlashCommand("/forget 1"))
	if len(m.notes) != 1 || m.notes[0] != "on macOS" || len(loadNotes()) != 1 {
		t.Fatalf("/forget 1 should drop the first note, got %v", m.notes)
	}
	drive(m, m.runSlashCommand("/forget 9"))
	if len(m.notes) != 1 || !strings.Contains(m.flashText, "No note 9") {
		t.Fatalf("/forget of a missing note should say so")
	}
	drive(m, m.runSlashCommand("/forget all"))
	if len(m.notes) != 0 || len(loadNotes()) != 0 {
		t.Fatalf("/forget all should drop every note")
	}
	if info, err := os.Stat(notesPath()); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("notes file should be private, got %v %v", info, err)
	}
}

func TestNotesRejectControlCharactersAndCap(t *testing.T) {
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "x"}, ModelOptions{})
	drive(m, m.runSlashCommand("/remember "+strings.Repeat("x", 500)+"\x1b[31m"))
	if len(m.notes) != 1 || len([]rune(m.notes[0])) > maxNoteRunes || strings.ContainsRune(m.notes[0], '\x1b') {
		t.Fatalf("notes should be capped and clean, got %q", m.notes)
	}
	drive(m, m.runSlashCommand("/remember"))
	if !strings.Contains(m.flashText, "Usage") {
		t.Fatalf("an empty /remember should show usage")
	}
}

func seededStore(t *testing.T) (*historypkg.HistoryStore, map[string]int64) {
	t.Helper()
	store := newHistoryStore(t)
	ids := map[string]int64{}
	for _, record := range []historypkg.SearchRecord{
		{Query: "tokio runtime setup", Response: "Use #[tokio::main] with the multi_thread flavor."},
		{Query: "react hooks rules", Response: "Call hooks at the top level."},
		{Query: "postgres vacuum full", Response: "VACUUM FULL rewrites the table and locks it."},
	} {
		record := record
		id, err := store.Save(&record)
		if err != nil {
			t.Fatal(err)
		}
		ids[record.Query] = id
	}
	return store, ids
}

func TestRecallSendsMatchingEarlierChats(t *testing.T) {
	store, _ := seededStore(t)
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{
		"how do i configure the tokio runtime threads": "set worker_threads",
		"what is a monad":                        "a monoid in the category of endofunctors",
		"what did you say about postgres before": "it locks",
	}}
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, llm, ModelOptions{HistoryStore: store})

	printed := stripANSI(ask(t, m, "how do i configure the tokio runtime threads"))
	sent := llm.calls[0][len(llm.calls[0])-1].Content
	if !strings.Contains(sent, "Q: tokio runtime setup") || !strings.Contains(sent, "multi_thread") {
		t.Fatalf("the matching chat should be recalled:\n%s", sent)
	}
	if strings.Contains(sent, "react") || strings.Contains(sent, "postgres") {
		t.Fatalf("unrelated chats should stay out:\n%s", sent)
	}
	if extractQuestion(sent) != "how do i configure the tokio runtime threads" {
		t.Fatalf("recall must sit above the question")
	}
	if !strings.Contains(printed, "↺ from earlier chats: “tokio runtime setup”") {
		t.Fatalf("the answer should list what it recalled:\n%s", printed)
	}

	ask(t, m, "what is a monad")
	if sent := llm.calls[1][len(llm.calls[1])-1].Content; strings.Contains(sent, "[EARLIER]") {
		t.Fatalf("a question with no match should recall nothing:\n%s", sent)
	}

	// Pointing back needs only one shared word.
	ask(t, m, "what did you say about postgres before")
	if sent := llm.calls[2][len(llm.calls[2])-1].Content; !strings.Contains(sent, "Q: postgres vacuum full") {
		t.Fatalf("a question that points back should recall on one word:\n%s", sent)
	}
}

func TestRecallSkipsTheOpenChatAndCanBeTurnedOff(t *testing.T) {
	store, _ := seededStore(t)
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{
		"react hooks in effects":       "deps",
		"react hooks in effects again": "deps again",
		"tokio runtime flavor":         "multi_thread",
	}}
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, llm, ModelOptions{HistoryStore: store})
	ask(t, m, "react hooks in effects")
	ask(t, m, "react hooks in effects again")
	sent := llm.calls[1][len(llm.calls[1])-1].Content
	if strings.Count(sent, "[EARLIER]") != 1 || !strings.Contains(sent, "Q: react hooks rules") {
		t.Fatalf("only the older chat should be recalled, not the open chat's own turn:\n%s", sent)
	}

	m.config.Memory = false
	ask(t, m, "tokio runtime flavor")
	if sent := llm.calls[2][len(llm.calls[2])-1].Content; strings.Contains(sent, "[EARLIER]") {
		t.Fatalf("recall off should send no earlier chats:\n%s", sent)
	}
}

func TestRecallSettingPersists(t *testing.T) {
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "x"}, ModelOptions{})
	drive(m, m.runSlashCommand("/settings"))
	m.settingsIndex = settingIndex(t, "Recall")
	drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyRight}))
	if m.config.Memory {
		t.Fatalf("expected recall off")
	}
	saved, err := loadConfigFile(ConfigPath())
	if err != nil || saved.Memory {
		t.Fatalf("recall off should be saved, got %v %v", saved.Memory, err)
	}
	fresh, _ := loadConfigFile(ConfigPath() + ".missing")
	if !fresh.Memory {
		t.Fatalf("recall defaults on")
	}
}
