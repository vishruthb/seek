package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Palette is a soft pastel set used as foreground colors only. Seek never
// paints the background, so it sits on whatever terminal theme you use.
type Palette struct {
	Text      string
	Muted     string
	Faint     string
	Accent    string
	Accent2   string
	Code      string
	Success   string
	Warning   string
	Error     string
	Highlight string
}

var palettes = map[string]Palette{
	"dark": {
		Text:      "#e8e4f0",
		Muted:     "#9a95a8",
		Faint:     "#4a4656",
		Accent:    "#c8b6ff",
		Accent2:   "#a6d0e4",
		Code:      "#f2c6a0",
		Success:   "#b5dcc0",
		Warning:   "#f3dfa2",
		Error:     "#f4a9b8",
		Highlight: "#3a3450",
	},
	"light": {
		Text:      "#2a2633",
		Muted:     "#6f6a7d",
		Faint:     "#d6d2de",
		Accent:    "#6a55c8",
		Accent2:   "#2f6f8f",
		Code:      "#a0522d",
		Success:   "#3d7a52",
		Warning:   "#8a6a12",
		Error:     "#b03a55",
		Highlight: "#e9e4f7",
	},
}

// Styles are the few styles the interface uses.
type Styles struct {
	Name     string
	Palette  Palette
	Text     lipgloss.Style
	Bold     lipgloss.Style
	Muted    lipgloss.Style
	Faint    lipgloss.Style
	Accent   lipgloss.Style
	Accent2  lipgloss.Style
	Success  lipgloss.Style
	Warning  lipgloss.Style
	Error    lipgloss.Style
	Match    lipgloss.Style
	Current  lipgloss.Style
	Markdown *MarkdownTheme
}

// LoadTheme returns styles for "light" or "dark"; any other name is dark.
func LoadTheme(name string) Styles {
	name = strings.ToLower(strings.TrimSpace(name))
	if name != "light" {
		name = "dark"
	}
	p := palettes[name]
	fg := func(color string) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(color)) }
	return Styles{
		Name:    name,
		Palette: p,
		Text:    fg(p.Text),
		Bold:    lipgloss.NewStyle().Bold(true),
		Muted:   fg(p.Muted),
		Faint:   fg(p.Faint),
		Accent:  fg(p.Accent),
		Accent2: fg(p.Accent2),
		Success: fg(p.Success),
		Warning: fg(p.Warning),
		Error:   fg(p.Error),
		Match:   lipgloss.NewStyle().Background(lipgloss.Color(p.Highlight)),
		Current: lipgloss.NewStyle().Background(lipgloss.Color(p.Accent)).Foreground(lipgloss.Color(palettes["light"].Text)),
		Markdown: &MarkdownTheme{
			Heading:    fg(p.Accent),
			Subheading: fg(p.Accent2),
			Code:       fg(p.Code),
			CodeLabel:  fg(p.Muted),
			Link:       fg(p.Accent2).Underline(true),
			Citation:   fg(p.Muted),
			Muted:      fg(p.Muted),
			Rule:       fg(p.Faint),
		},
	}
}

// Truncate cuts s to at most width cells, ending in an ellipsis when cut.
func Truncate(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= width {
		return s
	}
	return ansi.Truncate(s, width-1, "") + "…"
}

func truncateWidth(s string, width int) string { return Truncate(s, width) }

// PadRight pads s with spaces to width cells, truncating first if needed.
func PadRight(s string, width int) string {
	s = Truncate(s, width)
	return s + strings.Repeat(" ", max(0, width-ansi.StringWidth(s)))
}

// Rule is a hairline of width cells.
func (s Styles) Rule(width int) string {
	if width <= 0 {
		return ""
	}
	return s.Faint.Render(strings.Repeat("─", width))
}

const logo = "" +
	"███████╗███████╗███████╗██╗  ██╗\n" +
	"██╔════╝██╔════╝██╔════╝██║ ██╔╝\n" +
	"███████╗█████╗  █████╗  █████╔╝ \n" +
	"╚════██║██╔══╝  ██╔══╝  ██╔═██╗ \n" +
	"███████║███████╗███████╗██║  ██╗\n" +
	"╚══════╝╚══════╝╚══════╝╚═╝  ╚═╝"

// Logo returns the wordmark if it fits in width, else the plain name.
func Logo(width int) []string {
	lines := strings.Split(logo, "\n")
	if ansi.StringWidth(lines[0]) > width {
		return []string{"seek"}
	}
	return lines
}
