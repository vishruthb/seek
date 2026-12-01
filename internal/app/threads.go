package app

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	projectctx "seek/internal/context"
	"seek/internal/ui"
)

// A session holds several chats. One is open; the others wait in
// m.threads, newest first, with everything needed to pick them up again.
// /new starts a chat, /side branches the open one into a side chat that
// carries its context, /back returns, and ctrl+t lists them all.

// maxThreads caps the chats kept aside in one session.
const maxThreads = 20

// thread is a chat kept aside while another is open.
type thread struct {
	id         int
	turns      []Turn
	printed    []printState
	lastTiming SearchTiming
	side       *sideChat

	workingDir             string
	projectContext         *projectctx.ProjectContext
	detectedProjectContext *projectctx.ProjectContext
}

// sideChat is where a side chat branched off: the chat it came from and
// that chat's turns at the time, which the side chat carries as context.
type sideChat struct {
	parent int
	title  string
	turns  []Turn
	// branchTurn is the parent's last answered turn at the branch, or -1.
	branchTurn int
}

func (t thread) title() string { return threadTitle(t.turns, t.side) }

func threadTitle(turns []Turn, side *sideChat) string {
	for _, turn := range turns {
		if query := strings.TrimSpace(sanitizeInlineText(turn.Query)); query != "" {
			return query
		}
	}
	if side != nil {
		return "side chat"
	}
	return "new chat"
}

func (m *model) threadTitle() string { return threadTitle(m.turns, m.side) }

// switchBlocked refuses to change chats while an answer streams: the
// request writes to the open chat.
func (m *model) switchBlocked() tea.Cmd {
	if m.busy() {
		m.switchRefused = true
		return m.flash("Still answering. Wait, or press esc to stop it", "warning")
	}
	return nil
}

// stashThread puts the open chat aside, unless it is empty.
func (m *model) stashThread() {
	if len(m.turns) == 0 && m.side == nil {
		return
	}
	m.threads = append([]thread{{
		id:                     m.generation,
		turns:                  m.turns,
		printed:                m.printed,
		lastTiming:             m.lastTiming,
		side:                   m.side,
		workingDir:             m.workingDir,
		projectContext:         m.projectContext,
		detectedProjectContext: m.detectedProjectContext,
	}}, m.threads...)
	if len(m.threads) > maxThreads {
		m.threads = m.threads[:maxThreads]
	}
}

// openFreshThread opens an empty chat, optionally a side chat.
func (m *model) openFreshThread(side *sideChat) {
	m.threadSeq++
	m.generation = m.threadSeq
	m.turns, m.printed, m.lastTiming, m.side = nil, nil, SearchTiming{}, side
	m.resetThreadView()
}

// openThread opens a chat that is no longer in m.threads.
func (m *model) openThread(t thread) {
	m.generation = t.id
	m.turns, m.printed, m.lastTiming, m.side = t.turns, t.printed, t.lastTiming, t.side
	m.workingDir = t.workingDir
	m.projectContext, m.detectedProjectContext = t.projectContext, t.detectedProjectContext
	m.orchestrator.projectContext = m.projectContext
	m.resetThreadView()
}

// resetThreadView clears what belongs to the chat on screen.
func (m *model) resetThreadView() {
	m.overlay, m.initialPipedInput, m.pipedExpanded = "", nil, false
	m.findQuery, m.findMatches, m.findIndex = "", nil, 0
	m.sourceIndex, m.codeBlocks, m.codeIndex = 0, nil, 0
	m.autoScroll, m.newContent, m.lastTurnLine = true, false, 0
	m.reader.SetLines(nil)
	m.refreshReader(true)
}

// threadIndex finds a kept chat by id.
func (m *model) threadIndex(id int) int {
	for i, t := range m.threads {
		if t.id == id {
			return i
		}
	}
	return -1
}

// showThread prints a marker into inline scrollback, then the opened
// chat's last turn so the next question has its context on screen.
func (m *model) showThread(marker string) tea.Cmd {
	if n := len(m.printed); n > 0 {
		m.printed[n-1] = printState{}
	}
	if m.fullscreen || m.width <= 0 {
		return nil
	}
	text := m.styles.Muted.Render(marker)
	if m.printedAny {
		text = "\n" + text
	}
	m.printedAny = true
	if rest := m.collectInline(false); rest != "" {
		text += rest
	}
	return tea.Println(text)
}

func (m *model) cmdNew(args []string) tea.Cmd {
	if cmd := m.switchBlocked(); cmd != nil {
		return cmd
	}
	if len(m.turns) == 0 && m.side == nil {
		return tea.Batch(m.focusInput(), m.flash("New chat", "success"))
	}
	m.stashThread()
	m.openFreshThread(nil)
	var cmd tea.Cmd
	if !m.fullscreen && m.printedAny {
		cmd = tea.Println("\n" + m.styles.Rule(min(m.inlineWidth(), 24)))
	}
	return tea.Batch(cmd, m.focusInput(), m.flash("New chat. ctrl+t switches chats", "success"))
}

// cmdSide branches the open chat into a side chat that carries its turns as
// context, and asks the question given with it, if any.
func (m *model) cmdSide(args []string) tea.Cmd {
	if cmd := m.switchBlocked(); cmd != nil {
		return cmd
	}
	var context []Turn
	if m.side != nil {
		context = append(context, m.side.turns...)
	}
	branchTurn := -1
	for i, turn := range m.turns {
		if strings.TrimSpace(turn.Response) != "" {
			context = append(context, turn)
			branchTurn = i
		}
	}
	if len(context) == 0 {
		return m.flash("Nothing to branch from yet. Ask something first", "warning")
	}
	side := &sideChat{parent: m.generation, title: m.threadTitle(), turns: context, branchTurn: branchTurn}
	m.stashThread()
	m.openFreshThread(side)
	// The marker prints before the question does. The focus command stays
	// out of the sequence: its cursor blink would hold the question back.
	marker := m.showThread("↳ side chat from “" + ui.Truncate(side.title, 48) + "”. /back returns")
	var ask tea.Cmd
	if question := strings.TrimSpace(strings.Join(args, " ")); question != "" {
		ask = m.beginQuery(question)
	}
	return tea.Batch(m.focusInput(), tea.Sequence(marker, ask))
}

// cmdBack returns from a side chat to the chat it came from, or else to the
// chat opened before this one.
func (m *model) cmdBack(args []string) tea.Cmd {
	if cmd := m.switchBlocked(); cmd != nil {
		return cmd
	}
	target := -1
	if m.side != nil {
		target = m.threadIndex(m.side.parent)
	}
	if target < 0 && len(m.threads) > 0 {
		target = 0
	}
	if target < 0 {
		return m.flash("No other chat to go back to", "warning")
	}
	return m.switchToThread(target)
}

// switchToThread opens kept chat i and puts the open one aside.
func (m *model) switchToThread(i int) tea.Cmd {
	if cmd := m.switchBlocked(); cmd != nil {
		return cmd
	}
	// Out of the list first: stashing can push the last kept chat off it.
	t := m.threads[i]
	m.threads = append(m.threads[:i:i], m.threads[i+1:]...)
	m.stashThread()
	m.openThread(t)
	return tea.Batch(m.showThread("↩ "+ui.Truncate(m.threadTitle(), 60)), m.focusInput())
}

func (m *model) cmdThreads(args []string) tea.Cmd {
	m.threadIndexSel = 0
	if len(m.threads) > 0 {
		// The chat opened before this one, so ctrl+t then enter flips
		// between two chats.
		m.threadIndexSel = 1
	}
	m.input.Blur()
	m.focus = focusThreads
	return nil
}

// threadRows lists the open chat, then the kept ones.
func (m *model) threadRows(width, height int) []string {
	type row struct{ title, meta string }
	describe := func(turns []Turn, side *sideChat) string {
		meta := fmt.Sprintf("%d %s", len(turns), plural(len(turns), "turn", "turns"))
		if side != nil {
			meta = "side of " + ui.Truncate(side.title, 24) + "  " + meta
		}
		return meta
	}
	rows := []row{{m.threadTitle(), "open  " + describe(m.turns, m.side)}}
	for _, t := range m.threads {
		rows = append(rows, row{t.title(), describe(t.turns, t.side)})
	}
	m.threadIndexSel = max(0, min(m.threadIndexSel, len(rows)-1))
	visible := max(1, height-1)
	start := max(0, min(m.threadIndexSel-visible+1, len(rows)-visible))
	lines := []string{m.styles.Muted.Render("Chats")}
	for i := start; i < len(rows) && i < start+visible; i++ {
		r := rows[i]
		title := ui.Truncate(r.title, max(8, width-ansi.StringWidth(r.meta)-4))
		marker := "  "
		if i == m.threadIndexSel {
			marker, title = m.styles.Accent.Render("› "), m.styles.Accent.Render(title)
		}
		lines = append(lines, joinEnds(marker+title, m.styles.Muted.Render(r.meta), width))
	}
	return lines
}

func (m *model) handleThreadsKey(msg tea.KeyMsg) tea.Cmd {
	count := len(m.threads) + 1
	switch msg.String() {
	case "esc", "q", "ctrl+t":
		return m.closePicker()
	case "j", "down":
		m.threadIndexSel = min(m.threadIndexSel+1, count-1)
	case "k", "up":
		m.threadIndexSel = max(m.threadIndexSel-1, 0)
	case "n":
		return tea.Batch(m.closePicker(), m.cmdNew(nil))
	case "s":
		return tea.Batch(m.closePicker(), m.cmdSide(nil))
	case "x", "delete", "backspace":
		// Close a kept chat. The open one stays; saved turns stay in history.
		if i := m.threadIndexSel - 1; i >= 0 && i < len(m.threads) {
			m.threads = append(m.threads[:i:i], m.threads[i+1:]...)
			m.threadIndexSel = min(m.threadIndexSel, len(m.threads))
		}
	case "enter":
		if m.threadIndexSel == 0 {
			return m.closePicker()
		}
		if cmd := m.switchBlocked(); cmd != nil {
			return tea.Batch(m.closePicker(), cmd)
		}
		return tea.Batch(m.closePicker(), m.switchToThread(m.threadIndexSel-1))
	}
	return nil
}

// threadLabel names the open chat in the full-screen header.
func (m *model) threadLabel() string {
	switch {
	case m.side != nil:
		return "↳ side of " + ui.Truncate(m.side.title, 28)
	case len(m.threads) > 0:
		return fmt.Sprintf("%d chats  ctrl+t", len(m.threads)+1)
	}
	return ""
}

// priorTurn is the turn a new one follows: the open chat's last turn, or in
// a side chat with no turns yet, the last turn it branched from.
func (m *model) priorTurn(idx int) (Turn, bool) {
	if idx >= 0 && idx < len(m.turns) {
		return m.turns[idx], true
	}
	if idx < 0 && m.side != nil && len(m.side.turns) > 0 {
		return m.side.turns[len(m.side.turns)-1], true
	}
	return Turn{}, false
}

// branchHistoryID is the saved turn a side chat's first turn continues, so
// --resume on it brings back the chat it branched from.
func (m *model) branchHistoryID() *int64 {
	if m.side == nil {
		return nil
	}
	if i := m.threadIndex(m.side.parent); i >= 0 {
		// The parent may have been saved after the branch was made.
		parent := m.threads[i].turns
		for j := min(m.side.branchTurn, len(parent)-1); j >= 0; j-- {
			if id := parent[j].HistoryID; id != nil {
				return int64Ptr(*id)
			}
		}
	}
	for j := len(m.side.turns) - 1; j >= 0; j-- {
		if id := m.side.turns[j].HistoryID; id != nil {
			return int64Ptr(*id)
		}
	}
	return nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
