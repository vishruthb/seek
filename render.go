package main

import "strings"

// splitMarkdownBlocks splits markdown into top-level blocks. A block ends at
// a blank line, unless the blank line is inside a fenced code block or the
// next non-blank line is indented (a nested list item or code inside one).
//
// Rendering is defined as join(renderBlock(b) for b in blocks), so rendering a
// stream incrementally and rendering the finished text give the same output:
// a block's text never changes once a later block has started.
func splitMarkdownBlocks(md string) []string {
	var (
		blocks       []string
		current      []string
		fenceChar    byte
		fenceLen     int
		pendingBlank int
	)
	flush := func() {
		if len(current) > 0 {
			blocks = append(blocks, strings.Join(current, "\n"))
			current = nil
		}
	}
	for _, line := range strings.Split(md, "\n") {
		if fenceLen > 0 {
			current = append(current, line)
			if closesFence(line, fenceChar, fenceLen) {
				fenceLen = 0
			}
			continue
		}
		if strings.TrimSpace(line) == "" {
			if len(current) > 0 {
				pendingBlank++
			}
			continue
		}
		if pendingBlank > 0 {
			if line[0] == ' ' || line[0] == '\t' {
				for ; pendingBlank > 0; pendingBlank-- {
					current = append(current, "")
				}
			} else {
				flush()
			}
			pendingBlank = 0
		}
		current = append(current, line)
		if ch, n, ok := opensFence(line); ok {
			fenceChar, fenceLen = ch, n
		}
	}
	flush()
	return blocks
}

func opensFence(line string) (byte, int, bool) {
	trimmed := strings.TrimLeft(line, " \t")
	if len(trimmed) < 3 || (trimmed[0] != '`' && trimmed[0] != '~') {
		return 0, 0, false
	}
	ch := trimmed[0]
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 || (ch == '`' && strings.Contains(trimmed[n:], "`")) {
		return 0, 0, false
	}
	return ch, n, true
}

func closesFence(line string, ch byte, n int) bool {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) < n {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != ch {
			return false
		}
	}
	return true
}

// blockCache memoizes rendered blocks by their markdown text for one width
// and theme. Each render keeps only the blocks it used.
type blockCache struct {
	key    string
	blocks map[string]string
}

func (c *blockCache) render(key, md string, renderBlock func(string) string) string {
	return c.renderBlocks(key, splitMarkdownBlocks(md), renderBlock)
}

// renderBlocks renders each block, reusing cached output, and joins blocks
// with one blank line.
func (c *blockCache) renderBlocks(key string, blocks []string, renderBlock func(string) string) string {
	if c.key != key {
		c.key = key
		c.blocks = nil
	}
	next := make(map[string]string, len(blocks))
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		out, ok := c.blocks[block]
		if !ok {
			out = trimRenderedBlock(renderBlock(block))
		}
		next[block] = out
		parts = append(parts, out)
	}
	c.blocks = next
	return strings.Join(parts, "\n\n")
}

// trimRenderedBlock drops leading and trailing blank lines and trailing
// spaces, so the separator between blocks is fully controlled by the caller.
func trimRenderedBlock(rendered string) string {
	lines := strings.Split(rendered, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	start, end := 0, len(lines)
	for start < end && strings.TrimSpace(stripANSI(lines[start])) == "" {
		start++
	}
	for end > start && strings.TrimSpace(stripANSI(lines[end-1])) == "" {
		end--
	}
	return strings.Join(lines[start:end], "\n")
}
