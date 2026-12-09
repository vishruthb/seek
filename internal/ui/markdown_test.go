package ui

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

var markdownCorpus = []string{
	"## Heading\n\nPara one with **bold** and `code` [1].\n\n- a\n- b\n  - nested\n\n1. one\n2. two\n\n> quote line\n\n---\n\nEnd.",
	"Use `snake_case_names` and 2 * 3 * 4 here; also a_b_c and **bold `code` inside**.",
	"| Name | Value |\n| :--- | ---: |\n| alpha | 1 |\n| beta with a much longer cell that will need wrapping | 22 |\n| pipe \\| inside | 3 |",
	"```go\nfunc main() {\n\tfmt.Println(\"hello\")\n}\n```",
	"中文字符测试，这是一个很长的句子需要被正确地换行处理。日本語のテキストも同様です。😀 emoji 👩‍💻 zwj.",
	"A [link](https://example.com/path) and <https://auto.example.com> and ![alt text](https://img.example.com/a.png).",
	"Line one\nline two\nline three<br>after break",
	"supercalifragilisticexpialidocious-and-an-even-longer-hyphenated-word-that-cannot-fit",
	"- [ ] todo\n- [x] done\n\n~~struck~~ text",
	"1. first\n\n   continued para\n\n   ```sh\n   echo hi\n   ```\n\n2. second",
	"<div>raw html block</div>\n\nafter",
}

func testTheme() *MarkdownTheme {
	return LoadTheme("dark").Markdown
}

func TestRenderMarkdownLinesFitWidth(t *testing.T) {
	theme := testTheme()
	for _, src := range markdownCorpus {
		for width := 2; width <= 60; width++ {
			out := RenderMarkdown(theme, width, src)
			for _, line := range strings.Split(out, "\n") {
				if w := ansi.StringWidth(line); w > width {
					t.Fatalf("width %d: line is %d cells: %q\nsource: %q", width, w, ansi.Strip(line), src)
				}
				if plain := ansi.Strip(line); plain != strings.TrimRight(plain, " \t") {
					t.Fatalf("width %d: trailing whitespace in %q", width, plain)
				}
			}
		}
	}
}

func TestRenderMarkdownKeepsWordsInOrder(t *testing.T) {
	theme := testTheme()
	src := "Transformers use **self-attention** to weigh tokens [1]. Each `head` projects queries, keys and values [2]."
	words := strings.Fields(strings.NewReplacer("**", "", "`", "").Replace(src))
	for width := 14; width <= 80; width++ {
		plain := strings.Fields(ansi.Strip(RenderMarkdown(theme, width, src)))
		if strings.Join(plain, " ") != strings.Join(words, " ") {
			t.Fatalf("width %d: words changed:\n got %q\nwant %q", width, plain, words)
		}
	}
}

func TestRenderMarkdownStylesAndLinks(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	theme := LoadTheme("dark").Markdown
	out := RenderMarkdown(theme, 80, "See [docs](https://example.com) and `x` [3].")
	if !strings.Contains(out, ansi.SetHyperlink("https://example.com")) {
		t.Fatalf("expected OSC 8 hyperlink, got %q", out)
	}
	if got := ansi.Strip(out); got != "See docs and x [3]." {
		t.Fatalf("unexpected plain text %q", got)
	}
	unsafe := RenderMarkdown(theme, 80, "[x](javascript:alert(1))")
	if strings.Contains(unsafe, "\x1b]8;;javascript") {
		t.Fatalf("non-http link must not become a hyperlink: %q", unsafe)
	}
}

func TestRenderMarkdownRandomInputsFitWidth(t *testing.T) {
	theme := testTheme()
	alphabet := []string{"a", "b", " ", "\n", "\n\n", "*", "**", "`", "_", "#", "- ", "1. ", "> ", "|", "[", "]", "(", ")", "中", "😀", "\t", "---", "```"}
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 3000; i++ {
		var b strings.Builder
		for j := rng.Intn(40); j >= 0; j-- {
			b.WriteString(alphabet[rng.Intn(len(alphabet))])
		}
		src := b.String()
		width := 2 + rng.Intn(30)
		for _, line := range strings.Split(RenderMarkdown(theme, width, src), "\n") {
			if w := ansi.StringWidth(line); w > width {
				t.Fatalf("width %d: %d-cell line %q from %q", width, w, ansi.Strip(line), src)
			}
		}
	}
}

func TestExtractCodeBlocks(t *testing.T) {
	blocks := ExtractCodeBlocks("x\n\n```go\nfmt.Println(1)\n```\n\n~~~~sh\necho ```\n~~~~\n\n    indented()\n")
	if len(blocks) != 3 || blocks[0].Language != "go" || blocks[1].Content != "echo ```" || blocks[2].Content != "indented()" {
		t.Fatalf("unexpected blocks %#v", blocks)
	}
}

func TestSpinnerFramesKeepTheirWidth(t *testing.T) {
	if len(SpinnerFrames) < 8 {
		t.Fatalf("expected a smooth cycle, got %d frames", len(SpinnerFrames))
	}
	for i, frame := range SpinnerFrames {
		if n := len([]rune(frame)); n != 3 {
			t.Fatalf("frame %d is %q, %d cells wide", i, frame, n)
		}
		if i > 0 && frame == SpinnerFrames[i-1] {
			t.Fatalf("frame %d repeats the one before it", i)
		}
	}
}

func TestShimmerKeepsTheText(t *testing.T) {
	plain := lipgloss.NewStyle()
	for step := 0; step < 40; step++ {
		if got := ansi.Strip(Shimmer("Searching the web", step, plain, plain, plain)); got != "Searching the web" {
			t.Fatalf("step %d changed the text to %q", step, got)
		}
	}
	if got := Blend("#000000", "#ffffff", 0.5); got != "#808080" {
		t.Fatalf("expected the midpoint, got %s", got)
	}
}
