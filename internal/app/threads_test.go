package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	historypkg "seek/internal/history"
	llmpkg "seek/internal/llm"
	searchpkg "seek/internal/search"
)

func queries(turns []Turn) []string {
	out := make([]string, 0, len(turns))
	for _, turn := range turns {
		out = append(out, turn.Query)
	}
	return out
}

func TestNewKeepsTheOpenChatAndCtrlTSwitchesBack(t *testing.T) {
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"alpha": "a", "beta": "b"}}
	for _, display := range []string{"inline", "fullscreen"} {
		t.Run(display, func(t *testing.T) {
			cfg := DefaultConfig()
			cfg.Display = display
			m := newTestModel(t, cfg, &fakeSearchProvider{}, llm, ModelOptions{})
			m.Init()
			ask(t, m, "alpha")
			drive(m, m.runSlashCommand("/new"))
			if len(m.turns) != 0 || len(m.threads) != 1 {
				t.Fatalf("expected an empty chat with alpha kept, got turns=%v kept=%d", queries(m.turns), len(m.threads))
			}
			ask(t, m, "beta")

			drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlT}))
			if m.focus != focusThreads || m.threadIndexSel != 1 {
				t.Fatalf("ctrl+t should open the chat list on the previous chat, focus=%v sel=%d", m.focus, m.threadIndexSel)
			}
			assertViewFits(t, m.View(), m.width, m.height)
			if view := stripANSI(m.View()); !strings.Contains(view, "alpha") || !strings.Contains(view, "beta") {
				t.Fatalf("the list should show both chats:\n%s", view)
			}
			printed := stripANSI(drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})))
			if got := queries(m.turns); len(got) != 1 || got[0] != "alpha" {
				t.Fatalf("expected alpha open, got %v", got)
			}
			if len(m.threads) != 1 || m.threads[0].turns[0].Query != "beta" {
				t.Fatalf("beta should be kept aside")
			}
			if display == "inline" && (!strings.Contains(printed, "↩ alpha") || !strings.Contains(printed, "› alpha")) {
				t.Fatalf("switching inline should print a marker and the chat's last turn, got:\n%s", printed)
			}
			assertTypingReachesInput(t, m, "after switching chats")

			// A follow-up continues alpha, not beta.
			llm.responses["and more"] = "more"
			ask(t, m, "and more")
			history := llm.calls[len(llm.calls)-1]
			if !strings.Contains(history[1].Content, "alpha") || strings.Contains(messagesText(history), "beta") {
				t.Fatalf("follow-up after switching should carry alpha only: %v", messagesText(history))
			}
		})
	}
}

func messagesText(messages []llmpkg.Message) string {
	var b strings.Builder
	for _, message := range messages {
		b.WriteString(message.Role + ": " + message.Content + "\n")
	}
	return b.String()
}

func TestSideChatCarriesContextAndBackReturns(t *testing.T) {
	search := &fakeSearchProvider{}
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{
		"rust async runtimes": "tokio and smol",
		"is it thread safe":   "yes",
		"which is older":      "smol",
	}}
	m := newTestModel(t, DefaultConfig(), search, llm, ModelOptions{})
	ask(t, m, "rust async runtimes")
	printed := stripANSI(drive(m, m.runSlashCommand("/side is it thread safe")))
	if m.side == nil || len(m.turns) != 1 || m.turns[0].Response != "yes" {
		t.Fatalf("expected a side chat with one answered turn, got side=%v turns=%v", m.side != nil, queries(m.turns))
	}
	if marker, question := strings.Index(printed, "↳ side chat from “rust async runtimes”"), strings.Index(printed, "› is it thread safe"); marker < 0 || question < marker {
		t.Fatalf("the side chat marker should print before its question:\n%s", printed)
	}
	sent := messagesText(llm.calls[len(llm.calls)-1])
	if !strings.Contains(sent, "user: rust async runtimes") || !strings.Contains(sent, "assistant: tokio and smol") {
		t.Fatalf("the side chat should carry the chat it branched from:\n%s", sent)
	}
	if got := search.calls[len(search.calls)-1].Query; got != "rust async runtimes is it thread safe" {
		t.Fatalf("the side chat's first search should carry the topic, got %q", got)
	}
	if !m.turns[0].IsFollowUp {
		t.Fatalf("a side chat's first turn follows the branch")
	}
	if label := m.threadLabel(); !strings.Contains(label, "side of rust async runtimes") {
		t.Fatalf("header label should name the parent, got %q", label)
	}

	drive(m, m.runSlashCommand("/back"))
	if m.side != nil || len(m.turns) != 1 || m.turns[0].Query != "rust async runtimes" {
		t.Fatalf("/back should reopen the parent, got %v", queries(m.turns))
	}
	ask(t, m, "which is older")
	if sent := messagesText(llm.calls[len(llm.calls)-1]); strings.Contains(sent, "thread safe") {
		t.Fatalf("the side chat leaked into the parent:\n%s", sent)
	}

	// /back from a plain chat flips to the last one.
	drive(m, m.runSlashCommand("/back"))
	if m.side == nil || m.turns[0].Query != "is it thread safe" {
		t.Fatalf("/back should flip to the side chat, got %v", queries(m.turns))
	}
}

func TestSideChatReusesTheBranchSources(t *testing.T) {
	search := &fakeSearchProvider{results: map[string][]searchpkg.SearchResult{
		"raft consensus": {{Title: "Raft", URL: "https://raft.github.io", Content: "leader election"}},
	}}
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"raft consensus": "Raft elects a leader [1].", "summarize that": "leaders"}}
	cfg := DefaultConfig()
	m := newTestModel(t, cfg, search, llm, ModelOptions{})
	m.orchestrator = NewOrchestrator(search, llm, cfg.MaxResults, cfg.OutputFormat, nil)
	ask(t, m, "raft consensus")
	drive(m, m.runSlashCommand("/side summarize that"))
	if len(search.calls) != 1 || !m.turns[0].reused || len(m.turns[0].Sources) != 1 {
		t.Fatalf("a reshaping side question should reuse the branch's sources, searches=%d reused=%v", len(search.calls), m.turns[0].reused)
	}
}

func TestSideNeedsSomethingToBranchFrom(t *testing.T) {
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "x"}, ModelOptions{})
	drive(m, m.runSlashCommand("/side hi"))
	if m.side != nil || len(m.turns) != 0 || !strings.Contains(m.flashText, "Nothing to branch") {
		t.Fatalf("expected a refusal, got side=%v flash=%q", m.side != nil, m.flashText)
	}
	drive(m, m.runSlashCommand("/back"))
	if !strings.Contains(m.flashText, "No other chat") {
		t.Fatalf("expected /back to say there is nowhere to go, got %q", m.flashText)
	}
}

// Every way of changing chats waits for a streaming answer, which writes to
// the open chat.
func TestChatSwitchesWaitWhileAnswering(t *testing.T) {
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"one": "1", "two": "2"}}
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, llm, ModelOptions{})
	ask(t, m, "one")
	drive(m, m.runSlashCommand("/new"))
	ask(t, m, "two")
	for name, run := range map[string]func() tea.Cmd{
		"/new":  func() tea.Cmd { return m.runSlashCommand("/new") },
		"/side": func() tea.Cmd { return m.runSlashCommand("/side more") },
		"/back": func() tea.Cmd { return m.runSlashCommand("/back") },
		"picker": func() tea.Cmd {
			m.cmdThreads(nil)
			m.threadIndexSel = 1
			return m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
		},
		"/resume": func() tea.Cmd {
			return m.resumeHistoryRecords([]historypkg.SearchRecord{{ID: 1, Query: "old", Response: "r"}})
		},
	} {
		m.startTurn(Turn{Query: "three", IsFollowUp: true}, false)
		requestID, open := m.requestID, m.generation
		m.phase = phaseWriting
		run()
		if m.generation != open || !m.busy() || m.turns[len(m.turns)-1].Query != "three" {
			t.Fatalf("%s switched chats mid-answer", name)
		}
		if m.focus != focusInput || !strings.Contains(m.flashText, "Still answering") {
			t.Fatalf("%s: expected a wait message with the input focused, got focus=%v flash=%q", name, m.focus, m.flashText)
		}
		m.Update(streamBatchMsg{RequestID: requestID, Text: "3", Done: true})
		if got := m.turns[len(m.turns)-1]; got.Response != "3" {
			t.Fatalf("%s: the answer should land in the chat it was asked in, got %#v", name, got)
		}
		m.turns, m.printed = m.turns[:1], m.printed[:1]
	}
}

func TestLateSaveReachesTheKeptChat(t *testing.T) {
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, &fakeLLMProvider{name: "fake/model", responses: map[string]string{"a": "x", "b": "y"}}, ModelOptions{})
	ask(t, m, "a")
	first := m.generation
	drive(m, m.runSlashCommand("/new"))
	ask(t, m, "b")
	m.Update(historySavedMsg{Generation: first, TurnIndex: 0, ID: 42})
	if m.turns[0].HistoryID != nil {
		t.Fatalf("a save from the kept chat landed on the open one")
	}
	if id := m.threads[0].turns[0].HistoryID; id == nil || *id != 42 {
		t.Fatalf("the save should reach the kept chat, got %v", id)
	}
	m.Update(historySavedMsg{Generation: first, Epoch: m.historyEpoch - 1, TurnIndex: 0, ID: 7})
	if id := m.threads[0].turns[0].HistoryID; *id != 42 {
		t.Fatalf("a save from before history was cleared should be ignored")
	}
}

func TestSideChatSavesAsABranchOfItsParent(t *testing.T) {
	store := newHistoryStore(t)
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"one": "1", "two": "2", "three": "3"}}
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, llm, ModelOptions{HistoryStore: store})
	ask(t, m, "one")
	parent := m.generation
	oneID := *m.turns[0].HistoryID

	// The parent's save lands after the branch is made.
	m.turns[0].HistoryID = nil
	drive(m, m.runSlashCommand("/side"))
	m.Update(historySavedMsg{Generation: parent, Epoch: m.historyEpoch, TurnIndex: 0, ID: oneID})
	ask(t, m, "two")
	thread, err := store.Thread(*m.turns[0].HistoryID)
	if err != nil || len(thread) != 2 || thread[0].Query != "one" || thread[1].Query != "two" {
		t.Fatalf("the side chat should continue one in history, got %v %v", thread, err)
	}

	drive(m, m.runSlashCommand("/back"))
	ask(t, m, "three")
	thread, _ = store.Thread(*m.turns[1].HistoryID)
	if len(thread) != 2 || thread[0].Query != "one" || thread[1].Query != "three" {
		t.Fatalf("the parent should continue one, got %v", thread)
	}
	leaves, _ := store.ResumeCandidates(10, "")
	if got := queries(recordTurns(leaves)); len(got) != 2 {
		t.Fatalf("both branches should be resumable, got %v", got)
	}

	// /clear-history forgets every chat's saved ids, kept ones included.
	drive(m, m.runSlashCommand("/clear-history"))
	if m.turns[0].HistoryID != nil || m.threads[0].turns[0].HistoryID != nil || m.threads[0].side.turns[0].HistoryID != nil {
		t.Fatalf("clearing history should forget saved ids in every chat")
	}
}

func recordTurns(records []historypkg.SearchRecord) []Turn {
	turns := make([]Turn, 0, len(records))
	for _, record := range records {
		turns = append(turns, Turn{Query: record.Query})
	}
	return turns
}

func TestThreadPickerClosesAndNewFromPicker(t *testing.T) {
	llm := &fakeLLMProvider{name: "fake/model", responses: map[string]string{"one": "1", "two": "2"}}
	m := newTestModel(t, DefaultConfig(), &fakeSearchProvider{}, llm, ModelOptions{})
	m.Init()
	ask(t, m, "one")
	drive(m, m.runSlashCommand("/new"))
	ask(t, m, "two")
	m.cmdThreads(nil)
	m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	if len(m.threads) != 0 {
		t.Fatalf("x should close the selected kept chat")
	}
	drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}}))
	if len(m.turns) != 0 || len(m.threads) != 1 || m.focus != focusInput {
		t.Fatalf("n should start a new chat and keep two, got turns=%d kept=%d", len(m.turns), len(m.threads))
	}
	assertTypingReachesInput(t, m, "after n in the chat list")
	m.cmdThreads(nil)
	drive(m, m.handleKey(tea.KeyMsg{Type: tea.KeyEsc}))
	assertTypingReachesInput(t, m, "after closing the chat list")
}
