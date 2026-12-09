package app

import (
	"context"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	historypkg "seek/internal/history"
	llmpkg "seek/internal/llm"
	searchpkg "seek/internal/search"
)

func (m *model) currentTurn() int { return len(m.turns) - 1 }

func (m *model) busy() bool { return m.phase != phaseIdle }

func (m *model) beginQuery(query string) tea.Cmd {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil
	}
	m.rememberAsked(query)
	searchQuery, attached, err := prepareAttachedFiles(query, m.workingDir)
	if err != nil {
		m.focus = focusInput
		return tea.Batch(m.input.Focus(), m.flash("Attachment failed: "+err.Error(), "error"))
	}
	return m.startTurn(Turn{
		Query:         query,
		SearchQuery:   effectiveSearchQuery(query, searchQuery, attached),
		AttachedFiles: attached,
		IsFollowUp:    len(m.turns) > 0 || m.side != nil,
	}, false)
}

func (m *model) beginPipedQuery(input PipedInput) tea.Cmd {
	input.SearchQuery = strings.TrimSpace(input.SearchQuery)
	input.ErrorContext = strings.TrimSpace(sanitizeTerminalText(input.ErrorContext))
	input.FullOutput = strings.TrimSpace(sanitizeTerminalText(input.FullOutput))
	input.UserQuery = strings.TrimSpace(input.UserQuery)
	if input.ErrorContext == "" && input.FullOutput == "" {
		return nil
	}
	return m.startTurn(Turn{
		Query:       pipedDisplayQuery(input),
		SearchQuery: pipedEffectiveSearchQuery(input),
		PipedInput:  clonePipedInput(&input),
		IsFollowUp:  len(m.turns) > 0 || m.side != nil,
	}, false)
}

// retryLastTurn reruns the last turn in place, re-reading attachments.
func (m *model) retryLastTurn() tea.Cmd {
	idx := m.currentTurn()
	if idx < 0 {
		return nil
	}
	turn := m.turns[idx]
	if turn.PipedInput == nil {
		searchQuery, attached, err := prepareAttachedFiles(turn.Query, m.workingDir)
		if err != nil {
			return m.flash("Attachment failed: "+err.Error(), "error")
		}
		turn.SearchQuery = effectiveSearchQuery(turn.Query, searchQuery, attached)
		turn.AttachedFiles = attached
	}
	turn.Response, turn.Error, turn.Sources, turn.HistoryID = "", "", nil, nil
	return m.startTurn(turn, true)
}

// startTurn appends turn (or replaces the last one) and starts its search.
// A new turn that only reshapes the last answer reuses that answer's
// sources. A replaced turn (/retry) always searches.
func (m *model) startTurn(turn Turn, replace bool) tea.Cmd {
	m.stopActiveRequest()
	turn.results, turn.resultsKept, turn.reused, turn.recalled = nil, false, false, nil
	if !replace {
		if previous, ok := m.reusableTurn(turn); ok {
			turn.results, turn.reused = previous.results, true
		}
	}
	if previous, ok := m.turnBefore(replace); ok && !turn.reused && turn.PipedInput == nil && len(turn.AttachedFiles) == 0 && leansOnContext(turn.Query) {
		turn.SearchQuery = contextualSearchQuery(previous, turn.SearchQuery)
	}
	m.requestID++
	m.requestCtx, m.cancel = context.WithCancel(context.Background())
	if replace && len(m.turns) > 0 {
		m.turns[m.currentTurn()] = turn
		m.printed[m.currentTurn()] = printState{header: m.printed[m.currentTurn()].header}
	} else {
		m.turns = append(m.turns, turn)
		m.printed = append(m.printed, printState{})
	}
	m.phase = phaseSearching
	m.reasoning = ""
	m.busySince = time.Now()
	m.overlay = ""
	m.autoScroll, m.newContent = true, false
	m.findQuery, m.findMatches, m.findIndex = "", nil, 0
	m.sourceIndex = 0
	m.codeBlocks, m.codeIndex = nil, 0
	// The source list, find and reader mode belong to the old answer; the
	// input takes over. Pickers stay open.
	var focusCmd tea.Cmd
	switch m.focus {
	case focusSources, focusFind, focusReader:
		m.find.Blur()
		focusCmd = m.focusInput()
	}
	m.refreshReader(true)
	return tea.Batch(m.startSearch(), m.spinner.Tick, m.commitInline(), focusCmd)
}

// turnBefore is the answered turn a new turn follows: the last one, or the
// one before it when the last is being replaced.
func (m *model) turnBefore(replace bool) (Turn, bool) {
	idx := len(m.turns) - 1
	if replace {
		idx--
	}
	turn, ok := m.priorTurn(idx)
	if !ok || strings.TrimSpace(turn.Response) == "" {
		return Turn{}, false
	}
	return turn, true
}

// rewarm reopens the search and model connections in the background when
// they have likely gone idle, so a question asked after a pause skips DNS,
// TCP and TLS setup. It sends no query and spends no tokens.
func (m *model) rewarm() {
	if m.orchestrator == nil || time.Since(m.warmedAt) < rewarmInterval {
		return
	}
	m.warmedAt = time.Now()
	preconnect(m.orchestrator.searchProvider, m.llmProvider)
}

func (m *model) startSearch() tea.Cmd {
	idx := m.currentTurn()
	if idx < 0 || m.requestCtx == nil || m.orchestrator == nil {
		return nil
	}
	m.rewarm()
	m.searchAt = time.Now()
	m.answerAt = time.Time{}
	query := strings.TrimSpace(m.turns[idx].SearchQuery)
	if query == "" {
		query = strings.TrimSpace(m.turns[idx].Query)
	}
	ctx, orchestrator, requestID := m.requestCtx, m.orchestrator, m.requestID
	turn := m.turns[idx]
	if turn.reused {
		results := turn.results
		return func() tea.Msg { return searchCompleteMsg{RequestID: requestID, Results: results} }
	}
	var store *historypkg.HistoryStore
	if m.config.Memory && turn.PipedInput == nil {
		store = m.historyStore
	}
	question, projectDir, exclude := turn.Query, m.workingDir, m.openChatHistoryIDs()
	return func() tea.Msg {
		recalled := recallRelated(store, question, projectDir, exclude)
		results, err := orchestrator.Search(ctx, query)
		return searchCompleteMsg{RequestID: requestID, Results: results, Recalled: recalled, Err: err}
	}
}

func (m *model) handleSearchComplete(msg searchCompleteMsg) tea.Cmd {
	if msg.RequestID != m.requestID || m.phase != phaseSearching {
		return nil
	}
	m.searchMs = time.Since(m.searchAt).Milliseconds()
	idx := m.currentTurn()
	if msg.Err != nil {
		return m.failTurn(msg.Err)
	}
	results := sanitizeSearchResults(msg.Results)
	m.turns[idx].results, m.turns[idx].resultsKept = results, true
	m.turns[idx].Sources = sourcesFromSearchResults(results)
	m.turns[idx].recalled = msg.Recalled
	m.phase = phaseReading
	m.answerAt = time.Now()
	m.refreshReader(false)
	return m.startLLMStream(results)
}

func (m *model) startLLMStream(results []searchpkg.SearchResult) tea.Cmd {
	idx := m.currentTurn()
	if idx < 0 || m.requestCtx == nil {
		return nil
	}
	sub := make(chan tea.Msg, 256)
	m.streamSub = sub

	ctx := m.requestCtx
	turn := m.turns[idx]
	history := m.conversationHistory()
	attached := append([]AttachedFile(nil), turn.AttachedFiles...)
	recalled := turn.recalled
	piped := clonePipedInput(turn.PipedInput)
	requestID := m.requestID
	orchestrator := m.orchestrator

	go func() {
		defer close(sub)
		sawContent := false
		onDelta := func(delta llmpkg.Delta) {
			if delta.Reasoning != "" {
				sendStreamMsg(ctx, sub, reasoningMsg{RequestID: requestID, Text: delta.Reasoning})
			}
			if delta.Content != "" {
				sawContent = true
				sendStreamMsg(ctx, sub, tokenMsg{RequestID: requestID, Text: delta.Content})
			}
		}
		var (
			response string
			err      error
		)
		if piped != nil {
			response, err = orchestrator.StreamPipedAnswer(ctx, *piped, results, onDelta)
		} else {
			response, err = orchestrator.StreamAnswer(ctx, turn.Query, results, history, attached, recalled, onDelta)
		}
		if err != nil {
			sendStreamMsg(ctx, sub, streamErrMsg{RequestID: requestID, Err: err})
			return
		}
		if !sawContent && strings.TrimSpace(response) != "" {
			sendStreamMsg(ctx, sub, tokenMsg{RequestID: requestID, Text: response})
		}
		sendStreamMsg(ctx, sub, streamDoneMsg{RequestID: requestID})
	}()
	return waitForStream(sub)
}

func (m *model) handleStreamBatch(msg streamBatchMsg) tea.Cmd {
	idx := m.currentTurn()
	if msg.RequestID != m.requestID || idx < 0 || !m.busy() {
		return nil
	}
	if thought := sanitizeTerminalText(strings.ReplaceAll(msg.Reasoning, "\r", "")); thought != "" {
		m.reasoning = trimReasoning(m.reasoning + thought)
		m.renderDirty = true
	}
	if text := sanitizeTerminalText(strings.ReplaceAll(msg.Text, "\r", "")); text != "" {
		m.phase = phaseWriting
		m.turns[idx].Response += text
		m.renderDirty = true
	}
	switch {
	case msg.Err != nil:
		return m.failTurn(msg.Err)
	case msg.Done:
		return m.completeTurn()
	}
	cmds := []tea.Cmd{m.scheduleFrame()}
	if m.streamSub != nil {
		cmds = append(cmds, waitForStream(m.streamSub))
	}
	return tea.Batch(cmds...)
}

func (m *model) scheduleFrame() tea.Cmd {
	if !m.renderDirty || m.frameArmed {
		return nil
	}
	m.frameArmed = true
	return tea.Tick(frameInterval, func(time.Time) tea.Msg { return renderFrameMsg{} })
}

func (m *model) completeTurn() tea.Cmd {
	idx := m.currentTurn()
	llmMs := int64(0)
	if !m.answerAt.IsZero() {
		llmMs = time.Since(m.answerAt).Milliseconds()
	}
	m.lastTiming = SearchTiming{SearchMs: m.searchMs, LLMMs: llmMs, TotalMs: m.searchMs + llmMs}
	m.recordUsage(true)
	m.finishRequest()
	m.refreshReader(m.autoScroll)
	if next := m.queued; next != "" {
		// The answer prints before the queued question starts.
		m.queued = ""
		return tea.Batch(tea.Sequence(m.commitInline(), emitQuery(next)), m.saveTurnToHistoryCmd(idx))
	}
	return tea.Batch(m.commitInline(), m.saveTurnToHistoryCmd(idx))
}

func (m *model) failTurn(err error) tea.Cmd {
	idx := m.currentTurn()
	m.recordUsage(false)
	m.finishRequest()
	if idx >= 0 {
		m.turns[idx].Error = friendlyError(err, m.config)
	}
	m.unqueue()
	m.refreshReader(false)
	return m.commitInline()
}

// stopActiveRequest cancels the request in flight. A partial answer stays.
func (m *model) stopActiveRequest() {
	if m.cancel != nil {
		m.cancel()
	}
	if m.busy() {
		if idx := m.currentTurn(); idx >= 0 && strings.TrimSpace(m.turns[idx].Response) == "" && m.turns[idx].Error == "" {
			m.turns[idx].Error = "Stopped."
		}
	}
	m.unqueue()
	m.finishRequest()
}

// unqueue hands a queued question back when its turn will not come: into
// the input if it is empty; it is in the ↑ list either way.
func (m *model) unqueue() {
	if m.queued != "" && m.input.Value() == "" {
		m.setInput(m.queued)
		m.input.CursorEnd()
	}
	m.queued = ""
}

func (m *model) finishRequest() {
	m.cancel = nil
	m.requestCtx = nil
	m.streamSub = nil
	m.phase = phaseIdle
	m.reasoning = ""
	m.renderDirty = true
}

// conversationHistory is the turns before the current one, a side chat's
// branched-from turns first, capped at max_turns.
func (m *model) conversationHistory() []llmpkg.Message {
	idx := m.currentTurn()
	var earlier []Turn
	if m.side != nil {
		earlier = append(earlier, m.side.turns...)
	}
	earlier = append(earlier, m.turns[:max(0, idx)]...)
	history := make([]llmpkg.Message, 0)
	for _, turn := range earlier[max(0, len(earlier)-m.config.MaxTurns):] {
		content := turn.Query
		if turn.PipedInput != nil {
			content = strings.TrimSpace(buildPipedUserContent(*turn.PipedInput, nil))
		}
		history = append(history, llmpkg.Message{Role: "user", Content: content})
		if response := strings.TrimSpace(sanitizeAssistantResponse(turn.Response)); response != "" {
			history = append(history, llmpkg.Message{Role: "assistant", Content: response})
		}
	}
	return history
}

func (m *model) saveTurnToHistoryCmd(idx int) tea.Cmd {
	if m.historyStore == nil || idx < 0 || idx >= len(m.turns) {
		return nil
	}
	turn := m.turns[idx]
	if strings.TrimSpace(turn.Query) == "" || strings.TrimSpace(turn.Response) == "" {
		return nil
	}
	// Link to the closest earlier saved turn, so a failed turn in the
	// middle of a chat does not cut the thread for --resume.
	var parentID *int64
	if turn.IsFollowUp {
		for i := idx - 1; i >= 0; i-- {
			if id := m.turns[i].HistoryID; id != nil {
				parentID = int64Ptr(*id)
				break
			}
		}
		if parentID == nil {
			parentID = m.branchHistoryID()
		}
	}
	record := &historypkg.SearchRecord{
		Query:        turn.Query,
		Response:     sanitizeAssistantResponse(turn.Response),
		Sources:      convertSources(turn.Sources),
		ProjectDir:   m.workingDir,
		ProjectStack: projectStackLabel(m.projectContext),
		LLMBackend:   m.llmProvider.Name(),
		OutputFormat: m.config.OutputFormat,
		SearchMs:     m.lastTiming.SearchMs,
		LLMMs:        m.lastTiming.LLMMs,
		TotalMs:      m.lastTiming.TotalMs,
		IsFollowUp:   turn.IsFollowUp,
		ParentID:     parentID,
	}
	store, generation, epoch := m.historyStore, m.generation, m.historyEpoch
	return func() tea.Msg {
		id, err := store.Save(record)
		return historySavedMsg{Generation: generation, Epoch: epoch, TurnIndex: idx, ID: id, Err: err}
	}
}

func (m *model) loadHistoryRecords(records []historypkg.SearchRecord) {
	m.turns = make([]Turn, 0, len(records))
	m.printed = make([]printState, 0, len(records))
	for i, record := range records {
		m.turns = append(m.turns, Turn{
			Query:       record.Query,
			SearchQuery: record.Query,
			Response:    record.Response,
			Sources:     convertHistorySources(record.Sources),
			IsFollowUp:  i > 0 || record.IsFollowUp,
			HistoryID:   int64Ptr(record.ID),
		})
		m.printed = append(m.printed, printState{})
	}
	if n := len(records); n > 0 {
		last := records[n-1]
		m.lastTiming = SearchTiming{SearchMs: last.SearchMs, LLMMs: last.LLMMs, TotalMs: last.TotalMs}
	}
}

// waitForStream blocks for one stream event, then drains whatever else is
// already queued into a single batch. A terminal event (done or error) ends
// the batch so it is never dropped.
func waitForStream(sub <-chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-sub
		if !ok {
			return nil
		}
		var (
			batch streamBatchMsg
			text  strings.Builder
		)
		for !addStreamMsg(&batch, &text, msg) {
			select {
			case msg, ok = <-sub:
				if ok {
					continue
				}
			default:
			}
			break
		}
		batch.Text = text.String()
		return batch
	}
}

// addStreamMsg folds one stream event into batch and reports whether it was
// terminal.
func addStreamMsg(batch *streamBatchMsg, text *strings.Builder, msg tea.Msg) bool {
	switch msg := msg.(type) {
	case tokenMsg:
		batch.RequestID = msg.RequestID
		text.WriteString(msg.Text)
		return false
	case reasoningMsg:
		batch.RequestID = msg.RequestID
		batch.Reasoning += msg.Text
		return false
	case streamDoneMsg:
		batch.RequestID = msg.RequestID
		batch.Done = true
	case streamErrMsg:
		batch.RequestID = msg.RequestID
		batch.Err = msg.Err
	}
	return true
}

func sendStreamMsg(ctx context.Context, sub chan<- tea.Msg, msg tea.Msg) {
	select {
	case <-ctx.Done():
	case sub <- msg:
	}
}

// maxReasoningRunes bounds the thinking text kept for the preview. Past it
// the oldest part is dropped at a word, so the lines that stay keep their
// breaks and the preview does not shift on every update.
const maxReasoningRunes = 4000

func trimReasoning(text string) string {
	runes := []rune(text)
	if len(runes) <= maxReasoningRunes {
		return text
	}
	cut := len(runes) - maxReasoningRunes/2
	for cut < len(runes) && !unicode.IsSpace(runes[cut]) {
		cut++
	}
	return strings.TrimLeftFunc(string(runes[cut:]), unicode.IsSpace)
}

func lastRunes(value string, n int) string {
	runes := []rune(value)
	if len(runes) <= n {
		return value
	}
	return string(runes[len(runes)-n:])
}
