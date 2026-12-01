package app

import "strings"

// maxAsked caps the questions ↑ walks through.
const maxAsked = 200

// rememberAsked adds a question to the ↑ list, moving a repeat to the end.
func (m *model) rememberAsked(query string) {
	m.askedPos = -1
	query = strings.TrimSpace(query)
	if query == "" {
		return
	}
	m.asked = appendAsked(m.asked, query)
}

func appendAsked(list []string, query string) []string {
	for i, q := range list {
		if q == query {
			list = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	list = append(list, query)
	if len(list) > maxAsked {
		list = list[len(list)-maxAsked:]
	}
	return list
}

// loadAsked puts saved questions from earlier sessions before this
// session's, once.
func (m *model) loadAsked() {
	if m.askedLoaded {
		return
	}
	m.askedLoaded = true
	if m.historyStore == nil {
		return
	}
	records, err := m.historyStore.Recent(maxAsked, "")
	if err != nil {
		return
	}
	var list []string
	for i := len(records) - 1; i >= 0; i-- {
		if query := strings.TrimSpace(sanitizeInlineText(records[i].Query)); query != "" {
			list = appendAsked(list, query)
		}
	}
	for _, query := range m.asked {
		list = appendAsked(list, query)
	}
	m.asked = list
}

// browsingAsked reports whether the input still shows the question ↑ put
// there.
func (m *model) browsingAsked() bool {
	return m.askedPos >= 0 && m.askedPos < len(m.asked) && m.input.Value() == m.asked[m.askedPos]
}

// stepAsked moves through earlier questions: -1 is older, 1 is newer.
// Stepping past the newest restores what was typed. It reports whether the
// input changed.
func (m *model) stepAsked(step int) bool {
	if !m.browsingAsked() {
		if step > 0 {
			return false
		}
		m.loadAsked()
		m.askedDraft, m.askedPos = m.input.Value(), len(m.asked)
	}
	pos := m.askedPos + step
	switch {
	case pos < 0:
		return false
	case pos >= len(m.asked):
		m.askedPos = -1
		m.setInput(m.askedDraft)
	default:
		m.askedPos = pos
		m.setInput(m.asked[pos])
	}
	m.input.CursorEnd()
	return true
}
