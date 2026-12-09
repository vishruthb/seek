package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	projectctx "seek/internal/context"
	historypkg "seek/internal/history"
	llmpkg "seek/internal/llm"
	searchpkg "seek/internal/search"
	"seek/internal/ui"
)

// phase is where the current request is. Exactly one holds at a time.
type phase int

const (
	phaseIdle phase = iota
	phaseSearching
	phaseReading
	phaseWriting
)

// focus is what receives keys.
type focus int

const (
	focusInput focus = iota
	focusReader
	focusSources
	focusFind
	focusCodes
	focusResume
	focusSettings
	focusThreads
)

type (
	searchCompleteMsg struct {
		RequestID int
		Results   []searchpkg.SearchResult
		Recalled  []historypkg.SearchRecord
		Err       error
	}
	tokenMsg struct {
		RequestID int
		Text      string
	}
	reasoningMsg struct {
		RequestID int
		Text      string
	}
	streamDoneMsg struct {
		RequestID int
	}
	streamErrMsg struct {
		RequestID int
		Err       error
	}
	// streamBatchMsg carries every stream event that was queued when the UI
	// read the stream, so a fast backend costs one Update, not one per token.
	streamBatchMsg struct {
		RequestID int
		Text      string
		Reasoning string
		Done      bool
		Err       error
	}
	renderFrameMsg     struct{}
	startQueryMsg      struct{ Query string }
	startPipedQueryMsg struct{ Input PipedInput }
	clipboardResultMsg struct {
		Label string
		Err   error
		Lines int
	}
	browserResultMsg struct{ Err error }
	historySavedMsg  struct {
		Generation int
		Epoch      int
		TurnIndex  int
		ID         int64
		Err        error
	}
	releaseCheckMsg struct {
		Latest string
		Err    error
	}
	flashClearMsg   struct{ Seq int }
	modelsLoadedMsg struct {
		Models []llmpkg.ModelInfo
		Err    error
		Show   bool
	}
)

// Timer delays are variables so tests can shrink them.
var (
	flashDelay       = 2 * time.Second
	updateFlashDelay = 6 * time.Second
	frameInterval    = 33 * time.Millisecond
	// rewarmInterval is how long connections sit before a keystroke or a
	// search reopens them. Idle connections are dropped after 90 seconds.
	rewarmInterval = 45 * time.Second
)

type ModelOptions struct {
	ProjectContext *projectctx.ProjectContext
	WorkingDir     string
	HistoryStore   *historypkg.HistoryStore
	OpenRecord     *historypkg.SearchRecord
	ResumeRecords  []historypkg.SearchRecord
	ResumePicker   []historypkg.SearchRecord
	PipedInput     *PipedInput
}

// printState tracks how much of a turn inline mode has written to the
// terminal's scrollback.
type printState struct {
	header bool
	blocks int
	footer bool
}

type model struct {
	config Config
	styles ui.Styles
	width  int
	height int

	fullscreen    bool
	startedInline bool
	focus         focus
	phase         phase
	quitting      bool

	input   textinput.Model
	find    textinput.Model
	spinner spinner.Model
	reader  scroller

	llmProvider  llmpkg.LLMProvider
	orchestrator *Orchestrator
	historyStore *historypkg.HistoryStore

	turns      []Turn
	printed    []printState
	printedAny bool
	// generation is the open chat's id. A save that finishes after a
	// switch finds its chat by it.
	generation int
	// historyEpoch changes when history is cleared, so a save that was in
	// flight does not hand back an id that no longer exists.
	historyEpoch int

	// threads are the chats kept aside, newest first; side is set when the
	// open chat is a side chat.
	threads        []thread
	threadSeq      int
	side           *sideChat
	threadIndexSel int
	// switchRefused is set when a chat switch waited on an answer, so the
	// command typed for it goes back into the input.
	switchRefused bool

	startupQuery      string
	initialPipedInput *PipedInput
	pipedExpanded     bool

	requestID  int
	requestCtx context.Context
	cancel     context.CancelFunc
	streamSub  chan tea.Msg
	searchAt   time.Time
	answerAt   time.Time
	searchMs   int64
	lastTiming SearchTiming
	reasoning  string
	// busySince is when the current question started, for the shimmer.
	busySince time.Time
	// updateLatest is a newer release found at startup, or empty.
	updateLatest string

	renderDirty bool
	frameArmed  bool
	inlineCache blockCache
	readerCache blockCache
	autoScroll  bool
	newContent  bool
	overlay     string
	// lastTurnLine is where the last turn starts in the reader.
	lastTurnLine int

	findQuery   string
	findMatches []int
	findIndex   int
	sourceIndex int
	// sourcesReturn is the focus the source list goes back to.
	sourcesReturn focus
	codeBlocks    []CodeBlock
	codeIndex     int

	resumeCandidates []historypkg.SearchRecord
	resumeIndex      int

	edit            textinput.Model
	settingsIndex   int
	warmedAt        time.Time
	spend           sessionUsage
	settingsEditing bool

	suggest          suggestState
	localFiles       []string
	localFilesLoaded bool
	models           []llmpkg.ModelInfo
	modelsLoading    bool

	notes []string

	// asked is this session's questions, oldest first, with saved ones
	// from earlier sessions before them once ↑ first needs them. askedPos
	// is the one in the input while browsing them, or -1; askedDraft is
	// what was typed before browsing began.
	asked       []string
	askedLoaded bool
	askedPos    int
	askedDraft  string
	// queued is a question asked while an answer streamed.
	queued string

	flashText   string
	flashKind   string
	flashSeq    int
	printOnExit bool

	workingDir             string
	projectContext         *projectctx.ProjectContext
	detectedProjectContext *projectctx.ProjectContext
}

func NewModelWithOptions(cfg Config, initialQuery string, searchProvider searchpkg.SearchProvider, llmProvider llmpkg.LLMProvider, options ModelOptions) *model {
	// Ask the terminal for its theme now, before Bubble Tea owns stdin. A
	// fixed theme skips the question and its wait.
	primeThemeDetection(cfg.Theme)
	styles := ui.LoadTheme(resolveThemePreference(cfg.Theme))
	spin := spinner.New()
	spin.Spinner = spinner.Spinner{Frames: ui.SpinnerFrames, FPS: time.Second / 12}

	projectContext := cloneProjectContext(options.ProjectContext)
	m := &model{
		config:                 cfg,
		styles:                 styles,
		fullscreen:             cfg.Display == "fullscreen",
		startedInline:          cfg.Display != "fullscreen",
		input:                  newTextInput("› ", "Ask anything"),
		find:                   newTextInput("/ ", "Find in answer"),
		edit:                   newTextInput("", ""),
		spinner:                spin,
		llmProvider:            llmProvider,
		warmedAt:               time.Now(),
		orchestrator:           NewOrchestrator(searchProvider, llmProvider, cfg.MaxResults, cfg.OutputFormat, projectContext),
		historyStore:           options.HistoryStore,
		startupQuery:           strings.TrimSpace(initialQuery),
		initialPipedInput:      clonePipedInput(options.PipedInput),
		resumeCandidates:       append([]historypkg.SearchRecord(nil), options.ResumePicker...),
		autoScroll:             true,
		askedPos:               -1,
		printOnExit:            cfg.PrintOnExit,
		workingDir:             strings.TrimSpace(options.WorkingDir),
		projectContext:         projectContext,
		detectedProjectContext: cloneProjectContext(options.ProjectContext),
	}
	m.applyThemeStyles()
	m.setNotes(loadNotes())

	switch {
	case len(options.ResumeRecords) > 0:
		m.loadHistoryRecords(options.ResumeRecords)
	case options.OpenRecord != nil:
		m.loadHistoryRecords([]historypkg.SearchRecord{*options.OpenRecord})
	case options.ResumePicker != nil:
		m.focus = focusResume
	}
	return m
}

func newTextInput(prompt, placeholder string) textinput.Model {
	input := textinput.New()
	input.Prompt = prompt
	input.Placeholder = placeholder
	input.CharLimit = 2000
	return input
}

func (m *model) Init() tea.Cmd {
	cmds := []tea.Cmd{cachedUpdateCheckCmd(version)}
	switch {
	case m.initialPipedInput != nil:
		cmds = append(cmds, emitPipedQuery(*m.initialPipedInput))
	case m.startupQuery != "":
		cmds = append(cmds, emitQuery(m.startupQuery))
	}
	if m.focus == focusInput {
		cmds = append(cmds, m.input.Focus())
	}
	return tea.Batch(cmds...)
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.input.Width = max(1, msg.Width-4)
		m.find.Width = max(1, msg.Width-4)
		m.refreshReader(false)
		return m, m.commitInline()

	case spinner.TickMsg:
		if m.phase == phaseIdle {
			return m, nil
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case startQueryMsg:
		return m, m.beginQuery(msg.Query)

	case startPipedQueryMsg:
		return m, m.beginPipedQuery(msg.Input)

	case searchCompleteMsg:
		return m, m.handleSearchComplete(msg)

	case tokenMsg:
		return m, m.handleStreamBatch(streamBatchMsg{RequestID: msg.RequestID, Text: msg.Text})
	case reasoningMsg:
		return m, m.handleStreamBatch(streamBatchMsg{RequestID: msg.RequestID, Reasoning: msg.Text})
	case streamDoneMsg:
		return m, m.handleStreamBatch(streamBatchMsg{RequestID: msg.RequestID, Done: true})
	case streamErrMsg:
		return m, m.handleStreamBatch(streamBatchMsg{RequestID: msg.RequestID, Err: msg.Err})
	case streamBatchMsg:
		return m, m.handleStreamBatch(msg)

	case renderFrameMsg:
		m.frameArmed = false
		if !m.renderDirty {
			return m, nil
		}
		m.refreshReader(false)
		return m, m.commitInline()

	case historySavedMsg:
		if msg.Err != nil || msg.Epoch != m.historyEpoch {
			return m, nil
		}
		turns := m.turns
		if msg.Generation != m.generation {
			i := m.threadIndex(msg.Generation)
			if i < 0 {
				return m, nil
			}
			turns = m.threads[i].turns
		}
		if msg.TurnIndex >= 0 && msg.TurnIndex < len(turns) {
			turns[msg.TurnIndex].HistoryID = int64Ptr(msg.ID)
		}
		return m, nil

	case releaseCheckMsg:
		if latest := strings.TrimSpace(msg.Latest); latest != "" && msg.Err == nil {
			// The flash catches the eye; the hint and the line printed on
			// quit keep the notice where a missed flash would lose it.
			m.updateLatest = latest
			return m, m.flashFor(updateNotice(latest), "warning", updateFlashDelay)
		}
		return m, nil

	case usageLoadedMsg:
		return m, m.showOverlay(m.usageMarkdown(msg.Facts, msg.Err))

	case modelsLoadedMsg:
		m.modelsLoading = false
		if msg.Err != nil {
			if msg.Show {
				return m, m.flash("Model list failed: "+friendlyError(msg.Err, m.config), "error")
			}
			return m, nil
		}
		m.models = msg.Models
		m.refreshSuggestions()
		if msg.Show {
			return m, m.showOverlay(modelListMarkdown(m.models, activeModel(m.config)))
		}
		return m, nil

	case clipboardResultMsg:
		if msg.Err != nil {
			return m, m.flash("Copy failed: "+msg.Err.Error(), "error")
		}
		label := msg.Label
		if msg.Lines > 0 {
			label = fmt.Sprintf("%s (%d lines)", msg.Label, msg.Lines)
		}
		return m, m.flash("Copied "+label, "success")

	case browserResultMsg:
		if msg.Err != nil {
			return m, m.flash("Open failed: "+msg.Err.Error(), "error")
		}
		return m, nil

	case flashClearMsg:
		if msg.Seq == m.flashSeq {
			m.flashText, m.flashKind = "", ""
		}
		return m, nil

	case tea.KeyMsg:
		return m, m.handleKey(msg)
	}

	var cmd tea.Cmd
	switch m.focus {
	case focusInput:
		m.input, cmd = m.input.Update(msg)
	case focusFind:
		m.find, cmd = m.find.Update(msg)
	case focusSettings:
		if m.settingsEditing {
			m.edit, cmd = m.edit.Update(msg)
		}
	}
	return m, cmd
}

func (m *model) flash(text, kind string) tea.Cmd {
	return m.flashFor(text, kind, flashDelay)
}

// flashFor shows a status message. Each message carries a sequence number
// so an older timer never clears a newer message.
func (m *model) flashFor(text, kind string, duration time.Duration) tea.Cmd {
	m.flashSeq++
	m.flashText, m.flashKind = text, kind
	seq := m.flashSeq
	return tea.Tick(duration, func(time.Time) tea.Msg { return flashClearMsg{Seq: seq} })
}

func (m *model) applyThemeStyles() {
	m.styles = ui.LoadTheme(resolveThemePreference(m.config.Theme))
	m.spinner.Style = m.styles.Accent
	for _, input := range []*textinput.Model{&m.input, &m.find, &m.edit} {
		input.PromptStyle = m.styles.Accent
		input.PlaceholderStyle = m.styles.Muted
		input.Cursor.Style = m.styles.Accent
	}
	m.renderDirty = true
}

// FinalOutput is printed after the program exits: whatever inline mode has
// not yet written to scrollback, or the transcript when a full-screen
// session asked for it.
func (m *model) FinalOutput() string {
	if m.startedInline {
		return strings.TrimRight(m.pendingInlineOutput(), "\n")
	}
	if m.printOnExit {
		return strings.TrimSpace(m.composeTranscript())
	}
	return ""
}

func emitQuery(query string) tea.Cmd {
	return func() tea.Msg { return startQueryMsg{Query: query} }
}

func emitPipedQuery(input PipedInput) tea.Cmd {
	return func() tea.Msg { return startPipedQueryMsg{Input: input} }
}

func copyTextCmd(text, label string, lines int) tea.Cmd {
	return func() tea.Msg {
		return clipboardResultMsg{Label: label, Err: CopyToClipboard(text), Lines: lines}
	}
}

func openSourceCmd(targetURL, browser string) tea.Cmd {
	return func() tea.Msg { return browserResultMsg{Err: OpenBrowser(targetURL, browser)} }
}

func int64Ptr(value int64) *int64 { return &value }
