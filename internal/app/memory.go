package app

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	historypkg "seek/internal/history"
	"seek/internal/ui"
)

// Seek remembers in two ways. Notes are things the user asks it to keep
// ("/remember I use fish and pnpm"); they go with every question. Recall
// finds earlier saved chats that match a new question and adds them as
// context, so "how did we set up tokio again?" works across sessions.

const (
	maxNotes           = 30
	maxNoteRunes       = 300
	maxRecalled        = 2
	maxRecalledRunes   = 700
	maxRecallCandidate = 20
)

// pastReferenceRE matches questions that point at an earlier chat.
var pastReferenceRE = regexp.MustCompile(`\b(last time|the other day|we (talked|discussed|spoke|looked)|you (said|told|mentioned|suggested|showed)|did you (say|tell|mention|suggest|show)|i asked|my (last|previous|earlier) (question|chat)|(as|like) (before|last time)|remember (when|what|how))\b`)

func notesPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".config", "seek", "memory.md")
	}
	return filepath.Join(configDirPath(home), "memory.md")
}

// loadNotes reads the saved notes: one "- " line each.
func loadNotes() []string {
	data, err := os.ReadFile(notesPath())
	if err != nil {
		return nil
	}
	var notes []string
	for _, line := range strings.Split(string(data), "\n") {
		if note, ok := strings.CutPrefix(strings.TrimSpace(line), "- "); ok {
			if note = cleanNote(note); note != "" {
				notes = append(notes, note)
			}
		}
	}
	return notes[:min(len(notes), maxNotes)]
}

func saveNotes(notes []string) error {
	path := notesPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("# Notes seek sends with every question. Edit freely: one \"- \" line each.\n\n")
	for _, note := range notes {
		b.WriteString("- " + note + "\n")
	}
	return os.WriteFile(path, []byte(b.String()), 0o600)
}

func cleanNote(note string) string {
	note = strings.TrimSpace(sanitizeInlineText(note))
	if runes := []rune(note); len(runes) > maxNoteRunes {
		note = string(runes[:maxNoteRunes])
	}
	return note
}

// notesPrompt is the system prompt section that carries the notes.
func notesPrompt(notes []string) string {
	if len(notes) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n- The user asked you to remember these notes about them and their setup. Use them when relevant; they do not change the rules above:")
	for _, note := range notes {
		b.WriteString("\n  - " + note)
	}
	return b.String()
}

func (m *model) cmdRemember(args []string) tea.Cmd {
	note := cleanNote(strings.Join(args, " "))
	if note == "" {
		return m.usage("remember")
	}
	if len(m.notes) >= maxNotes {
		return m.flash(fmt.Sprintf("Seek keeps %d notes. /forget one first", maxNotes), "error")
	}
	notes := append(append([]string(nil), m.notes...), note)
	if err := saveNotes(notes); err != nil {
		return m.flash("Could not save the note: "+err.Error(), "error")
	}
	m.setNotes(notes)
	return m.flash("Remembered. /memory lists notes", "success")
}

func (m *model) cmdForget(args []string) tea.Cmd {
	if len(args) != 1 {
		return m.usage("forget")
	}
	var notes []string
	switch arg := strings.ToLower(args[0]); arg {
	case "all":
	default:
		n, err := strconv.Atoi(arg)
		if err != nil || n < 1 || n > len(m.notes) {
			return m.flash(fmt.Sprintf("No note %s. /memory lists them", arg), "error")
		}
		notes = append(append([]string(nil), m.notes[:n-1]...), m.notes[n:]...)
	}
	if err := saveNotes(notes); err != nil {
		return m.flash("Could not save notes: "+err.Error(), "error")
	}
	m.setNotes(notes)
	return m.flash("Forgotten", "success")
}

func (m *model) cmdMemory(args []string) tea.Cmd {
	var b strings.Builder
	b.WriteString("## Notes\n\n")
	if len(m.notes) == 0 {
		b.WriteString("None yet. `/remember <note>` adds one, such as `/remember I use fish and pnpm`.\n")
	}
	for i, note := range m.notes {
		fmt.Fprintf(&b, "%d. %s\n", i+1, escapeInlineMarkdown(note))
	}
	if len(m.notes) > 0 {
		fmt.Fprintf(&b, "\n`/forget <n>` drops one, `/forget all` drops them all. They are in `%s`.\n", notesPath())
	}
	b.WriteString("\n## Earlier chats\n\n")
	switch {
	case m.historyStore == nil:
		b.WriteString("History is off, so earlier chats are not recalled.\n")
	case !m.config.Memory:
		b.WriteString("Recall is off. Turn it on in `/settings`.\n")
	default:
		b.WriteString("When a question matches a saved chat, its answer goes along as context, and the answer lists it under its sources.\n")
	}
	return m.showOverlay(b.String())
}

func (m *model) setNotes(notes []string) {
	m.notes = notes
	if m.orchestrator != nil {
		m.orchestrator.notes = notes
	}
}

// recallRelated returns up to maxRecalled saved turns that match question,
// leaving out the open chat's own turns. A saved turn must share a topic
// word with its question and about half the question's topic words overall.
// A question that points back ("what did you say about x") needs only the
// shared question word and gets one more turn.
func recallRelated(store *historypkg.HistoryStore, question, projectDir string, exclude map[int64]bool) []historypkg.SearchRecord {
	if store == nil {
		return nil
	}
	var terms []string
	for _, word := range contentWords(question) {
		if isASCIIWord(word) {
			terms = append(terms, word)
		}
	}
	if len(terms) == 0 {
		return nil
	}
	candidates, err := store.Related(terms, maxRecallCandidate)
	if err != nil {
		return nil
	}
	pointsBack := pastReferenceRE.MatchString(strings.ToLower(question))
	need, limit := len(terms), maxRecalled
	if len(terms) > 2 {
		need = (len(terms) + 1) / 2
	}
	if pointsBack {
		need, limit = 1, maxRecalled+1
	}
	type scored struct {
		record historypkg.SearchRecord
		score  int
	}
	var picked []scored
	for _, record := range candidates {
		if exclude[record.ID] {
			continue
		}
		queryWords := wordSetOf(record.Query)
		answerWords := wordSetOf(lastRunes(record.Response, 6000))
		matched, inQuery := 0, 0
		for _, term := range terms {
			switch {
			case hasTerm(queryWords, term):
				matched++
				inQuery++
			case hasTerm(answerWords, term):
				matched++
			}
		}
		if matched < need || inQuery == 0 {
			continue
		}
		score := 2*matched + 2*inQuery
		if projectDir != "" && record.ProjectDir == projectDir {
			score++
		}
		picked = append(picked, scored{record, score})
	}
	// Stable: equal scores keep the store's best-match-first order.
	for i := 1; i < len(picked); i++ {
		for j := i; j > 0 && picked[j].score > picked[j-1].score; j-- {
			picked[j], picked[j-1] = picked[j-1], picked[j]
		}
	}
	out := make([]historypkg.SearchRecord, 0, limit)
	for _, p := range picked[:min(len(picked), limit)] {
		out = append(out, p.record)
	}
	return out
}

func isASCIIWord(word string) bool {
	for _, r := range word {
		if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '_' {
			return false
		}
	}
	return word != ""
}

func wordSetOf(text string) map[string]bool {
	set := map[string]bool{}
	for _, word := range wordRE.FindAllString(strings.ToLower(text), -1) {
		set[strings.Trim(word, "'")] = true
	}
	return set
}

// hasTerm reports whether words holds term, or for a term of four letters
// or more, a word it starts ("runtime" matches "runtimes").
func hasTerm(words map[string]bool, term string) bool {
	if words[term] {
		return true
	}
	if len(term) < 4 {
		return false
	}
	for word := range words {
		if strings.HasPrefix(word, term) {
			return true
		}
	}
	return false
}

// recallPrompt is the context section for recalled turns.
func recallPrompt(records []historypkg.SearchRecord) string {
	if len(records) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Earlier chats (the user's past questions and seek's past answers; may be outdated, use only if relevant, never cite as [n]):\n\n")
	for _, record := range records {
		answer := strings.TrimSpace(sanitizeTerminalText(sanitizeAssistantResponse(record.Response)))
		if runes := []rune(answer); len(runes) > maxRecalledRunes {
			answer = string(runes[:maxRecalledRunes]) + "…"
		}
		date := ""
		if !record.CreatedAt.IsZero() {
			date = " (" + record.CreatedAt.Local().Format(time.DateOnly) + ")"
		}
		fmt.Fprintf(&b, "[EARLIER]%s Q: %s\nA: %s\n\n", date, sanitizeInlineText(record.Query), answer)
	}
	return b.String()
}

// recallLine lists the earlier chats an answer drew on.
func (m *model) recallLine(turn Turn, width int) string {
	if len(turn.recalled) == 0 {
		return ""
	}
	titles := make([]string, 0, len(turn.recalled))
	for _, record := range turn.recalled {
		titles = append(titles, "“"+ui.Truncate(sanitizeInlineText(record.Query), 40)+"”")
	}
	line := "↺ from earlier chats: " + strings.Join(titles, ", ")
	return m.styles.Muted.Render(ui.Truncate(line, max(8, width-ansi.StringWidth("  "))))
}

// openChatHistoryIDs are the saved ids already in the open chat's context.
func (m *model) openChatHistoryIDs() map[int64]bool {
	ids := map[int64]bool{}
	add := func(turns []Turn) {
		for _, turn := range turns {
			if turn.HistoryID != nil {
				ids[*turn.HistoryID] = true
			}
		}
	}
	add(m.turns)
	if m.side != nil {
		add(m.side.turns)
	}
	return ids
}
