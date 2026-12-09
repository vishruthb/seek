package app

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

func (m *model) handleKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "ctrl+c":
		// Stop an answer, then clear the input, then quit.
		switch {
		case m.busy():
			m.stopActiveRequest()
			m.refreshReader(false)
			return m.commitInline()
		case m.focus == focusInput && m.input.Value() != "":
			m.setInput("")
			return nil
		}
		return m.quit()
	case "ctrl+y":
		return m.copyAnswer()
	case "ctrl+o":
		return m.toggleFullscreen()
	case "ctrl+l":
		return tea.ClearScreen
	case "ctrl+t":
		switch m.focus {
		case focusThreads:
			return m.closePicker()
		case focusInput, focusReader:
			return m.cmdThreads(nil)
		}
	case "ctrl+r":
		if idx := m.currentTurn(); idx >= 0 && !m.busy() && m.turns[idx].Error != "" {
			return m.retryLastTurn()
		}
	}
	switch m.focus {
	case focusInput:
		m.rewarm()
		return m.handleInputKey(msg)
	case focusFind:
		return m.handleFindKey(msg)
	case focusSources:
		return m.handleSourcesKey(msg)
	case focusCodes:
		return m.handleCodesKey(msg)
	case focusResume:
		return m.handleResumeKey(msg)
	case focusSettings:
		return m.handleSettingsKey(msg)
	case focusThreads:
		return m.handleThreadsKey(msg)
	default:
		return m.handleReaderKey(msg)
	}
}

func (m *model) quit() tea.Cmd {
	m.stopActiveRequest()
	m.quitting = true
	return tea.Quit
}

// leaveOrQuit backs out of the full-screen reader to the inline session it
// came from, or quits a session that started full screen.
func (m *model) leaveOrQuit() tea.Cmd {
	if m.fullscreen && m.startedInline {
		return m.toggleFullscreen()
	}
	return m.quit()
}

func (m *model) toggleFullscreen() tea.Cmd {
	m.fullscreen = !m.fullscreen
	m.overlay = ""
	if m.fullscreen {
		m.refreshReader(true)
		if !m.busy() {
			m.reader.offset = m.lastTurnLine
			m.reader.clamp()
			m.autoScroll = m.reader.AtBottom()
		}
		return tea.EnterAltScreen
	}
	m.focus = focusInput
	return tea.Sequence(tea.ExitAltScreen, m.input.Focus(), m.commitInline())
}

func (m *model) handleInputKey(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	if len(m.suggest.items) > 0 {
		switch key {
		case "down", "ctrl+n":
			m.moveSuggestion(1)
			return nil
		case "up", "ctrl+p":
			m.moveSuggestion(-1)
			return nil
		case "tab":
			m.acceptSuggestion()
			return m.modelsNeeded()
		case "enter":
			if m.shouldAcceptOnEnter() {
				m.acceptSuggestion()
				return m.modelsNeeded()
			}
		}
	}

	switch key {
	case "esc":
		switch {
		case m.busy():
			m.stopActiveRequest()
			m.refreshReader(false)
			return m.commitInline()
		case strings.TrimSpace(m.input.Value()) != "":
			m.setInput("")
		case m.overlay != "":
			m.overlay = ""
			m.refreshReader(false)
		case m.fullscreen && len(m.turns) > 0:
			m.focus = focusReader
			m.input.Blur()
		}
		return nil
	case "ctrl+p", "ctrl+n":
		step := map[string]int{"ctrl+p": -1, "ctrl+n": 1}[key]
		if !m.stepAsked(step) && step < 0 {
			return m.flash("No earlier questions", "warning")
		}
		return nil
	case "up", "down", "pgup", "pgdown":
		// Full screen: the arrows scroll the answer while the input keeps
		// focus. Terminals send the mouse wheel as arrows there too.
		if m.fullscreen {
			m.scrollReader(map[string]int{"up": -1, "down": 1, "pgup": -m.halfPage(), "pgdown": m.halfPage()}[key])
			return nil
		}
		// Inline: the arrows walk through earlier questions, like a shell.
		if key == "up" && (m.input.Value() == "" || m.browsingAsked()) {
			m.stepAsked(-1)
		} else if key == "down" && m.browsingAsked() {
			m.stepAsked(1)
		}
		return nil
	case "ctrl+d", "ctrl+u":
		if m.input.Value() == "" {
			if m.fullscreen {
				step := m.halfPage()
				if key == "ctrl+u" {
					step = -step
				}
				m.scrollReader(step)
				return nil
			}
			if key == "ctrl+d" {
				return m.quit()
			}
		}
	case "tab":
		if m.fullscreen && m.input.Value() == "" && m.overlay == "" {
			if idx := m.currentTurn(); idx >= 0 && len(m.turns[idx].Sources) > 0 {
				m.input.Blur()
				m.sourcesReturn, m.focus = focusInput, focusSources
			}
			return nil
		}
	case "enter":
		query := strings.TrimSpace(m.input.Value())
		switch {
		case query == "":
			return nil
		case strings.HasPrefix(query, "/"):
			if cmd, handled := m.completeBareCommand(query); handled {
				return cmd
			}
			m.setInput("")
			m.switchRefused = false
			cmd := m.runSlashCommand(query)
			if m.switchRefused {
				m.setInput(query)
				m.input.CursorEnd()
			}
			return cmd
		}
		if _, _, err := prepareAttachedFiles(query, m.workingDir); err != nil {
			return m.flash("Attachment failed: "+err.Error(), "error")
		}
		m.setInput("")
		m.rememberAsked(query)
		if m.busy() {
			// Asked while an answer streams: it goes next, shown as "next ›".
			m.queued = query
			return nil
		}
		return m.beginQuery(query)
	}

	var cmd tea.Cmd
	before := m.input.Value()
	m.input, cmd = m.input.Update(msg)
	if m.input.Value() != before {
		m.askedPos = -1
	}
	m.refreshSuggestions()
	return tea.Batch(cmd, m.modelsNeeded())
}

func (m *model) setInput(value string) {
	m.input.SetValue(value)
	m.refreshSuggestions()
}

func (m *model) focusInput() tea.Cmd {
	m.focus = focusInput
	m.overlay = ""
	m.refreshReader(false)
	return m.input.Focus()
}

// halfPage is how far page keys move the reader.
func (m *model) halfPage() int { return max(1, m.reader.height/2) }

// scrollReader moves the full-screen reader and follows new output again
// once it is back at the bottom.
func (m *model) scrollReader(n int) {
	m.reader.Scroll(n)
	m.autoScroll = m.reader.AtBottom()
	if m.autoScroll {
		m.newContent = false
	}
}

// handleReaderKey handles reader mode, which esc opens from the full-screen
// input: single-letter keys for scrolling, find and copying. Any other
// letter goes back to the input and is typed there.
func (m *model) handleReaderKey(msg tea.KeyMsg) tea.Cmd {
	page := m.halfPage()
	switch msg.String() {
	case "q", "esc":
		if m.overlay != "" {
			m.overlay = ""
			m.refreshReader(false)
			return nil
		}
		if m.busy() {
			m.stopActiveRequest()
			m.refreshReader(false)
			return nil
		}
		if msg.String() == "esc" {
			return m.focusInput()
		}
		return m.leaveOrQuit()
	case "j", "down":
		m.reader.Scroll(1)
	case "k", "up":
		m.reader.Scroll(-1)
	case "d", "ctrl+d", "pgdown", " ":
		m.reader.Scroll(page)
	case "u", "ctrl+u", "pgup":
		m.reader.Scroll(-page)
	case "g", "home":
		m.reader.Top()
	case "G", "end":
		m.reader.Bottom()
	case "tab":
		if idx := m.currentTurn(); idx >= 0 && len(m.turns[idx].Sources) > 0 {
			m.sourcesReturn, m.focus = focusReader, focusSources
		}
		return nil
	case "f", "i", "enter":
		return m.focusInput()
	case "/":
		m.focus = focusFind
		m.find.SetValue(m.findQuery)
		m.find.CursorEnd()
		return m.find.Focus()
	case "n", "N":
		if len(m.findMatches) > 0 {
			step := 1
			if msg.String() == "N" {
				step = len(m.findMatches) - 1
			}
			m.findIndex = (m.findIndex + step) % len(m.findMatches)
			m.jumpToFindMatch()
		}
		return nil
	case "y":
		return m.copyAnswer()
	case "Y":
		return m.openCodePicker()
	case "e":
		if m.hasPipedInput() {
			m.pipedExpanded = !m.pipedExpanded
			m.refreshReader(false)
		}
		return nil
	case "p":
		m.printOnExit = !m.printOnExit
		if m.printOnExit {
			return m.flash("The chat will print when you quit", "success")
		}
		return m.flash("The chat will not print when you quit", "warning")
	case "r":
		if idx := m.currentTurn(); idx >= 0 && !m.busy() && m.turns[idx].Error != "" {
			return m.retryLastTurn()
		}
		return nil
	default:
		if msg.Type == tea.KeyRunes && !msg.Alt {
			return tea.Batch(m.focusInput(), m.handleInputKey(msg))
		}
		return nil
	}
	m.autoScroll = m.reader.AtBottom()
	if m.autoScroll {
		m.newContent = false
	}
	return nil
}

func (m *model) handleFindKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.find.Blur()
		m.focus = focusReader
		return nil
	case "enter":
		m.find.Blur()
		m.focus = focusReader
		m.findQuery = strings.TrimSpace(m.find.Value())
		m.findIndex = 0
		m.recomputeFindMatches()
		if m.findQuery != "" && len(m.findMatches) == 0 {
			return m.flash("No matches", "warning")
		}
		m.jumpToFindMatch()
		return nil
	}
	var cmd tea.Cmd
	m.find, cmd = m.find.Update(msg)
	m.findQuery = strings.TrimSpace(m.find.Value())
	m.recomputeFindMatches()
	return cmd
}

func (m *model) jumpToFindMatch() {
	if len(m.findMatches) == 0 {
		return
	}
	m.reader.offset = m.findMatches[m.findIndex] - m.reader.height/2
	m.reader.clamp()
	m.autoScroll = m.reader.AtBottom()
}

// leaveSources returns to where the source list was opened from.
func (m *model) leaveSources() tea.Cmd {
	if m.sourcesReturn == focusInput {
		return m.focusInput()
	}
	m.focus = focusReader
	return nil
}

func (m *model) handleSourcesKey(msg tea.KeyMsg) tea.Cmd {
	idx := m.currentTurn()
	if idx < 0 || len(m.turns[idx].Sources) == 0 {
		return m.leaveSources()
	}
	sources := m.turns[idx].Sources
	switch msg.String() {
	case "tab", "esc", "q":
		return m.leaveSources()
	case "j", "down":
		m.sourceIndex = min(m.sourceIndex+1, len(sources)-1)
	case "k", "up":
		m.sourceIndex = max(m.sourceIndex-1, 0)
	case "o", "enter":
		return openSourceCmd(sources[m.sourceIndex].URL, m.config.Browser)
	case "y":
		return copyTextCmd(sources[m.sourceIndex].URL, "link", 0)
	}
	return nil
}

func (m *model) copyAnswer() tea.Cmd {
	answer := m.currentAnswer()
	if answer == "" {
		return m.flash("Nothing to copy yet", "warning")
	}
	return copyTextCmd(answer, "answer", lineCount(answer))
}

func (m *model) openCodePicker() tea.Cmd {
	blocks := extractCodeBlocks(m.currentAnswer())
	switch len(blocks) {
	case 0:
		return m.flash("No code blocks in this answer", "warning")
	case 1:
		return copyTextCmd(blocks[0].Content, "code block", lineCount(blocks[0].Content))
	}
	m.codeBlocks, m.codeIndex = blocks, 0
	m.input.Blur()
	m.focus = focusCodes
	return nil
}

func (m *model) closePicker() tea.Cmd {
	m.focus = focusInput
	return m.input.Focus()
}

func (m *model) handleCodesKey(msg tea.KeyMsg) tea.Cmd {
	switch key := msg.String(); key {
	case "esc", "q":
		return m.closePicker()
	case "j", "down":
		m.codeIndex = min(m.codeIndex+1, len(m.codeBlocks)-1)
	case "k", "up":
		m.codeIndex = max(m.codeIndex-1, 0)
	case "enter":
		block := m.codeBlocks[m.codeIndex]
		return tea.Batch(m.closePicker(), copyTextCmd(block.Content, "code block", lineCount(block.Content)))
	default:
		if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
			if i := int(key[0] - '1'); i < len(m.codeBlocks) {
				block := m.codeBlocks[i]
				return tea.Batch(m.closePicker(), copyTextCmd(block.Content, "code block", lineCount(block.Content)))
			}
		}
	}
	return nil
}

func (m *model) handleResumeKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "q":
		return m.closePicker()
	case "j", "down":
		m.resumeIndex = min(m.resumeIndex+1, max(0, len(m.resumeCandidates)-1))
	case "k", "up":
		m.resumeIndex = max(m.resumeIndex-1, 0)
	case "enter":
		if len(m.resumeCandidates) == 0 {
			return m.closePicker()
		}
		records, err := loadResumeRecords(m.historyStore, m.resumeCandidates[m.resumeIndex].ID)
		if err != nil {
			return m.flash(err.Error(), "error")
		}
		return m.resumeHistoryRecords(records)
	}
	return nil
}
