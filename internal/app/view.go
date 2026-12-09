package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"seek/internal/ui"
)

// scroller is a minimal line viewport.
type scroller struct {
	lines  []string
	offset int
	height int
}

func (s *scroller) SetLines(lines []string) { s.lines = lines; s.clamp() }
func (s *scroller) SetHeight(h int)         { s.height = max(1, h); s.clamp() }
func (s *scroller) maxOffset() int          { return max(0, len(s.lines)-max(1, s.height)) }
func (s *scroller) clamp()                  { s.offset = max(0, min(s.offset, s.maxOffset())) }
func (s *scroller) Scroll(n int)            { s.offset += n; s.clamp() }
func (s *scroller) Top()                    { s.offset = 0 }
func (s *scroller) Bottom()                 { s.offset = s.maxOffset() }
func (s *scroller) AtBottom() bool          { return s.offset >= s.maxOffset() }
func (s *scroller) Visible() []string {
	end := min(len(s.lines), s.offset+max(1, s.height))
	return s.lines[min(s.offset, end):end]
}

const (
	maxSuggestionRows = 6
	maxSourceRows     = 4
	maxPickerRows     = 10
	maxSettingsRows   = 17
)

func (m *model) View() string {
	if m.quitting || m.width <= 0 || m.height <= 0 {
		return ""
	}
	if m.fullscreen {
		return m.fullscreenView()
	}
	return m.inlineView()
}

func (m *model) inlineView() string {
	width := m.inlineWidth()
	footer := m.footerLines(width)
	var body []string
	switch m.focus {
	case focusResume:
		body = m.resumeRows(width, maxPickerRows)
	case focusThreads:
		body = m.threadRows(width, maxPickerRows)
	case focusCodes:
		body = m.codeRows(width, maxPickerRows)
	case focusSettings:
		body = m.settingsRows(width, maxSettingsRows)
	default:
		body = m.liveLines(width)
		body = append(body, m.reasoningLines(width)...)
	}
	if len(body) > 0 {
		body = append(body, "")
	}
	if m.printedAny {
		body = append([]string{""}, body...)
	}
	// Keep the live region inside the terminal: drop the oldest live lines.
	if room := m.height - len(footer); len(body) > room {
		body = body[len(body)-max(0, room):]
	}
	return fitLines(append(body, footer...), m.width)
}

func (m *model) fullscreenView() string {
	width := m.width
	header := []string{m.headerLine(width), ""}
	footer := m.footerLines(width - 1)
	for i := range footer {
		footer[i] = " " + footer[i]
	}

	var sources []string
	if m.overlay == "" && (m.focus == focusReader || m.focus == focusSources || m.focus == focusFind || m.focus == focusInput) {
		if idx := m.currentTurn(); idx >= 0 && len(m.turns[idx].Sources) > 0 && !m.busyWithoutSources() {
			rows := maxSourceRows
			sources = append(sources, " "+m.styles.Rule(min(width-2, m.readerWidth())))
			sources = append(sources, m.sourcePanel(idx, width-2, rows)...)
		}
	}

	bodyHeight := m.height - len(header) - len(footer) - len(sources) - 1
	var body []string
	switch {
	case m.focus == focusResume:
		body = indent(m.resumeRows(width-2, max(1, bodyHeight)))
	case m.focus == focusThreads:
		body = indent(m.threadRows(width-2, max(1, bodyHeight)))
	case m.focus == focusCodes:
		body = indent(m.codeRows(width-2, max(1, bodyHeight)))
	case m.focus == focusSettings:
		body = indent(m.settingsRows(width-2, max(1, bodyHeight)))
	case len(m.turns) == 0 && m.overlay == "":
		body = m.emptyState(width, bodyHeight)
	default:
		m.reader.SetHeight(bodyHeight)
		body = m.highlightFind(m.reader.Visible())
		if m.phase == phaseSearching || m.phase == phaseReading {
			for _, line := range m.reasoningLines(width - 2) {
				body = append(body, " "+line)
			}
		}
	}
	for len(body) < bodyHeight {
		body = append(body, "")
	}
	if len(body) > bodyHeight {
		body = body[:max(0, bodyHeight)]
	}
	lines := append(header, body...)
	lines = append(lines, sources...)
	lines = append(lines, "")
	lines = append(lines, footer...)
	return fitLines(lines, width)
}

// busyWithoutSources hides the empty source panel while searching.
func (m *model) busyWithoutSources() bool { return m.phase == phaseSearching }

func (m *model) headerLine(width int) string {
	left := " " + m.styles.Accent.Render(ui.Seal) + " " + m.styles.Bold.Render("seek") + "  " + m.styles.Muted.Render(m.llmProvider.Name())
	right := projectStackLabel(m.projectContext)
	if label := m.threadLabel(); label != "" {
		right = strings.TrimSpace(label + "  " + right)
	}
	return joinEnds(left, m.styles.Muted.Render(right)+" ", width)
}

func (m *model) emptyState(width, height int) []string {
	lines := m.styles.Mark(width - 2)
	for i, line := range lines {
		lines[i] = " " + line
	}
	pad := max(0, height-len(lines)-1)
	return append(make([]string, pad), lines...)
}

func (m *model) sourcePanel(idx, width, rows int) []string {
	sources := m.turns[idx].Sources
	m.sourceIndex = max(0, min(m.sourceIndex, len(sources)-1))
	start := max(0, min(m.sourceIndex-rows+1, len(sources)-rows))
	start = max(0, min(start, m.sourceIndex))
	var out []string
	for i := start; i < len(sources) && i < start+rows; i++ {
		out = append(out, " "+m.sourceRow(i, sources[i], width, m.focus == focusSources && i == m.sourceIndex))
	}
	return out
}

// footerLines is the input (when focused), then suggestions or the status.
func (m *model) footerLines(width int) []string {
	var lines []string
	if m.queued != "" {
		lines = append(lines, m.styles.Muted.Render(ui.Truncate("next › "+sanitizeInlineText(m.queued), width)))
	}
	switch m.focus {
	case focusInput:
		m.input.Placeholder = m.inputPlaceholder()
		lines = append(lines, m.input.View())
	case focusFind:
		lines = append(lines, m.find.View())
	}
	if m.focus == focusInput && len(m.suggest.items) > 0 {
		return append(lines, m.suggestionRows(width)...)
	}
	return append(lines, m.statusLine(width))
}

func (m *model) statusLine(width int) string {
	var left string
	switch {
	case m.flashText != "":
		style := m.styles.Muted
		switch m.flashKind {
		case "error":
			style = m.styles.Error
		case "success":
			style = m.styles.Success
		case "warning":
			style = m.styles.Warning
		}
		left = style.Render(m.flashText)
	case m.busy():
		left = m.spinner.View() + " " + m.shimmerLabel(m.phaseLabel())
	default:
		left = m.styles.Muted.Render(m.idleHint())
	}
	right := m.llmProvider.Name()
	if stack := projectStackLabel(m.projectContext); stack != "" && !m.fullscreen {
		right += "  " + stack
	}
	if m.focus == focusInput && !m.busy() && len(m.turns) > 0 && m.flashText == "" {
		if m.fullscreen {
			right = "↑↓ scroll"
			if len(m.turns[m.currentTurn()].Sources) > 0 && m.overlay == "" {
				right = "↑↓ scroll  tab sources"
			}
		} else {
			right = "ctrl+o full screen  " + right
		}
	}
	return joinEnds(left, m.styles.Muted.Render(right), width)
}

func (m *model) phaseLabel() string {
	switch m.phase {
	case phaseSearching:
		if idx := m.currentTurn(); idx >= 0 && m.turns[idx].reused {
			return "Reusing the last sources"
		}
		if !m.orchestrator.WebSearchEnabled() {
			return "Answering without web search"
		}
		return "Searching the web"
	case phaseReading:
		if m.reasoning != "" {
			return "Thinking"
		}
		// With no sources, as without a Tavily key, there is nothing to read.
		if idx := m.currentTurn(); idx >= 0 && len(m.turns[idx].Sources) > 0 {
			return fmt.Sprintf("Reading %d sources", len(m.turns[idx].Sources))
		}
		return "Thinking"
	default:
		hint := "esc to stop"
		if m.fullscreen && m.focus != focusInput {
			hint = "q to stop"
		}
		return "Writing  " + hint
	}
}

// inputPlaceholder says what the empty input does next, so the way to
// browse an answer is in view where the cursor is.
func (m *model) inputPlaceholder() string {
	// Inline, the status line already offers ctrl+o.
	switch {
	case m.busy():
		return "Ask next. It goes when this answer finishes"
	case m.fullscreen && m.overlay != "":
		return "Ask anything, or esc to close"
	case len(m.turns) == 0:
		return "Ask anything"
	case m.fullscreen:
		return "Ask a follow-up, or esc to browse the answer"
	}
	return "Ask a follow-up"
}

func (m *model) idleHint() string {
	switch m.focus {
	case focusSources:
		return "j/k move  o open  y copy link  tab back"
	case focusFind:
		return "enter find  esc cancel"
	case focusCodes:
		return "1-9 or enter copy  esc back"
	case focusResume:
		return "enter resume  esc back"
	case focusThreads:
		return "enter open  n new  s side chat  x close  esc back"
	case focusSettings:
		return settingsHelpLine(m)
	case focusReader:
		if m.overlay != "" {
			return "esc back"
		}
		hint := "j/k scroll  tab sources  / find  y copy  Y code  esc ask"
		if m.hasPipedInput() {
			hint += "  e input"
		}
		if m.newContent {
			hint += "  G newest"
		}
		if len(m.findMatches) > 0 {
			hint += fmt.Sprintf("  n/N %d/%d", m.findIndex+1, len(m.findMatches))
		}
		if m.startedInline {
			return hint + "  q back"
		}
		return hint + "  q quit"
	}
	// Timing belongs to the last answer. A turn that failed has none, so the
	// previous answer's figures are not shown under it.
	if t := m.lastTiming; t.TotalMs > 0 && len(m.turns) > 0 && m.turns[m.currentTurn()].Error == "" {
		if !m.orchestrator.WebSearchEnabled() {
			return "Answered in " + seconds(t.LLMMs)
		}
		if idx := m.currentTurn(); idx >= 0 && m.turns[idx].reused {
			return fmt.Sprintf("Reused the last sources, answered in %s. /retry searches again", seconds(t.LLMMs))
		}
		return fmt.Sprintf("Searched in %s, answered in %s", seconds(t.SearchMs), seconds(t.LLMMs))
	}
	if len(m.turns) == 0 {
		if !m.orchestrator.WebSearchEnabled() {
			return "Set TAVILY_API_KEY to search the web"
		}
		if m.updateLatest != "" {
			return updateNotice(m.updateLatest)
		}
		return "/ for commands, @[file] to attach a file"
	}
	return ""
}

// updateNotice is the message for a newer release, shown on start and
// printed again on quit.
func updateNotice(latest string) string {
	return "Seek " + latest + " is out. Run seek --update"
}

// shimmerLabel draws the busy label in the muted color with a band of the
// text color sweeping across it, at the spinner's pace.
func (m *model) shimmerLabel(label string) string {
	p := m.styles.Palette
	step := int(time.Since(m.busySince) / (time.Second / 12))
	return ui.Shimmer(label, step,
		m.styles.Muted,
		m.styles.Text,
		lipgloss.NewStyle().Foreground(lipgloss.Color(ui.Blend(p.Muted, p.Text, 0.5))),
	)
}

func seconds(ms int64) string { return fmt.Sprintf("%.1fs", float64(ms)/1000) }

// Thinking is previewed as a short paragraph: the newest lines of it,
// wrapped at a reading width. The text is wrapped from its start, so lines
// already shown keep their breaks and only the last line grows.
const (
	maxReasoningLines = 4
	reasoningWidth    = 76
)

// reasoningLines previews the model's thinking while no answer text exists.
func (m *model) reasoningLines(width int) []string {
	if m.reasoning == "" || m.phase != phaseReading {
		return nil
	}
	// Models mark their thinking up with bold headings; the preview is plain.
	text := strings.NewReplacer("**", "", "__", "").Replace(m.reasoning)
	text = strings.Join(strings.Fields(text), " ")
	wrapped := strings.Split(ansi.Wrap(text, max(10, min(width-2, reasoningWidth)), ""), "\n")
	if len(wrapped) > maxReasoningLines {
		wrapped = wrapped[len(wrapped)-maxReasoningLines:]
	}
	lines := make([]string, len(wrapped))
	for i, line := range wrapped {
		lines[i] = "  " + m.styles.Muted.Italic(true).Render(line)
	}
	return lines
}

func (m *model) suggestionRows(width int) []string {
	items := m.suggest.items
	start := max(0, min(m.suggest.index-maxSuggestionRows+1, len(items)-maxSuggestionRows))
	start = max(0, min(start, m.suggest.index))
	titleWidth := 0
	for _, item := range items {
		titleWidth = max(titleWidth, ansi.StringWidth(item.Title))
	}
	titleWidth = min(titleWidth, max(8, width/3))
	var rows []string
	for i := start; i < len(items) && i < start+maxSuggestionRows; i++ {
		item := items[i]
		marker, title := "  ", ui.PadRight(item.Title, titleWidth)
		if i == m.suggest.index {
			marker, title = m.styles.Accent.Render("› "), m.styles.Accent.Render(title)
		}
		row := marker + title
		if item.Detail != "" && width-titleWidth-4 > 10 {
			row += "  " + m.styles.Muted.Render(ui.Truncate(item.Detail, width-titleWidth-4))
		}
		rows = append(rows, row)
	}
	if len(items) > maxSuggestionRows {
		rows = append(rows, m.styles.Faint.Render(fmt.Sprintf("  %d of %d", m.suggest.index+1, len(items))))
	}
	return rows
}

func (m *model) resumeRows(width, height int) []string {
	if len(m.resumeCandidates) == 0 {
		return []string{m.styles.Muted.Render("No saved chats yet.")}
	}
	m.resumeIndex = max(0, min(m.resumeIndex, len(m.resumeCandidates)-1))
	rows := max(1, height-1)
	start := max(0, min(m.resumeIndex-rows+1, len(m.resumeCandidates)-rows))
	start = max(0, min(start, m.resumeIndex))
	lines := []string{m.styles.Muted.Render("Resume a chat")}
	for i := start; i < len(m.resumeCandidates) && i < start+rows; i++ {
		record := m.resumeCandidates[i]
		meta := humanizeAge(record.CreatedAt)
		if record.ProjectStack != "" {
			meta += "  " + record.ProjectStack
		}
		query := ui.Truncate(sanitizeInlineText(record.Query), max(8, width-ansi.StringWidth(meta)-4))
		marker := "  "
		if i == m.resumeIndex {
			marker, query = m.styles.Accent.Render("› "), m.styles.Accent.Render(query)
		}
		lines = append(lines, joinEnds(marker+query, m.styles.Muted.Render(meta), width))
	}
	return lines
}

func (m *model) codeRows(width, height int) []string {
	lines := []string{m.styles.Muted.Render("Copy a code block")}
	for i, block := range m.codeBlocks {
		if len(lines) >= max(2, height) {
			break
		}
		first, _, _ := strings.Cut(block.Content, "\n")
		label := fmt.Sprintf("%d  %s  %s", i+1, fallbackString(block.Language, "text"), strings.TrimSpace(first))
		marker := "  "
		label = ui.Truncate(label, width-2)
		if i == m.codeIndex {
			marker, label = m.styles.Accent.Render("› "), m.styles.Accent.Render(label)
		}
		lines = append(lines, marker+label)
	}
	return lines
}

func (m *model) highlightFind(lines []string) []string {
	if len(m.findMatches) == 0 {
		return lines
	}
	query := strings.TrimSpace(m.findQuery)
	current := m.findMatches[m.findIndex]
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = line
		abs := m.reader.offset + i
		for _, match := range m.findMatches {
			if match == abs {
				style := m.styles.Match
				if abs == current {
					style = m.styles.Current
				}
				out[i] = highlightMatches(ansi.Strip(line), query, style.Render)
				break
			}
		}
	}
	return out
}

func highlightMatches(text, query string, paint func(...string) string) string {
	lowerText, lowerQuery := strings.ToLower(text), strings.ToLower(query)
	if query == "" || len(lowerText) != len(text) {
		return text
	}
	var b strings.Builder
	for {
		i := strings.Index(lowerText, lowerQuery)
		if i < 0 {
			b.WriteString(text)
			return b.String()
		}
		b.WriteString(text[:i])
		b.WriteString(paint(text[i : i+len(query)]))
		text, lowerText = text[i+len(query):], lowerText[i+len(query):]
	}
}

func joinEnds(left, right string, width int) string {
	rightWidth := ansi.StringWidth(right)
	if rightWidth+2 > width/2 {
		right, rightWidth = "", 0
	}
	left = ui.Truncate(left, width-rightWidth-2)
	gap := width - ansi.StringWidth(left) - rightWidth
	if right == "" || gap < 2 {
		return left
	}
	return left + strings.Repeat(" ", gap) + right
}

// fitLines truncates each line to width and joins them.
func fitLines(lines []string, width int) string {
	for i, line := range lines {
		if ansi.StringWidth(line) > width {
			lines[i] = ansi.Truncate(line, width, "")
		}
	}
	return strings.Join(lines, "\n")
}

func indent(lines []string) []string {
	for i := range lines {
		lines[i] = " " + lines[i]
	}
	return lines
}

func (m *model) hasPipedInput() bool {
	for _, turn := range m.turns {
		if turn.PipedInput != nil {
			return true
		}
	}
	return false
}
