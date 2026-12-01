package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	llmpkg "seek/internal/llm"
	searchpkg "seek/internal/search"
	"seek/internal/ui"
)

type settingKind int

const (
	settingChoice settingKind = iota
	settingText
	settingSecret
)

// setting is one row of /settings. Value shows the current state; Set
// applies a new value to the session where it can and saves it.
type setting struct {
	Label   string
	Kind    settingKind
	Choices func(m *model) []string
	Value   func(m *model) string
	Hint    func(m *model) string
	Set     func(m *model, value string) tea.Cmd
}

func onOff(v bool) string {
	if v {
		return "on"
	}
	return "off"
}

func settingsList() []setting {
	return []setting{
		{
			Label:   "Start in",
			Kind:    settingChoice,
			Choices: func(*model) []string { return []string{"inline", "fullscreen"} },
			Value:   func(m *model) string { return m.config.Display },
			Hint:    func(*model) string { return "ctrl+o switches during a session" },
			Set: func(m *model, v string) tea.Cmd {
				m.config.Display = v
				return m.saveSetting(func(c *Config) { c.Display = v }, "Seek will start "+map[string]string{"inline": "inline", "fullscreen": "in full screen"}[v])
			},
		},
		{
			Label:   "Theme",
			Kind:    settingChoice,
			Choices: func(*model) []string { return []string{"auto", "dark", "light"} },
			Value:   func(m *model) string { return m.config.Theme },
			Hint:    func(m *model) string { return "auto follows your terminal, now " + resolveThemePreference("auto") },
			Set: func(m *model, v string) tea.Cmd {
				m.config.Theme = v
				m.applyThemeStyles()
				m.refreshReader(false)
				return m.saveSetting(func(c *Config) { c.Theme = v }, "Theme set to "+v)
			},
		},
		{
			Label:   "Answer style",
			Kind:    settingChoice,
			Choices: func(*model) []string { return outputFormats },
			Value:   func(m *model) string { return m.config.OutputFormat },
			Set: func(m *model, v string) tea.Cmd {
				cfg := m.config
				cfg.OutputFormat = v
				return m.applySessionConfig(cfg, "Answer style set to "+v, func(c *Config) { c.OutputFormat = v })
			},
		},
		{
			Label: "Provider",
			Kind:  settingChoice,
			Choices: func(m *model) []string {
				// custom needs a base_url from the config file
				if m.config.BaseURL == "" {
					return llmpkg.PresetNames()
				}
				return append(llmpkg.PresetNames(), llmpkg.CustomPreset)
			},
			Value: func(m *model) string { return m.config.resolveModel().Provider },
			Hint: func(m *model) string {
				if preset, ok := llmpkg.LookupPreset(m.config.resolveModel().Provider); ok && preset.Local {
					return "runs on your machine, no key needed"
				}
				return ""
			},
			Set: func(m *model, v string) tea.Cmd {
				cfg := m.config
				cfg.Provider, cfg.Model, cfg.BaseURL, cfg.LLMBackend = v, "", "", ""
				return m.applySessionConfig(cfg, "Provider set to "+v, func(c *Config) {
					c.Provider, c.Model, c.BaseURL, c.LLMBackend = v, "", "", ""
				})
			},
		},
		{
			Label: "Model",
			Kind:  settingText,
			Value: func(m *model) string { return fallbackString(activeModel(m.config), "none, pick one") },
			Hint:  func(*model) string { return "/models lists them with prices" },
			Set: func(m *model, v string) tea.Cmd {
				cfg := m.config
				cfg.Model = v
				return m.applySessionConfig(cfg, "Model set to "+v, func(c *Config) { c.Model = v })
			},
		},
		{
			Label: "Provider key",
			Kind:  settingSecret,
			Value: func(m *model) string { return keyState(m.config) },
			Hint: func(m *model) string {
				if preset, ok := llmpkg.LookupPreset(m.config.resolveModel().Provider); ok && len(preset.KeyEnv) > 0 && preset.KeyFromEnv() != "" {
					return preset.KeyEnv[0] + " is set and takes precedence"
				}
				return "saved in the config file, readable only by you"
			},
			Set: func(m *model, v string) tea.Cmd {
				provider := m.config.resolveModel().Provider
				cfg := m.config
				cfg.Keys = copyKeys(cfg.Keys)
				cfg.Keys[provider] = v
				return m.applySessionConfig(cfg, "Key saved for "+provider, func(c *Config) {
					c.Keys = copyKeys(c.Keys)
					c.Keys[provider] = v
				})
			},
		},
		{
			Label: "Tavily key",
			Kind:  settingSecret,
			Value: func(m *model) string {
				if strings.TrimSpace(m.config.TavilyAPIKey) == "" {
					return "not set, web search is off"
				}
				return "set"
			},
			Hint: func(*model) string { return "free key at tavily.com" },
			Set: func(m *model, v string) tea.Cmd {
				cfg := m.config
				cfg.TavilyAPIKey = v
				return m.applySessionConfig(cfg, "Tavily key saved, web search is on", func(c *Config) { c.TavilyAPIKey = v })
			},
		},
		{
			Label:   "Search depth",
			Kind:    settingChoice,
			Choices: func(*model) []string { return searchpkg.Depths },
			Value:   func(m *model) string { return m.config.SearchDepth },
			Hint:    func(*model) string { return "advanced is slowest and costs 2 Tavily credits" },
			Set: func(m *model, v string) tea.Cmd {
				cfg := m.config
				cfg.SearchDepth = v
				return m.applySessionConfig(cfg, "Search depth set to "+v, func(c *Config) { c.SearchDepth = v })
			},
		},
		{
			Label:   "Search results",
			Kind:    settingChoice,
			Choices: func(*model) []string { return []string{"3", "5", "8", "10", "15", "20"} },
			Value:   func(m *model) string { return strconv.Itoa(m.config.MaxResults) },
			Set: func(m *model, v string) tea.Cmd {
				n, _ := strconv.Atoi(v)
				cfg := m.config
				cfg.MaxResults = n
				return m.applySessionConfig(cfg, "Search results set to "+v, func(c *Config) { c.MaxResults = n })
			},
		},
		{
			Label:   "Follow-up memory",
			Kind:    settingChoice,
			Choices: func(*model) []string { return []string{"4", "10", "20"} },
			Value:   func(m *model) string { return strconv.Itoa(m.config.MaxTurns) },
			Hint:    func(*model) string { return "earlier turns sent with a follow-up" },
			Set: func(m *model, v string) tea.Cmd {
				n, _ := strconv.Atoi(v)
				m.config.MaxTurns = n
				return m.saveSetting(func(c *Config) { c.MaxTurns = n }, "Follow-ups now carry "+v+" turns")
			},
		},
		{
			Label:   "History",
			Kind:    settingChoice,
			Choices: func(*model) []string { return []string{"on", "off"} },
			Value:   func(m *model) string { return onOff(m.config.HistoryEnabled) },
			Hint:    func(*model) string { return "saves answers to ~/.config/seek/history.db" },
			Set: func(m *model, v string) tea.Cmd {
				on := v == "on"
				m.config.HistoryEnabled = on
				message := "History off; nothing more is saved"
				if on {
					message = "History on"
					if m.historyStore == nil {
						message = "History turns on next time seek starts"
					}
				} else {
					m.historyStore = nil
				}
				return m.saveSetting(func(c *Config) { c.HistoryEnabled = on }, message)
			},
		},
		{
			Label:   "Recall",
			Kind:    settingChoice,
			Choices: func(*model) []string { return []string{"on", "off"} },
			Value:   func(m *model) string { return onOff(m.config.Memory) },
			Hint:    func(*model) string { return "sends matching earlier chats as context; /remember keeps notes" },
			Set: func(m *model, v string) tea.Cmd {
				on := v == "on"
				m.config.Memory = on
				message := "Earlier chats are not recalled"
				if on {
					message = "Matching earlier chats are recalled"
				}
				return m.saveSetting(func(c *Config) { c.Memory = on }, message)
			},
		},
		{
			Label:   "Print on quit",
			Kind:    settingChoice,
			Choices: func(*model) []string { return []string{"off", "on"} },
			Value:   func(m *model) string { return onOff(m.config.PrintOnExit) },
			Hint:    func(*model) string { return "full screen only; inline answers are already in scrollback" },
			Set: func(m *model, v string) tea.Cmd {
				on := v == "on"
				m.config.PrintOnExit, m.printOnExit = on, on
				return m.saveSetting(func(c *Config) { c.PrintOnExit = on }, "Print on quit "+v)
			},
		},
		{
			Label: "Browser",
			Kind:  settingText,
			Value: func(m *model) string { return fallbackString(m.config.Browser, "system default") },
			Hint:  func(*model) string { return "command that opens sources; empty uses the system default" },
			Set: func(m *model, v string) tea.Cmd {
				m.config.Browser = v
				return m.saveSetting(func(c *Config) { c.Browser = v }, "Browser set to "+fallbackString(v, "system default"))
			},
		},
	}
}

func keyState(cfg Config) string {
	settings := cfg.resolveModel()
	switch {
	case settings.Local:
		return "not needed"
	case settings.APIKey == "":
		return "not set"
	default:
		return "set"
	}
}

func copyKeys(keys map[string]string) map[string]string {
	out := make(map[string]string, len(keys)+1)
	for name, key := range keys {
		out[name] = key
	}
	return out
}

// saveSetting writes one change to the config file and reports it.
func (m *model) saveSetting(change func(*Config), message string) tea.Cmd {
	if err := updateConfigFile(ConfigPath(), change); err != nil {
		return m.flash(message+". Not saved: "+err.Error(), "warning")
	}
	return m.flash(message+" and saved", "success")
}

func (m *model) cmdSettings(args []string) tea.Cmd {
	m.settingsIndex = 0
	m.settingsEditing = false
	m.input.Blur()
	m.focus = focusSettings
	return nil
}

func (m *model) handleSettingsKey(msg tea.KeyMsg) tea.Cmd {
	items := settingsList()
	item := items[m.settingsIndex]
	if m.settingsEditing {
		switch msg.String() {
		case "esc":
			m.settingsEditing = false
			m.edit.Blur()
			return nil
		case "enter":
			value := strings.TrimSpace(m.edit.Value())
			m.settingsEditing = false
			m.edit.Blur()
			m.edit.SetValue("")
			if value == "" && item.Kind == settingSecret {
				return m.flash("No key entered", "warning")
			}
			return item.Set(m, value)
		}
		var cmd tea.Cmd
		m.edit, cmd = m.edit.Update(msg)
		return cmd
	}

	switch msg.String() {
	case "esc", "q":
		return m.closePicker()
	case "j", "down":
		m.settingsIndex = (m.settingsIndex + 1) % len(items)
	case "k", "up":
		m.settingsIndex = (m.settingsIndex - 1 + len(items)) % len(items)
	case "enter", " ", "l", "right", "h", "left":
		if item.Kind != settingChoice {
			if key := msg.String(); key == "h" || key == "left" {
				return nil
			}
			if item.Label == "Provider key" && m.config.resolveModel().Local {
				return m.flash("Local models need no key", "warning")
			}
			m.settingsEditing = true
			m.edit.EchoMode = textinput.EchoNormal
			m.edit.SetValue("")
			if item.Kind == settingSecret {
				m.edit.EchoMode = textinput.EchoPassword
			} else if current := item.Value(m); current != "" && !strings.Contains(current, " ") {
				m.edit.SetValue(current)
				m.edit.CursorEnd()
			}
			return m.edit.Focus()
		}
		choices := item.Choices(m)
		step := 1
		if key := msg.String(); key == "h" || key == "left" {
			step = len(choices) - 1
		}
		current := 0
		for i, choice := range choices {
			if choice == item.Value(m) {
				current = i
			}
		}
		return item.Set(m, choices[(current+step)%len(choices)])
	}
	return nil
}

// settingsRows renders the panel: label, value, and the selected row's hint.
func (m *model) settingsRows(width, height int) []string {
	items := settingsList()
	labelWidth := 0
	for _, item := range items {
		labelWidth = max(labelWidth, ansi.StringWidth(item.Label))
	}
	rows := max(1, height-3)
	start := max(0, min(m.settingsIndex-rows+1, len(items)-rows))
	start = max(0, min(start, m.settingsIndex))
	lines := []string{m.styles.Muted.Render("Settings, saved to " + ConfigPath())}
	for i := start; i < len(items) && i < start+rows; i++ {
		item := items[i]
		value := item.Value(m)
		label := ui.PadRight(item.Label, labelWidth)
		if i != m.settingsIndex {
			lines = append(lines, "  "+label+"  "+m.styles.Muted.Render(ui.Truncate(value, max(4, width-labelWidth-4))))
			continue
		}
		shown := m.styles.Accent.Render(value)
		if m.settingsEditing {
			shown = m.edit.View()
		} else if item.Kind == settingChoice {
			shown = m.styles.Accent.Render("‹ " + value + " ›")
		}
		lines = append(lines, m.styles.Accent.Render("› ")+m.styles.Bold.Render(label)+"  "+shown)
	}
	item := items[m.settingsIndex]
	hint := ""
	if item.Hint != nil {
		hint = item.Hint(m)
	}
	lines = append(lines, m.styles.Muted.Render(ui.Truncate(hint, width)))
	return lines
}

func settingsHelpLine(m *model) string {
	if m.settingsEditing {
		return "enter save  esc cancel"
	}
	item := settingsList()[m.settingsIndex]
	if item.Kind == settingChoice {
		return "j/k move  ←/→ change  esc close"
	}
	return fmt.Sprintf("j/k move  enter %s  esc close", map[settingKind]string{settingText: "edit", settingSecret: "enter key"}[item.Kind])
}
