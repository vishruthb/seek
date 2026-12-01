package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/BurntSushi/toml"

	"seek/internal/llm"
	"seek/internal/search"
)

const (
	defaultSearchDepth  = search.DefaultDepth
	defaultMaxResults   = 5
	defaultOllamaURL    = "http://localhost:11434"
	defaultOllamaModel  = "llama3.1:8b"
	defaultOpenAIURL    = "https://api.groq.com/openai"
	defaultOpenAIModel  = "llama-3.3-70b-versatile"
	defaultTheme        = "auto"
	defaultDisplay      = "inline"
	defaultOutputFormat = "concise"
	defaultMaxTurns     = 10
	defaultHistoryOn    = true
)

var outputFormats = []string{"concise", "learning", "explanatory", "oneliner"}

type Config struct {
	// Answer model. Provider names a preset (see llm.Presets) or "custom".
	Provider string            `toml:"provider"`
	Model    string            `toml:"model"`
	BaseURL  string            `toml:"base_url"`
	Keys     map[string]string `toml:"keys"`

	TavilyAPIKey string `toml:"tavily_api_key"`
	SearchDepth  string `toml:"search_depth"`
	MaxResults   int    `toml:"max_results"`

	// Legacy backend keys, still read so old configs keep working.
	LLMBackend    string `toml:"llm_backend"`
	OllamaURL     string `toml:"ollama_url"`
	OllamaModel   string `toml:"ollama_model"`
	OpenAIAPIKey  string `toml:"openai_api_key"`
	OpenAIBaseURL string `toml:"openai_base_url"`
	OpenAIModel   string `toml:"openai_model"`

	OutputFormat   string `toml:"output_format"`
	Theme          string `toml:"theme"`
	Display        string `toml:"display"`
	PrintOnExit    bool   `toml:"print_on_exit"`
	Browser        string `toml:"browser"`
	MaxTurns       int    `toml:"max_turns"`
	HistoryEnabled bool   `toml:"history_enabled"`
	// Memory recalls matching earlier chats as context.
	Memory        bool   `toml:"memory"`
	HistoryDBPath string `toml:"history_db_path"`
}

func DefaultConfig() Config {
	return Config{
		SearchDepth:    defaultSearchDepth,
		MaxResults:     defaultMaxResults,
		OllamaURL:      defaultOllamaURL,
		OllamaModel:    defaultOllamaModel,
		OpenAIBaseURL:  defaultOpenAIURL,
		OpenAIModel:    defaultOpenAIModel,
		OutputFormat:   defaultOutputFormat,
		Theme:          defaultTheme,
		Display:        defaultDisplay,
		MaxTurns:       defaultMaxTurns,
		HistoryEnabled: defaultHistoryOn,
		Memory:         true,
	}
}

func ConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ".config/seek/config.toml"
	}
	return filepath.Join(configDirPath(home), "config.toml")
}

func configDirPath(home string) string {
	return filepath.Join(home, ".config", "seek")
}

func DefaultHistoryDBPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".config", "seek", "history.db")
	}
	return filepath.Join(configDirPath(home), "history.db")
}

func LoadConfig() (Config, error) {
	cfg, err := loadConfigFile(ConfigPath())
	if err != nil {
		return cfg, err
	}
	applyEnvOverrides(&cfg)
	cfg.normalize()
	return cfg, nil
}

func loadConfigFile(path string) (Config, error) {
	cfg := DefaultConfig()
	if _, err := os.Stat(path); err == nil {
		if _, err := toml.DecodeFile(path, &cfg); err != nil {
			return cfg, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return cfg, err
	}
	cfg.normalize()
	return cfg, nil
}

func applyEnvOverrides(cfg *Config) {
	set := func(name string, target *string) {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			*target = value
		}
	}
	// A provider from the environment starts clean: a model or base_url
	// written for another provider must not carry over, or that provider's
	// key would go to the wrong host.
	if provider := strings.ToLower(strings.TrimSpace(os.Getenv("SEEK_PROVIDER"))); provider != "" && provider != strings.ToLower(strings.TrimSpace(cfg.Provider)) {
		cfg.Provider, cfg.Model, cfg.BaseURL = provider, "", ""
	}
	set("SEEK_MODEL", &cfg.Model)
	set("SEEK_BASE_URL", &cfg.BaseURL)
	set("TAVILY_API_KEY", &cfg.TavilyAPIKey)
	set("SEEK_OLLAMA_MODEL", &cfg.OllamaModel)
	set("OLLAMA_HOST", &cfg.OllamaURL)
	set("OPENAI_API_KEY", &cfg.OpenAIAPIKey)
	set("OPENAI_BASE_URL", &cfg.OpenAIBaseURL)
	set("SEEK_OPENAI_MODEL", &cfg.OpenAIModel)
	set("SEEK_FORMAT", &cfg.OutputFormat)
	set("SEEK_THEME", &cfg.Theme)
	set("SEEK_DISPLAY", &cfg.Display)
	set("SEEK_HISTORY_DB_PATH", &cfg.HistoryDBPath)
	if os.Getenv("OPENAI_BASE_URL") != "" && cfg.Provider == "" && cfg.LLMBackend == "" {
		cfg.LLMBackend = "openai"
	}
	if enabled := strings.TrimSpace(os.Getenv("SEEK_HISTORY_ENABLED")); enabled != "" {
		switch strings.ToLower(enabled) {
		case "1", "true", "yes", "on":
			cfg.HistoryEnabled = true
		case "0", "false", "no", "off":
			cfg.HistoryEnabled = false
		}
	}
}

// ApplyFlagOverrides applies command-line flags. --backend is the legacy
// switch; it clears --provider's effect so the old openai_* or ollama_*
// settings apply.
func (c *Config) ApplyFlagOverrides(provider, backend, model, depth, format string, results int) {
	if value := strings.ToLower(strings.TrimSpace(backend)); value != "" {
		c.LLMBackend = value
		c.Provider = ""
	}
	if value := strings.ToLower(strings.TrimSpace(provider)); value != "" {
		c.Provider = value
		c.Model = ""
		c.BaseURL = ""
	}
	if value := strings.TrimSpace(model); value != "" {
		c.Model = value
	}
	if value := strings.ToLower(strings.TrimSpace(depth)); value != "" {
		c.SearchDepth = value
	}
	if value := strings.ToLower(strings.TrimSpace(format)); value != "" {
		c.OutputFormat = value
	}
	if results > 0 {
		c.MaxResults = results
	}
	c.normalize()
}

func (c *Config) normalize() {
	c.Provider = strings.ToLower(strings.TrimSpace(c.Provider))
	c.Model = strings.TrimSpace(c.Model)
	c.BaseURL = strings.TrimSpace(c.BaseURL)
	if len(c.Keys) > 0 {
		keys := make(map[string]string, len(c.Keys))
		for name, key := range c.Keys {
			if name, key = strings.ToLower(strings.TrimSpace(name)), strings.TrimSpace(key); name != "" && key != "" {
				keys[name] = key
			}
		}
		c.Keys = keys
	}
	if len(c.Keys) == 0 {
		c.Keys = nil
	}

	if depth := search.NormalizeDepth(c.SearchDepth); depth != "" {
		c.SearchDepth = depth
	} else {
		c.SearchDepth = defaultSearchDepth
	}
	if c.MaxResults <= 0 {
		c.MaxResults = defaultMaxResults
	}

	switch backend := strings.ToLower(strings.TrimSpace(c.LLMBackend)); backend {
	case "ollama", "openai":
		c.LLMBackend = backend
	default:
		c.LLMBackend = ""
	}
	if strings.TrimSpace(c.OllamaURL) == "" {
		c.OllamaURL = defaultOllamaURL
	}
	if strings.TrimSpace(c.OllamaModel) == "" {
		c.OllamaModel = defaultOllamaModel
	}
	if strings.TrimSpace(c.OpenAIBaseURL) == "" {
		c.OpenAIBaseURL = defaultOpenAIURL
	}
	if strings.TrimSpace(c.OpenAIModel) == "" {
		c.OpenAIModel = defaultOpenAIModel
	}

	c.OutputFormat = strings.ToLower(strings.TrimSpace(c.OutputFormat))
	if !isValidOutputFormat(c.OutputFormat) {
		c.OutputFormat = defaultOutputFormat
	}

	switch theme := strings.ToLower(strings.TrimSpace(c.Theme)); theme {
	case "auto", "dark", "pastel", "light", "dracula", "tokyo-night":
		c.Theme = theme
	default:
		c.Theme = defaultTheme
	}
	switch display := strings.ToLower(strings.TrimSpace(c.Display)); display {
	case "inline", "fullscreen":
		c.Display = display
	default:
		c.Display = defaultDisplay
	}

	if c.MaxTurns <= 0 {
		c.MaxTurns = defaultMaxTurns
	}
	if strings.TrimSpace(c.HistoryDBPath) == "" {
		c.HistoryDBPath = DefaultHistoryDBPath()
	}
}

func isValidOutputFormat(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	for _, format := range outputFormats {
		if value == format {
			return true
		}
	}
	return false
}

// modelSettings is the resolved answer endpoint.
type modelSettings struct {
	Provider string
	Label    string
	BaseURL  string
	APIKey   string
	Model    string
	Local    bool
}

// resolveModel decides which endpoint, key and model answer the question.
// Order: provider (config, SEEK_PROVIDER or --provider), then the legacy
// llm_backend keys, then the first provider with a key in the environment,
// then a local Ollama. A key is only ever sent to the provider it belongs to.
func (c Config) resolveModel() modelSettings {
	switch {
	case c.Provider != "":
		return c.presetSettings(c.Provider)
	case c.LLMBackend == "openai":
		settings := modelSettings{Provider: "", BaseURL: c.OpenAIBaseURL, APIKey: c.OpenAIAPIKey, Model: c.OpenAIModel}
		if preset, ok := llm.PresetForBaseURL(c.OpenAIBaseURL); ok {
			settings.Provider, settings.Label = preset.Name, preset.Label
			if settings.APIKey == "" {
				settings.APIKey = preset.KeyFromEnv()
			}
			if settings.APIKey == "" {
				settings.APIKey = c.Keys[preset.Name]
			}
		}
		if c.Model != "" {
			settings.Model = c.Model
		}
		return settings
	case c.LLMBackend == "ollama":
		return c.presetSettings("ollama")
	}
	if preset, ok := llm.DetectPreset(); ok {
		return c.presetSettings(preset.Name)
	}
	return c.presetSettings("ollama")
}

func (c Config) presetSettings(name string) modelSettings {
	preset, ok := llm.LookupPreset(name)
	if !ok {
		// A custom endpoint can be any host, so it only gets SEEK_API_KEY or
		// its own [keys] entry, never another provider's key.
		preset = llm.Preset{Name: llm.CustomPreset, Label: "custom endpoint", KeyEnv: []string{"SEEK_API_KEY"}}
	}
	settings := modelSettings{
		Provider: preset.Name,
		Label:    preset.Label,
		BaseURL:  preset.BaseURL,
		APIKey:   preset.KeyFromEnv(),
		Model:    preset.Model,
		Local:    preset.Local,
	}
	if preset.Name == "ollama" {
		settings.BaseURL = c.OllamaURL
		settings.Model = c.OllamaModel
	}
	if c.BaseURL != "" {
		settings.BaseURL = c.BaseURL
	}
	if settings.APIKey == "" {
		settings.APIKey = c.Keys[preset.Name]
	}
	// The legacy openai_* settings name a host by URL. When that host is this
	// provider, its key and model still apply, so picking the provider in
	// /settings does not lose a key that is already saved. The key is never
	// offered to any other host.
	if legacy, ok := llm.PresetForBaseURL(c.OpenAIBaseURL); ok && legacy.Name == preset.Name && c.BaseURL == "" && c.OpenAIAPIKey != "" {
		if settings.APIKey == "" {
			settings.APIKey = c.OpenAIAPIKey
		}
		if c.OpenAIModel != "" {
			settings.Model = c.OpenAIModel
		}
	}
	if c.Model != "" {
		settings.Model = c.Model
	}
	return settings
}

func newModelClient(cfg Config) (llm.ModelClient, error) {
	settings := cfg.resolveModel()
	if strings.TrimSpace(settings.BaseURL) == "" {
		return nil, fmt.Errorf("provider %q needs base_url in %s", settings.Provider, ConfigPath())
	}
	client, err := llm.New(llm.ClientConfig{
		Provider: settings.Provider,
		Label:    settings.Label,
		BaseURL:  settings.BaseURL,
		APIKey:   settings.APIKey,
		Model:    settings.Model,
		Local:    settings.Local,
	})
	if err != nil {
		return nil, fmt.Errorf("%s setup failed: %w", fallbackString(settings.Label, "model"), err)
	}
	return client, nil
}

func initProviders(cfg Config) (search.SearchProvider, llm.LLMProvider, error) {
	var searchProvider search.SearchProvider = noSearch{}
	if strings.TrimSpace(cfg.TavilyAPIKey) != "" {
		tavily, err := search.NewTavily(cfg.TavilyAPIKey, cfg.SearchDepth, cfg.MaxResults)
		if err != nil {
			return nil, nil, fmt.Errorf("search setup failed: %w", err)
		}
		searchProvider = tavily
	}
	client, err := newModelClient(cfg)
	if err != nil {
		return nil, nil, err
	}
	return searchProvider, client, nil
}

// updateConfigFile re-reads the config file, applies change and writes it
// back. It never starts from the in-memory config, which holds env and flag
// overrides (including secrets) that must not land on disk.
func updateConfigFile(path string, change func(*Config)) error {
	cfg, err := loadConfigFile(path)
	if err != nil {
		return fmt.Errorf("read config: %w", err)
	}
	change(&cfg)
	return writeConfigFile(path, cfg)
}

func writeConfigFile(path string, cfg Config) error {
	cfg.normalize()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.toml")
	if err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	defer os.Remove(tmp.Name())
	rendered, err := renderConfigTOML(cfg)
	if err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(rendered); err != nil {
		tmp.Close()
		return fmt.Errorf("write config: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("write config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

func renderConfigTOML(cfg Config) (string, error) {
	var b strings.Builder
	var bad error
	str := func(value string) string {
		quoted, err := tomlString(value)
		if err != nil && bad == nil {
			bad = err
		}
		return quoted
	}
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	defaults := DefaultConfig()
	line("# seek configuration")
	line("")
	line("# Answer model. provider is one of: %s, or custom (set base_url).", strings.Join(llm.PresetNames(), ", "))
	line("provider = %s", str(cfg.Provider))
	line("model = %s", str(cfg.Model))
	line("base_url = %s", str(cfg.BaseURL))
	line("")
	line("tavily_api_key = %s", str(cfg.TavilyAPIKey))
	line("search_depth = %s", str(cfg.SearchDepth))
	line("max_results = %d", cfg.MaxResults)
	line("")
	line("output_format = %s", str(cfg.OutputFormat))
	line("theme = %s", str(cfg.Theme))
	line("display = %s", str(cfg.Display))
	line("print_on_exit = %t", cfg.PrintOnExit)
	line("browser = %s", str(cfg.Browser))
	line("max_turns = %d", cfg.MaxTurns)
	line("history_enabled = %t", cfg.HistoryEnabled)
	line("memory = %t", cfg.Memory)
	if cfg.HistoryDBPath != DefaultHistoryDBPath() {
		line("history_db_path = %s", str(cfg.HistoryDBPath))
	}
	legacy := cfg.LLMBackend != "" || cfg.OllamaURL != defaults.OllamaURL || cfg.OllamaModel != defaults.OllamaModel ||
		cfg.OpenAIAPIKey != "" || cfg.OpenAIBaseURL != defaults.OpenAIBaseURL || cfg.OpenAIModel != defaults.OpenAIModel
	if legacy {
		line("")
		line("# Legacy backend settings, used when provider is empty.")
		line("llm_backend = %s", str(cfg.LLMBackend))
		line("ollama_url = %s", str(cfg.OllamaURL))
		line("ollama_model = %s", str(cfg.OllamaModel))
		line("openai_api_key = %s", str(cfg.OpenAIAPIKey))
		line("openai_base_url = %s", str(cfg.OpenAIBaseURL))
		line("openai_model = %s", str(cfg.OpenAIModel))
	}
	if len(cfg.Keys) > 0 {
		names := make([]string, 0, len(cfg.Keys))
		for name := range cfg.Keys {
			names = append(names, name)
		}
		sort.Strings(names)
		line("")
		line("# API keys by provider. Env vars such as OPENROUTER_API_KEY take precedence.")
		line("[keys]")
		for _, name := range names {
			line("%s = %s", tomlKey(name), str(cfg.Keys[name]))
		}
	}
	return b.String(), bad
}

// tomlString quotes value as a TOML basic string. TOML files must be UTF-8,
// so invalid UTF-8 is an error rather than a file that fails to load.
func tomlString(value string) (string, error) {
	if !utf8.ValidString(value) {
		return `""`, fmt.Errorf("config value %q is not valid UTF-8", value)
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range value {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String(), nil
}

func tomlKey(name string) string {
	for _, r := range name {
		if !(r == '-' || r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			quoted, _ := tomlString(name)
			return quoted
		}
	}
	return name
}
