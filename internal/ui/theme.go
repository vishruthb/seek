package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Palette is "hanga", taken from Hiroshige's woodblock prints: sumi ink,
// washi paper, shu vermilion, ai (Prussian) blue, kihada ochre, seiji
// celadon and beni red. The colors are foregrounds only; seek never paints
// the background, so it sits on whatever terminal theme you use. The
// website uses the same values, the same square seal and the same rule:
// shu is for the seal, the prompt and the selection, nothing else.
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

// Seal is seek's mark: a square, drawn in shu like the seal on a woodblock
// print. The website's wordmark is the same square.
const Seal = "■"

// SpinnerFrames is the busy indicator: three bars that rise and fall in a
// wave that travels left to right, drawn with the eight block heights so
// each step is small. Fourteen frames make one cycle.
var SpinnerFrames = waveFrames(3, 14)

func waveFrames(bars, steps int) []string {
	levels := []rune("▁▂▃▄▅▆▇█")
	frames := make([]string, steps)
	for step := range frames {
		var b strings.Builder
		for bar := 0; bar < bars; bar++ {
			// Each bar trails the one before it by a sixth of a cycle.
			phase := 2*math.Pi*float64(step)/float64(steps) - float64(bar)*math.Pi/3
			height := (math.Sin(phase) + 1) / 2
			b.WriteRune(levels[int(math.Round(height*float64(len(levels)-1)))])
		}
		frames[step] = b.String()
	}
	return frames
}

// Shimmer renders text in base with a soft band of highlight that sweeps
// across it, one cell per step, and pauses off the right end before the
// next pass. It is for the label beside the busy indicator.
func Shimmer(text string, step int, base, highlight lipgloss.Style, mid lipgloss.Style) string {
	runes := []rune(text)
	if len(runes) == 0 {
		return ""
	}
	pos := step%(len(runes)+12) - 2
	var b strings.Builder
	for i, r := range runes {
		switch d := i - pos; {
		case d == 0:
			b.WriteString(highlight.Render(string(r)))
		case d == -1 || d == 1 || d == -2:
			b.WriteString(mid.Render(string(r)))
		default:
			b.WriteString(base.Render(string(r)))
		}
	}
	return b.String()
}

// Blend mixes two #rrggbb colors; t is the share of b, from 0 to 1.
func Blend(a, b string, t float64) string {
	parse := func(hex string) [3]float64 {
		var c [3]float64
		for i := range c {
			var v int
			fmt.Sscanf(hex[1+2*i:3+2*i], "%02x", &v)
			c[i] = float64(v)
		}
		return c
	}
	ca, cb := parse(a), parse(b)
	return fmt.Sprintf("#%02x%02x%02x",
		int(math.Round(ca[0]+(cb[0]-ca[0])*t)),
		int(math.Round(ca[1]+(cb[1]-ca[1])*t)),
		int(math.Round(ca[2]+(cb[2]-ca[2])*t)))
}

// markLetters are the name's letters, drawn on a grid four wide and six
// tall. Each grid row is half a terminal row, so a letter is three rows
// tall and its strokes are about as thick as they are wide. The top row is
// only used by the ascender of the k.
var markLetters = map[rune][6]string{
	's': {"....", ".###", "#...", ".##.", "...#", "###."},
	'e': {"....", ".##.", "#..#", "####", "#...", ".###"},
	'k': {"#...", "#..#", "#.#.", "##..", "#.#.", "#..#"},
}

// markName draws a word from markLetters as three rows of half blocks.
func markName(word string) [3]string {
	var rows [3]strings.Builder
	for i, letter := range word {
		grid := markLetters[letter]
		for row := range rows {
			if i > 0 {
				rows[row].WriteByte(' ')
			}
			top, bottom := grid[2*row], grid[2*row+1]
			for col := range top {
				switch {
				case top[col] == '#' && bottom[col] == '#':
					rows[row].WriteRune('█')
				case top[col] == '#':
					rows[row].WriteRune('▀')
				case bottom[col] == '#':
					rows[row].WriteRune('▄')
				default:
					rows[row].WriteByte(' ')
				}
			}
		}
	}
	return [3]string{rows[0].String(), rows[1].String(), rows[2].String()}
}

// markWidth is the width of the large mark: the seal, a gap and the name.
const markWidth = 6 + 2 + 4*4 + 3

// Mark returns the seal and the name for the empty full-screen view. With
// room, both are three rows tall: the seal is a shu square with a band in
// the light color across it, as on the website, and the name is drawn in
// block letters of the same height. The band is the one place seek paints
// a background, because one cell there holds two colors. A narrow terminal
// gets the one-line mark.
func (s Styles) Mark(width int) []string {
	if width < markWidth {
		return []string{s.Accent.Render(Seal) + " " + s.Bold.Render("seek")}
	}
	// The lighter of the two text colors, whichever theme is on.
	band := s.Palette.Text
	if s.Name == "light" {
		band = s.Palette.Ink
	}
	top := s.Accent.Background(lipgloss.Color(band)).Render(strings.Repeat("▀", 6))
	block := s.Accent.Render(strings.Repeat("█", 6))
	name := markName("seek")
	lines := make([]string, 3)
	for row, seal := range []string{top, block, block} {
		lines[row] = seal + "  " + s.Text.Render(name[row])
	}
	return lines
}
