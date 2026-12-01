package app

import (
	"fmt"
	"regexp"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"seek/internal/ui"
)

var sourceTailRE = regexp.MustCompile(`(?is)\n{2,}(?:#{1,6}\s*|[*_]{0,2})?(sources?|references?|citations?|further reading)[*_]{0,2}\s*:?\s*[*_]{0,2}\s*\n`)

// maxReadingWidth keeps answer lines readable on wide terminals.
const maxReadingWidth = 100

func (m *model) inlineWidth() int { return max(20, min(m.width, maxReadingWidth)) }

func (m *model) readerWidth() int { return max(20, min(m.width-2, maxReadingWidth)) }

// answerBlocks returns the markdown blocks of turn idx and how many of them
// are sealed: final, never to change. While a turn streams, the last block
// may still grow, and a block that opens a sources section is held back
// because the finished answer may strip it.
func (m *model) answerBlocks(idx int) ([]string, int) {
	turn := m.turns[idx]
	final := idx != m.currentTurn() || !m.busy()
	if final {
		blocks := splitMarkdownBlocks(prepareMarkdownForRender(sanitizeAssistantResponse(turn.Response)))
		return blocks, len(blocks)
	}
	blocks := splitMarkdownBlocks(prepareMarkdownForRender(turn.Response))
	sealed := max(0, len(blocks)-1)
	for i := 0; i < sealed; i++ {
		if opensSourcesSection(blocks[i]) {
			sealed = i
			break
		}
	}
	return blocks, sealed
}

func opensSourcesSection(block string) bool {
	first, _, _ := strings.Cut(block, "\n")
	return sourceTailRE.MatchString("\n\n" + first + "\n")
}

func (m *model) renderKey(width int) string { return fmt.Sprintf("%d|%s", width, m.styles.Name) }

func (m *model) renderBlockFunc(width int) func(string) string {
	return func(block string) string { return ui.RenderMarkdown(m.styles.Markdown, width, block) }
}

// questionLines renders "› question" wrapped to width.
func (m *model) questionLines(turn Turn, width int) []string {
	query := sanitizeInlineText(turn.Query)
	wrapped := strings.Split(ansi.Wrap(query, max(1, width-2), ""), "\n")
	lines := make([]string, 0, len(wrapped)+2)
	for i, line := range wrapped {
		prefix := "  "
		if i == 0 {
			prefix = m.styles.Accent.Render("›") + " "
		}
		lines = append(lines, prefix+m.styles.Bold.Render(line))
	}
	if len(turn.AttachedFiles) > 0 {
		names := make([]string, 0, len(turn.AttachedFiles))
		for _, file := range turn.AttachedFiles {
			names = append(names, file.DisplayPath)
		}
		lines = append(lines, "  "+m.styles.Muted.Render(ui.Truncate("with "+strings.Join(names, ", "), width-2)))
	}
	if turn.PipedInput != nil {
		lines = append(lines, m.pipedLines(*turn.PipedInput, width)...)
	}
	return lines
}

func (m *model) pipedLines(input PipedInput, width int) []string {
	header := "  " + m.styles.Muted.Render(formatPipedInputHeader(input))
	if !m.pipedExpanded {
		if summary := firstPipedInputSummary(input); summary != "" {
			return []string{header, "  " + m.styles.Muted.Render(ui.Truncate(summary, width-2))}
		}
		return []string{header}
	}
	body := fallbackString(strings.TrimSpace(input.FullOutput), input.ErrorContext)
	rendered := ui.RenderMarkdown(m.styles.Markdown, width, "```text\n"+body+"\n```")
	return append([]string{header}, strings.Split(rendered, "\n")...)
}

func (m *model) errorLines(turn Turn, width int) []string {
	if strings.TrimSpace(turn.Error) == "" {
		return nil
	}
	lines := strings.Split(ansi.Wrap(turn.Error, width, ""), "\n")
	for i, line := range lines {
		lines[i] = m.styles.Error.Render(line)
	}
	return append(lines, m.styles.Muted.Render("ctrl+r to retry"))
}

func (m *model) sourceLines(turn Turn, width int) []string {
	lines := make([]string, 0, len(turn.Sources))
	for i, source := range turn.Sources {
		lines = append(lines, m.sourceRow(i, source, width, false))
	}
	return lines
}

func (m *model) sourceRow(i int, source Source, width int, selected bool) string {
	marker := m.styles.Muted.Render(fmt.Sprintf("[%d]", i+1))
	if selected {
		marker = m.styles.Accent.Render(fmt.Sprintf("[%d]", i+1))
	}
	title := fallbackString(source.Title, source.URL)
	domain := source.Domain
	room := width - ansi.StringWidth(fmt.Sprintf("[%d] ", i+1))
	if domain != "" && room > 24 {
		room -= ansi.StringWidth(domain) + 2
	} else {
		domain = ""
	}
	text := ui.Truncate(title, max(4, room))
	if selected {
		text = m.styles.Bold.Render(text)
	}
	if url, err := validateExternalURL(source.URL); err == nil {
		text = ansi.SetHyperlink(url) + text + ansi.ResetHyperlink()
	}
	row := marker + " " + text
	if domain != "" {
		row += "  " + m.styles.Muted.Render(domain)
	}
	return row
}

// commitInline writes everything that is final but not yet printed to the
// terminal's scrollback, above the live region. It does nothing in full
// screen, where Bubble Tea drops printed lines; switching back catches up.
func (m *model) commitInline() tea.Cmd {
	if m.fullscreen || m.width <= 0 {
		return nil
	}
	out := m.collectInline(false)
	if out == "" {
		return nil
	}
	return tea.Println(out)
}

// pendingInlineOutput returns what is left to print when the program exits,
// including a partial answer.
func (m *model) pendingInlineOutput() string {
	if m.width <= 0 {
		m.width = 80
	}
	return m.collectInline(true)
}

func (m *model) collectInline(flushAll bool) string {
	width := m.inlineWidth()
	var chunks []string
	for idx := range m.turns {
		turn, state := m.turns[idx], &m.printed[idx]
		if !state.header {
			chunks = append(chunks, strings.Join(m.questionLines(turn, width), "\n"))
			state.header = true
		}
		blocks, sealed := m.answerBlocks(idx)
		if flushAll {
			sealed = len(blocks)
		}
		if sealed > state.blocks {
			chunks = append(chunks, m.inlineCache.renderBlocks(m.renderKey(width), blocks[state.blocks:sealed], m.renderBlockFunc(width)))
			state.blocks = sealed
		}
		final := idx != m.currentTurn() || !m.busy() || flushAll
		if final && !state.footer {
			if lines := m.errorLines(turn, width); len(lines) > 0 {
				chunks = append(chunks, strings.Join(lines, "\n"))
			} else {
				lines := m.sourceLines(turn, width)
				if line := m.recallLine(turn, width); line != "" {
					lines = append(lines, line)
				}
				if len(lines) > 0 {
					chunks = append(chunks, strings.Join(lines, "\n"))
				}
			}
			state.footer = true
		}
	}
	if len(chunks) == 0 {
		return ""
	}
	text := strings.Join(chunks, "\n\n")
	if m.printedAny {
		text = "\n" + text
	}
	m.printedAny = true
	return text
}

// liveLines is the unsealed tail of the streaming answer shown in the
// inline live region.
func (m *model) liveLines(width int) []string {
	idx := m.currentTurn()
	if idx < 0 || !m.busy() {
		return nil
	}
	blocks, sealed := m.answerBlocks(idx)
	if sealed >= len(blocks) {
		return nil
	}
	tail := m.inlineCache.renderBlocks(m.renderKey(width), blocks[max(sealed, m.printed[idx].blocks):], m.renderBlockFunc(width))
	if tail == "" {
		return nil
	}
	return strings.Split(tail, "\n")
}

// refreshReader rebuilds the full-screen reader's lines.
func (m *model) refreshReader(forceBottom bool) {
	m.renderDirty = false
	if !m.fullscreen || m.width <= 0 {
		return
	}
	width := m.readerWidth()
	var lines []string
	if m.overlay != "" {
		lines = strings.Split(m.readerCache.render(m.renderKey(width), prepareMarkdownForRender(m.overlay), m.renderBlockFunc(width)), "\n")
	} else {
		for idx, turn := range m.turns {
			if idx > 0 {
				lines = append(lines, "", m.styles.Rule(min(width, 24)), "")
			}
			m.lastTurnLine = len(lines)
			lines = append(lines, m.questionLines(turn, width)...)
			blocks, _ := m.answerBlocks(idx)
			if rendered := m.readerCache.renderBlocks(m.renderKey(width), blocks, m.renderBlockFunc(width)); rendered != "" {
				lines = append(lines, "")
				lines = append(lines, strings.Split(rendered, "\n")...)
			}
			if idx == m.currentTurn() && m.phase == phaseWriting {
				lines[len(lines)-1] += m.styles.Accent.Render(" ▍")
			}
			if line := m.recallLine(turn, width); line != "" && (idx != m.currentTurn() || !m.busy()) {
				lines = append(lines, "", line)
			}
			if errs := m.errorLines(turn, width); len(errs) > 0 {
				lines = append(lines, "")
				lines = append(lines, errs...)
			}
		}
	}
	for i := range lines {
		lines[i] = " " + lines[i]
	}
	m.reader.SetLines(lines)
	m.recomputeFindMatches()
	switch {
	case forceBottom || (m.autoScroll && m.busy()):
		m.reader.Bottom()
		m.newContent = false
	case m.busy() && !m.autoScroll:
		m.newContent = true
	}
}

// composeTranscript is the chat as markdown, for /copy and print on exit.
func (m *model) composeTranscript() string {
	var b strings.Builder
	for idx, turn := range m.turns {
		if idx > 0 {
			b.WriteString("\n\n---\n\n")
		}
		fmt.Fprintf(&b, "**%s**\n\n", escapeInlineMarkdown(sanitizeInlineText(turn.Query)))
		switch {
		case strings.TrimSpace(turn.Response) != "":
			b.WriteString(strings.TrimSpace(sanitizeAssistantResponse(turn.Response)))
		case strings.TrimSpace(turn.Error) != "":
			fmt.Fprintf(&b, "> Error: %s", turn.Error)
		}
	}
	return b.String()
}

// currentAnswer is the last turn's answer as markdown.
func (m *model) currentAnswer() string {
	idx := m.currentTurn()
	if idx < 0 {
		return ""
	}
	return strings.TrimSpace(sanitizeAssistantResponse(m.turns[idx].Response))
}

func (m *model) recomputeFindMatches() {
	m.findMatches = nil
	query := strings.ToLower(strings.TrimSpace(m.findQuery))
	if query == "" {
		m.findIndex = 0
		return
	}
	for i, line := range m.reader.lines {
		if strings.Contains(strings.ToLower(ansi.Strip(line)), query) {
			m.findMatches = append(m.findMatches, i)
		}
	}
	if m.findIndex >= len(m.findMatches) {
		m.findIndex = 0
	}
}

func escapeInlineMarkdown(value string) string {
	return strings.NewReplacer("\\", "\\\\", "`", "\\`", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]").Replace(value)
}

func firstPipedInputSummary(input PipedInput) string {
	for _, text := range []string{input.ErrorContext, input.FullOutput} {
		for _, line := range splitOutputLines(text) {
			if line = sanitizeInlineText(line); line != "" {
				return line
			}
		}
	}
	return ""
}

func prepareMarkdownForRender(markdown string) string {
	markdown = strings.ReplaceAll(markdown, "\r\n", "\n")
	return strings.ReplaceAll(markdown, "\t", "    ")
}

func stripANSI(text string) string { return ansi.Strip(text) }

// sanitizeAssistantResponse drops a trailing "Sources" section the model
// added on its own; seek lists sources separately.
func sanitizeAssistantResponse(response string) string {
	response = strings.TrimSpace(strings.ReplaceAll(response, "\r\n", "\n"))
	if response == "" {
		return response
	}
	match := sourceTailRE.FindStringIndex(response)
	if match == nil {
		return response
	}
	if !looksLikeSourceTail(strings.TrimSpace(response[match[0]:])) {
		return response
	}
	return strings.TrimSpace(response[:match[0]])
}

func looksLikeSourceTail(tail string) bool {
	lines := strings.Split(strings.TrimSpace(tail), "\n")
	if len(lines) < 2 {
		return false
	}
	sourceLike, meaningful := 0, 0
	for idx, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		meaningful++
		if (idx == 0 && isSourceHeading(line)) || isSourceListLine(line) {
			sourceLike++
		}
	}
	return meaningful >= 2 && sourceLike == meaningful
}

func isSourceHeading(line string) bool {
	line = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line), ":"))
	line = strings.TrimSpace(strings.Trim(line, "*_"))
	line = strings.TrimSpace(strings.TrimSuffix(strings.TrimLeft(line, "#"), ":"))
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "source", "sources", "reference", "references", "citation", "citations", "further reading":
		return true
	}
	return false
}

func isSourceListLine(line string) bool {
	lower := strings.ToLower(strings.TrimLeft(strings.TrimSpace(line), "-*0123456789.[]() "))
	if strings.Contains(lower, "://") || (strings.HasPrefix(lower, "[") && strings.Contains(lower, "]")) {
		return true
	}
	for _, tld := range []string{".com", ".org", ".dev", ".io", ".net", ".edu", ".gov"} {
		if strings.Contains(lower, tld) {
			return true
		}
	}
	return false
}

func extractCodeBlocks(markdown string) []CodeBlock {
	var blocks []CodeBlock
	for _, block := range ui.ExtractCodeBlocks(markdown) {
		blocks = append(blocks, CodeBlock{Language: block.Language, Content: block.Content})
	}
	return blocks
}

func lineCount(text string) int {
	if text == "" {
		return 0
	}
	return strings.Count(text, "\n") + 1
}

func effectiveSearchQuery(rawQuery, preparedQuery string, attachedFiles []AttachedFile) string {
	if query := strings.TrimSpace(preparedQuery); query != "" {
		return query
	}
	paths := make([]string, 0, len(attachedFiles))
	for _, file := range attachedFiles {
		if path := strings.TrimSpace(file.DisplayPath); path != "" {
			paths = append(paths, path)
		}
	}
	if len(paths) == 0 {
		return strings.TrimSpace(rawQuery)
	}
	return "explain " + strings.Join(paths, " ")
}
