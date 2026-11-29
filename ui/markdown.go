package ui

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// The markdown renderer turns one markdown block into terminal lines. It
// parses with goldmark and writes ANSI itself: every line fits the width,
// nothing is padded, and links become OSC 8 hyperlinks.

var (
	markdownParser = goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser()
	citationRE     = regexp.MustCompile(`\[\d+(?:\s*[,;]\s*\d+)*\]`)
	htmlBreakRE    = regexp.MustCompile(`(?i)^<br\s*/?>$`)
)

// MarkdownTheme holds the styles the renderer applies. Body text keeps the
// terminal's own foreground color.
type MarkdownTheme struct {
	Heading    lipgloss.Style
	Subheading lipgloss.Style
	Code       lipgloss.Style
	CodeLabel  lipgloss.Style
	Link       lipgloss.Style
	Citation   lipgloss.Style
	Muted      lipgloss.Style
	Rule       lipgloss.Style

	sgr map[spanStyle][2]string
}

type spanStyle uint16

const (
	styleBold spanStyle = 1 << iota
	styleItalic
	styleCode
	styleLink
	styleStrike
	styleCite
	styleMuted
	styleHeading
	styleSubheading
)

type span struct {
	text  string
	style spanStyle
	link  string
}

// RenderMarkdown renders markdown to lines no wider than width.
func RenderMarkdown(theme *MarkdownTheme, width int, src string) string {
	width = max(1, width)
	source := []byte(src)
	doc := markdownParser.Parse(text.NewReader(source))
	r := &mdRenderer{theme: theme, src: source}
	return strings.Join(r.blocks(doc, width), "\n")
}

type mdRenderer struct {
	theme *MarkdownTheme
	src   []byte
	depth int
}

func (r *mdRenderer) blocks(parent ast.Node, width int) []string {
	var out []string
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		lines := r.block(child, width)
		if len(lines) == 0 {
			continue
		}
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, lines...)
	}
	return out
}

func (r *mdRenderer) block(n ast.Node, width int) []string {
	switch node := n.(type) {
	case *ast.Paragraph, *ast.TextBlock:
		return r.wrap(r.inline(node, 0, ""), width)
	case *ast.Heading:
		style := styleHeading | styleBold
		if node.Level > 2 {
			style = styleSubheading | styleBold
		}
		return r.wrap(r.inline(node, style, ""), width)
	case *ast.ThematicBreak:
		return []string{r.paint(strings.Repeat("─", width), styleMuted, "")}
	case *ast.FencedCodeBlock:
		return r.code(string(node.Language(r.src)), node.Lines(), width)
	case *ast.CodeBlock:
		return r.code("", node.Lines(), width)
	case *ast.Blockquote:
		if width < 4 {
			return r.blocks(node, width)
		}
		inner := r.blocks(node, width-2)
		bar := r.paint("│", styleMuted, "")
		for i, line := range inner {
			if line == "" {
				inner[i] = bar
			} else {
				inner[i] = bar + " " + line
			}
		}
		return inner
	case *ast.List:
		return r.list(node, width)
	case *ast.HTMLBlock:
		var lines []string
		segments := node.Lines()
		for i := 0; i < segments.Len(); i++ {
			seg := segments.At(i)
			value := strings.TrimRight(string(seg.Value(r.src)), "\n")
			lines = append(lines, r.wrap([]span{{text: value, style: styleMuted}}, width)...)
		}
		return lines
	case *east.Table:
		return r.table(node, width)
	default:
		if n.HasChildren() {
			return r.blocks(n, width)
		}
		return nil
	}
}

func (r *mdRenderer) code(language string, segments *text.Segments, width int) []string {
	var lines []string
	if fields := strings.Fields(language); len(fields) > 0 {
		lines = append(lines, r.paint(truncateWidth(fields[0], width), styleMuted, ""))
	}
	indent, inner := "  ", width-2
	if inner < 2 {
		indent, inner = "", width
	}
	for i := 0; i < segments.Len(); i++ {
		seg := segments.At(i)
		line := strings.TrimRight(string(seg.Value(r.src)), "\r\n")
		line = strings.TrimRight(strings.ReplaceAll(line, "\t", "    "), " ")
		if line == "" {
			lines = append(lines, "")
			continue
		}
		for _, chunk := range breakByWidth(line, inner) {
			if chunk = strings.TrimRight(chunk, " "); chunk != "" {
				lines = append(lines, indent+r.paint(chunk, styleCode, ""))
			}
		}
	}
	// Drop trailing blank code lines.
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func (r *mdRenderer) list(list *ast.List, width int) []string {
	r.depth++
	defer func() { r.depth-- }()

	var out []string
	index := list.Start
	if index == 0 {
		index = 1
	}
	for item := list.FirstChild(); item != nil; item = item.NextSibling() {
		marker := "•"
		if r.depth > 1 {
			marker = "◦"
		}
		if list.IsOrdered() {
			marker = fmt.Sprintf("%d.", index)
			index++
		}
		// Prefixes only apply while at least two cells remain, so a wide
		// grapheme always fits.
		markerWidth := ansi.StringWidth(marker) + 1
		if width-markerWidth < 2 {
			markerWidth = 0
		}
		content := r.listItem(item, max(1, width-markerWidth), list.IsTight)
		if len(content) == 0 {
			content = []string{""}
		}
		if len(out) > 0 && !list.IsTight {
			out = append(out, "")
		}
		indent := strings.Repeat(" ", markerWidth)
		for i, line := range content {
			switch {
			case i == 0 && markerWidth > 0:
				out = append(out, strings.TrimRight(r.paint(marker, styleMuted, "")+" "+line, " "))
			case line == "":
				out = append(out, "")
			default:
				out = append(out, indent+line)
			}
		}
	}
	return out
}

func (r *mdRenderer) listItem(item ast.Node, width int, tight bool) []string {
	var out []string
	var prev ast.Node
	for child := item.FirstChild(); child != nil; child = child.NextSibling() {
		lines := r.block(child, width)
		if len(lines) == 0 {
			continue
		}
		_, nested := child.(*ast.List)
		if prev != nil && !(tight || nested) {
			out = append(out, "")
		}
		out = append(out, lines...)
		prev = child
	}
	return out
}

func (r *mdRenderer) table(table *east.Table, width int) []string {
	var rows [][][]span
	for row := table.FirstChild(); row != nil; row = row.NextSibling() {
		var cells [][]span
		for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
			style := spanStyle(0)
			if _, header := row.(*east.TableHeader); header {
				style = styleBold
			}
			spans := r.inline(cell, style, "")
			for i := range spans {
				spans[i].text = strings.ReplaceAll(spans[i].text, "\n", " ")
			}
			cells = append(cells, spans)
		}
		rows = append(rows, cells)
	}
	if len(rows) == 0 {
		return nil
	}
	columns := len(table.Alignments)
	for _, row := range rows {
		columns = max(columns, len(row))
	}
	widths := make([]int, columns)
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], spansWidth(cell))
		}
	}
	const gap = 2
	total := gap * (columns - 1)
	for _, w := range widths {
		total += w
	}
	for total > width {
		widest := 0
		for i, w := range widths {
			if w > widths[widest] {
				widest = i
			}
		}
		if widths[widest] <= 4 {
			return r.stackedTable(rows, width)
		}
		widths[widest]--
		total--
	}

	var out []string
	for rowIndex, row := range rows {
		cellLines := make([][]string, columns)
		height := 1
		for i := 0; i < columns; i++ {
			var spans []span
			if i < len(row) {
				spans = row[i]
			}
			cellLines[i] = r.wrap(spans, max(1, widths[i]))
			height = max(height, len(cellLines[i]))
		}
		for line := 0; line < height; line++ {
			var b strings.Builder
			for i := 0; i < columns; i++ {
				if i > 0 {
					b.WriteString(strings.Repeat(" ", gap))
				}
				cell := ""
				if line < len(cellLines[i]) {
					cell = cellLines[i][line]
				}
				align := east.AlignNone
				if i < len(table.Alignments) {
					align = table.Alignments[i]
				}
				b.WriteString(alignCell(cell, widths[i], align))
			}
			out = append(out, strings.TrimRight(b.String(), " "))
		}
		if rowIndex == 0 {
			parts := make([]string, columns)
			for i, w := range widths {
				parts[i] = strings.Repeat("─", w)
			}
			out = append(out, r.paint(strings.Join(parts, strings.Repeat(" ", gap)), styleMuted, ""))
		}
	}
	return out
}

// stackedTable renders rows as "header: value" lines when columns can't fit.
func (r *mdRenderer) stackedTable(rows [][][]span, width int) []string {
	var out []string
	header := rows[0]
	for _, row := range rows[1:] {
		if len(out) > 0 {
			out = append(out, "")
		}
		for i, cell := range row {
			line := []span{}
			if i < len(header) {
				for _, s := range header[i] {
					s.style |= styleMuted
					line = append(line, s)
				}
				line = append(line, span{text: ": "})
			}
			line = append(line, cell...)
			out = append(out, r.wrap(line, width)...)
		}
	}
	return out
}

func alignCell(cell string, width int, align east.Alignment) string {
	pad := max(0, width-ansi.StringWidth(cell))
	switch align {
	case east.AlignRight:
		return strings.Repeat(" ", pad) + cell
	case east.AlignCenter:
		left := pad / 2
		return strings.Repeat(" ", left) + cell + strings.Repeat(" ", pad-left)
	default:
		return cell + strings.Repeat(" ", pad)
	}
}

// inline flattens the inline children of n into styled spans.
func (r *mdRenderer) inline(n ast.Node, style spanStyle, link string) []span {
	var spans []span
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		switch node := child.(type) {
		case *ast.Text:
			spans = append(spans, span{text: string(node.Value(r.src)), style: style, link: link})
			if node.SoftLineBreak() || node.HardLineBreak() {
				spans = append(spans, span{text: "\n", style: style})
			}
		case *ast.String:
			spans = append(spans, span{text: string(node.Value), style: style, link: link})
		case *ast.CodeSpan:
			var b strings.Builder
			for c := node.FirstChild(); c != nil; c = c.NextSibling() {
				if t, ok := c.(*ast.Text); ok {
					b.Write(t.Value(r.src))
				} else if s, ok := c.(*ast.String); ok {
					b.Write(s.Value)
				}
			}
			spans = append(spans, span{text: strings.ReplaceAll(b.String(), "\n", " "), style: style | styleCode, link: link})
		case *ast.Emphasis:
			next := style | styleItalic
			if node.Level >= 2 {
				next = style | styleBold
			}
			spans = append(spans, r.inline(node, next, link)...)
		case *ast.Link:
			spans = append(spans, r.inline(node, style|styleLink, string(node.Destination))...)
		case *ast.AutoLink:
			url := string(node.URL(r.src))
			spans = append(spans, span{text: string(node.Label(r.src)), style: style | styleLink, link: url})
		case *ast.Image:
			alt := r.inline(node, style|styleMuted|styleItalic, "")
			if len(alt) == 0 {
				alt = []span{{text: "image", style: style | styleMuted | styleItalic}}
			}
			spans = append(spans, alt...)
		case *ast.RawHTML:
			var b strings.Builder
			for i := 0; i < node.Segments.Len(); i++ {
				seg := node.Segments.At(i)
				b.Write(seg.Value(r.src))
			}
			if htmlBreakRE.MatchString(strings.TrimSpace(b.String())) {
				spans = append(spans, span{text: "\n", style: style})
			} else {
				spans = append(spans, span{text: b.String(), style: style | styleMuted, link: link})
			}
		case *east.Strikethrough:
			spans = append(spans, r.inline(node, style|styleStrike, link)...)
		case *east.TaskCheckBox:
			box := "[ ] "
			if node.IsChecked {
				box = "[x] "
			}
			spans = append(spans, span{text: box, style: style | styleMuted})
		default:
			spans = append(spans, r.inline(child, style, link)...)
		}
	}
	return markCitations(mergeSpans(spans))
}

func mergeSpans(spans []span) []span {
	out := spans[:0:0]
	for _, s := range spans {
		if s.text == "" {
			continue
		}
		if n := len(out); n > 0 && out[n-1].style == s.style && out[n-1].link == s.link && s.text != "\n" && out[n-1].text != "\n" {
			out[n-1].text += s.text
			continue
		}
		out = append(out, s)
	}
	return out
}

func markCitations(spans []span) []span {
	var out []span
	for _, s := range spans {
		if s.style&(styleCode|styleLink) != 0 {
			out = append(out, s)
			continue
		}
		matches := citationRE.FindAllStringIndex(s.text, -1)
		if matches == nil {
			out = append(out, s)
			continue
		}
		last := 0
		for _, m := range matches {
			if m[0] > last {
				out = append(out, span{text: s.text[last:m[0]], style: s.style})
			}
			out = append(out, span{text: s.text[m[0]:m[1]], style: s.style | styleCite})
			last = m[1]
		}
		if last < len(s.text) {
			out = append(out, span{text: s.text[last:], style: s.style})
		}
	}
	return out
}

func spansWidth(spans []span) int {
	w := 0
	for _, s := range spans {
		w += ansi.StringWidth(s.text)
	}
	return w
}

// word is a run of non-space text that may change style midway.
type word struct {
	parts []span
	width int
}

// wrap lays spans out greedily into lines of at most width cells. Runs of
// spaces collapse to one; newlines force a break.
func (r *mdRenderer) wrap(spans []span, width int) []string {
	var (
		lines        []string
		line         []span
		lineWidth    int
		pendingSpace *span
		current      word
	)
	emitLine := func() {
		lines = append(lines, r.paintSpans(line))
		line, lineWidth, pendingSpace = nil, 0, nil
	}
	place := func(w word) {
		if w.width == 0 {
			return
		}
		spaceWidth := 0
		if pendingSpace != nil && lineWidth > 0 {
			spaceWidth = 1
		}
		if lineWidth > 0 && lineWidth+spaceWidth+w.width > width {
			emitLine()
			spaceWidth = 0
		}
		if spaceWidth == 1 {
			line = append(line, *pendingSpace)
			lineWidth++
		}
		pendingSpace = nil
		if w.width <= width-lineWidth {
			line = append(line, w.parts...)
			lineWidth += w.width
			return
		}
		// A word longer than the line: break it by grapheme width.
		for _, part := range w.parts {
			rest := part.text
			for rest != "" {
				room := width - lineWidth
				if room <= 0 {
					emitLine()
					room = width
				}
				head, tail := splitByWidth(rest, room)
				if head == "" {
					if lineWidth > 0 {
						emitLine()
						continue
					}
					// Narrower than one grapheme: place it anyway.
					tail = tailAfterFirstCluster(rest)
					head = rest[:len(rest)-len(tail)]
				}
				line = append(line, span{text: head, style: part.style, link: part.link})
				lineWidth += ansi.StringWidth(head)
				rest = tail
			}
		}
	}
	flushWord := func() {
		place(current)
		current = word{}
	}

	for _, s := range spans {
		start := 0
		for i, ch := range s.text {
			if ch != ' ' && ch != '\n' && ch != '\t' {
				continue
			}
			if i > start {
				piece := s.text[start:i]
				current.parts = append(current.parts, span{text: piece, style: s.style, link: s.link})
				current.width += ansi.StringWidth(piece)
			}
			start = i + 1
			flushWord()
			if ch == '\n' {
				emitLine()
				continue
			}
			pendingSpace = &span{text: " ", style: s.style &^ (styleCite), link: s.link}
		}
		if start < len(s.text) {
			piece := s.text[start:]
			current.parts = append(current.parts, span{text: piece, style: s.style, link: s.link})
			current.width += ansi.StringWidth(piece)
		}
	}
	flushWord()
	if len(line) > 0 {
		emitLine()
	}
	// Trim blank lines a trailing newline leaves behind.
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// splitByWidth returns the longest prefix of s that fits in width cells.
func splitByWidth(s string, width int) (string, string) {
	used := 0
	state := -1
	rest := s
	for rest != "" {
		_, next, w, newState := uniseg.FirstGraphemeClusterInString(rest, state)
		if used+w > width {
			break
		}
		used += w
		rest = next
		state = newState
	}
	return s[:len(s)-len(rest)], rest
}

// breakByWidth splits s into chunks of at most width cells.
func breakByWidth(s string, width int) []string {
	var chunks []string
	for s != "" {
		head, tail := splitByWidth(s, width)
		if head == "" {
			tail = tailAfterFirstCluster(s)
			head = s[:len(s)-len(tail)]
		}
		chunks = append(chunks, head)
		s = tail
	}
	return chunks
}

func tailAfterFirstCluster(s string) string {
	_, rest, _, _ := uniseg.FirstGraphemeClusterInString(s, -1)
	return rest
}

func (r *mdRenderer) paintSpans(spans []span) string {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(r.paint(s.text, s.style, s.link))
	}
	return strings.TrimRight(b.String(), " ")
}

func (r *mdRenderer) paint(text string, style spanStyle, link string) string {
	if text == "" {
		return ""
	}
	sgr := r.theme.codes(style)
	out := sgr[0] + text + sgr[1]
	if link != "" && safeHyperlink(link) {
		out = ansi.SetHyperlink(link) + out + ansi.ResetHyperlink()
	}
	return out
}

func safeHyperlink(link string) bool {
	if !(strings.HasPrefix(link, "https://") || strings.HasPrefix(link, "http://")) {
		return false
	}
	for _, ch := range link {
		if ch < 0x20 || ch == 0x7f || (ch >= 0x80 && ch <= 0x9f) {
			return false
		}
	}
	return true
}

// codes returns the escape sequences that open and close a style, built
// once per style through lipgloss so the terminal's color profile applies.
func (t *MarkdownTheme) codes(style spanStyle) [2]string {
	if style == 0 {
		return [2]string{}
	}
	if codes, ok := t.sgr[style]; ok {
		return codes
	}
	s := lipgloss.NewStyle()
	switch {
	case style&styleCode != 0:
		s = s.Inherit(t.Code)
	case style&styleLink != 0:
		s = s.Inherit(t.Link)
	case style&styleCite != 0:
		s = s.Inherit(t.Citation)
	case style&styleHeading != 0:
		s = s.Inherit(t.Heading)
	case style&styleSubheading != 0:
		s = s.Inherit(t.Subheading)
	case style&styleMuted != 0:
		s = s.Inherit(t.Muted)
	}
	if style&styleBold != 0 {
		s = s.Bold(true)
	}
	if style&styleItalic != 0 {
		s = s.Italic(true)
	}
	if style&styleStrike != 0 {
		s = s.Strikethrough(true)
	}
	rendered := s.Render("X")
	idx := strings.Index(rendered, "X")
	codes := [2]string{}
	if idx >= 0 {
		codes = [2]string{rendered[:idx], rendered[idx+1:]}
	}
	if t.sgr == nil {
		t.sgr = map[spanStyle][2]string{}
	}
	t.sgr[style] = codes
	return codes
}

// CodeBlock is a fenced or indented code block found in markdown.
type CodeBlock struct {
	Language string
	Content  string
}

// ExtractCodeBlocks returns the code blocks in src in document order.
func ExtractCodeBlocks(src string) []CodeBlock {
	source := []byte(src)
	doc := markdownParser.Parse(text.NewReader(source))
	var blocks []CodeBlock
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		var language string
		switch node := n.(type) {
		case *ast.FencedCodeBlock:
			language = string(node.Language(source))
		case *ast.CodeBlock:
		default:
			return ast.WalkContinue, nil
		}
		var b strings.Builder
		lines := n.Lines()
		for i := 0; i < lines.Len(); i++ {
			seg := lines.At(i)
			b.Write(seg.Value(source))
		}
		if content := strings.TrimSpace(b.String()); content != "" {
			blocks = append(blocks, CodeBlock{Language: strings.TrimSpace(language), Content: strings.TrimRight(b.String(), "\n")})
		}
		return ast.WalkSkipChildren, nil
	})
	return blocks
}
