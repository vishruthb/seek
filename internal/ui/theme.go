package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Palette is "hanga", taken from Hiroshige's woodblock prints: sumi ink,
// washi paper, shu vermilion, ai (Prussian) blue, kihada ochre, seiji
// celadon and beni red. The colors are foregrounds only; seek never paints
// the background, so it sits on whatever terminal theme you use. The
// website uses the same values.
type Palette struct {
	Text      string
	Muted     string
	Faint     string
	Accent    string // shu vermilion: brand, prompt, selection
	Accent2   string // ai blue: headings, links
	Code      string // kihada ochre: inline and block code
	Success   string // seiji celadon: subheadings, success
	Warning   string
	Error     string // beni
	Highlight string // background behind find matches
	Ink       string // text drawn on a colored background
}

var palettes = map[string]Palette{
	"dark": {
		Text:      "#ece3cf",
		Muted:     "#8f877a",
		Faint:     "#4a443b",
		Accent:    "#e66a4a",
		Accent2:   "#86a9d8",
		Code:      "#dcae62",
		Success:   "#93c0a4",
		Warning:   "#e8c46a",
		Error:     "#ef7f8f",
		Highlight: "#3a3228",
		Ink:       "#1c1a17",
	},
	"light": {
		Text:      "#2a251f",
		Muted:     "#6f675b",
		Faint:     "#d6ccb8",
		Accent:    "#b8452a",
		Accent2:   "#2c5a8f",
		Code:      "#8f6420",
		Success:   "#3f7a5e",
		Warning:   "#876812",
		Error:     "#b03a50",
		Highlight: "#efe5cf",
		Ink:       "#f3ecdd",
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
		Current: lipgloss.NewStyle().Background(lipgloss.Color(p.Code)).Foreground(lipgloss.Color(p.Ink)),
		Markdown: &MarkdownTheme{
			Heading:    fg(p.Accent2),
			Subheading: fg(p.Success),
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
