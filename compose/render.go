package compose

import (
	"fmt"
	"strings"

	"seek/corpus"
)

// Markdown renders an answer for terminals and plain-text output. Excerpts
// are block quotes with their attribution; connections, the only generated
// text, are set in italics so the two can never be confused.
func Markdown(answer *Answer) string {
	var b strings.Builder
	if answer.Gist != "" {
		fmt.Fprintf(&b, "*%s*\n\n", escapeMarkdown(answer.Gist))
	}
	for _, block := range answer.Blocks {
		switch block.Type {
		case BlockQuote:
			writeQuote(&b, block, answer)
		case BlockConnection:
			fmt.Fprintf(&b, "*%s*\n\n", escapeMarkdown(block.Text))
		}
	}
	if answer.Gap != "" {
		fmt.Fprintf(&b, "**Not covered.** %s\n\n", escapeMarkdown(answer.Gap))
	}
	if !answer.Empty() {
		b.WriteString(checkLine(answer))
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

func writeQuote(b *strings.Builder, block Block, answer *Answer) {
	if block.Kind == corpus.KindCode {
		b.WriteString("```\n")
		for _, sentence := range block.Sentences {
			b.WriteString(sentence.Text)
			b.WriteString("\n")
		}
		b.WriteString("```\n")
	} else {
		var line strings.Builder
		for idx, sentence := range block.Sentences {
			if idx > 0 {
				line.WriteString(" ")
			}
			if sentence.GapBefore {
				line.WriteString("[…] ")
			}
			text := escapeMarkdown(strings.Join(strings.Fields(sentence.Text), " "))
			if sentence.Emphasis {
				text = "**" + text + "**"
			}
			line.WriteString(text)
		}
		fmt.Fprintf(b, "> %s\n", line.String())
	}
	fmt.Fprintf(b, ">\n> — %s\n\n", Attribution(block, answer))
}

// Attribution is the one-line credit under an excerpt.
func Attribution(block Block, answer *Answer) string {
	var src SourceRef
	if block.Source >= 1 && block.Source <= len(answer.Sources) {
		src = answer.Sources[block.Source-1]
	}
	parts := []string{}
	if block.Author != "" {
		parts = append(parts, escapeMarkdown(block.Author))
	}
	title := escapeMarkdown(src.Title)
	if src.Kind == corpus.DocThread {
		title = ThreadRole(block.Kind) + " “" + title + "”"
	}
	if title != "" {
		parts = append(parts, title)
	}
	if src.Domain != "" {
		parts = append(parts, src.Domain)
	}
	if len(src.Published) >= 4 {
		parts = append(parts, src.Published[:4])
	}
	return fmt.Sprintf("%s [%d]", strings.Join(parts, " · "), block.Source)
}

// ThreadRole names a quoted passage's place in a discussion.
func ThreadRole(passageKind string) string {
	switch passageKind {
	case corpus.KindAnswer:
		return "answer to"
	case corpus.KindQuestion:
		return "asking"
	}
	return "comment on"
}

func checkLine(answer *Answer) string {
	parts := []string{"Quoted text is verbatim. Italic lines are seek's own."}
	switch {
	case !answer.Check.Verified:
		parts = append(parts, "Not checked against the sources.")
	case answer.Check.Removed == 0 && answer.Check.Repaired == 0:
		parts = append(parts, "Checked against the sources, nothing changed.")
	default:
		detail := []string{}
		if answer.Check.Removed > 0 {
			detail = append(detail, fmt.Sprintf("%d removed", answer.Check.Removed))
		}
		if answer.Check.Repaired > 0 {
			detail = append(detail, fmt.Sprintf("%d extended", answer.Check.Repaired))
		}
		parts = append(parts, "Checked against the sources, "+strings.Join(detail, ", ")+".")
	}
	return "_" + strings.Join(parts, " ") + "_"
}

var markdownEscaper = strings.NewReplacer(
	`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "<", `\<`, ">", `\>`, "#", `\#`, "|", `\|`,
)

func escapeMarkdown(text string) string {
	return markdownEscaper.Replace(text)
}
