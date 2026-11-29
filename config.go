package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"seek/llm"
	"seek/search"
)

const (
	defaultSearchDepth  = "basic"
	defaultMaxResults   = 5
	defaultLLMBackend   = "ollama"
	defaultOllamaURL    = "http://localhost:11434"
	defaultOllamaModel  = "llama3.1:8b"
	defaultOpenAIURL    = "https://api.groq.com/openai"
	defaultOpenAIModel  = "llama-3.3-70b-versatile"
	defaultTheme        = "auto"
	defaultOutputFormat = "concise"
	defaultMaxTurns     = 10
	defaultHistoryOn    = true
	defaultEngine       = "excerpts"
	defaultWeb          = "auto"
	defaultEmbedBackend = "auto"
	defaultServeAddr    = "127.0.0.1:7335"
)

type Config struct {
	TavilyAPIKey   string `toml:"tavily_api_key"`
	SearchDepth    string `toml:"search_depth"`
	MaxResults     int    `toml:"max_results"`
	LLMBackend     string `toml:"llm_backend"`
	OllamaURL      string `toml:"ollama_url"`
	OllamaModel    string `toml:"ollama_model"`
	OpenAIAPIKey   string `toml:"openai_api_key"`
	OpenAIBaseURL  string `toml:"openai_base_url"`
	OpenAIModel    string `toml:"openai_model"`
	OutputFormat   string `toml:"output_format"`
	Theme          string `toml:"theme"`
	PrintOnExit    bool   `toml:"print_on_exit"`
	Browser        string `toml:"browser"`
	MaxTurns       int    `toml:"max_turns"`
	HistoryEnabled bool   `toml:"history_enabled"`
	HistoryDBPath  string `toml:"history_db_path"`

	// Engine selects how questions are answered: "excerpts" arranges
	// verbatim passages from the local corpus, "classic" summarises live
	// web search results.
	Engine string `toml:"engine"`
	// Web controls reading the web while answering: "auto" (only when the
	// corpus is thin), "always" or "never".
	Web    string `toml:"web"`
	Verify bool   `toml:"verify"`
	// EmbedBackend is "auto", "ollama", "openai" or "none".
	EmbedBackend   string   `toml:"embed_backend"`
	EmbedModel     string   `toml:"embed_model"`
	CorpusDBPath   string   `toml:"corpus_db_path"`
	ServeAddr      string   `toml:"serve_addr"`
	AllowedOrigins []string `toml:"allowed_origins"`
}

func DefaultConfig() Config {
	return Config{
		SearchDepth:    defaultSearchDepth,
		MaxResults:     defaultMaxResults,
		LLMBackend:     defaultLLMBackend,
		OllamaURL:      defaultOllamaURL,
		OllamaModel:    defaultOllamaModel,
		OpenAIBaseURL:  defaultOpenAIURL,
		OpenAIModel:    defaultOpenAIModel,
		OutputFormat:   defaultOutputFormat,
		Theme:          defaultTheme,
		MaxTurns:       defaultMaxTurns,
		HistoryEnabled: defaultHistoryOn,
		Engine:         defaultEngine,
		Web:            defaultWeb,
		Verify:         true,
		EmbedBackend:   defaultEmbedBackend,
		ServeAddr:      defaultServeAddr,
	}
}

func DefaultCorpusDBPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".config", "seek", "corpus.db")
	}
	return filepath.Join(configDirPath(home), "corpus.db")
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
	if key := strings.TrimSpace(os.Getenv("TAVILY_API_KEY")); key != "" {
		cfg.TavilyAPIKey = key
	}
	if model := strings.TrimSpace(os.Getenv("SEEK_OLLAMA_MODEL")); model != "" {
		cfg.OllamaModel = model
	}
	if host := strings.TrimSpace(os.Getenv("OLLAMA_HOST")); host != "" {
		cfg.OllamaURL = host
	}
	if key := strings.TrimSpace(os.Getenv("OPENAI_API_KEY")); key != "" {
		cfg.OpenAIAPIKey = key
	}
	if baseURL := strings.TrimSpace(os.Getenv("OPENAI_BASE_URL")); baseURL != "" {
		cfg.OpenAIBaseURL = baseURL
	}
	if model := strings.TrimSpace(os.Getenv("SEEK_OPENAI_MODEL")); model != "" {
		cfg.OpenAIModel = model
	}
	if format := strings.TrimSpace(os.Getenv("SEEK_FORMAT")); format != "" {
		cfg.OutputFormat = format
	}
	if theme := strings.TrimSpace(os.Getenv("SEEK_THEME")); theme != "" {
		cfg.Theme = theme
	}
	if path := strings.TrimSpace(os.Getenv("SEEK_HISTORY_DB_PATH")); path != "" {
		cfg.HistoryDBPath = path
	}
	if value := strings.TrimSpace(os.Getenv("SEEK_ENGINE")); value != "" {
		cfg.Engine = value
	}
	if value := strings.TrimSpace(os.Getenv("SEEK_WEB")); value != "" {
		cfg.Web = value
	}
	if value := strings.TrimSpace(os.Getenv("SEEK_EMBED_BACKEND")); value != "" {
		cfg.EmbedBackend = value
	}
	if value := strings.TrimSpace(os.Getenv("SEEK_EMBED_MODEL")); value != "" {
		cfg.EmbedModel = value
	}
	if value := strings.TrimSpace(os.Getenv("SEEK_CORPUS_DB_PATH")); value != "" {
		cfg.CorpusDBPath = value
	}
	if value := strings.TrimSpace(os.Getenv("SEEK_HOST")); value != "" {
		cfg.ServeAddr = value
	}
	if value := strings.TrimSpace(os.Getenv("SEEK_ORIGINS")); value != "" {
		cfg.AllowedOrigins = strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' })
	}
	if value := strings.TrimSpace(os.Getenv("SEEK_VERIFY")); value != "" {
		switch strings.ToLower(value) {
		case "1", "true", "yes", "on":
			cfg.Verify = true
		case "0", "false", "no", "off":
			cfg.Verify = false
		}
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

func (c *Config) ApplyFlagOverrides(backend, model, depth, format string, results int) {
	if value := strings.TrimSpace(strings.ToLower(backend)); value != "" {
		c.LLMBackend = value
	}
	if value := strings.TrimSpace(model); value != "" {
		switch strings.ToLower(c.LLMBackend) {
		case "openai":
			c.OpenAIModel = value
		default:
			c.OllamaModel = value
		}
	}
	if value := strings.TrimSpace(strings.ToLower(depth)); value != "" {
		c.SearchDepth = value
	}
	if value := strings.TrimSpace(strings.ToLower(format)); value != "" {
		c.OutputFormat = value
	}
	if results > 0 {
		c.MaxResults = results
	}
	c.normalize()
}

func (c *Config) normalize() {
	switch strings.TrimSpace(strings.ToLower(c.SearchDepth)) {
	case "", "basic":
		c.SearchDepth = defaultSearchDepth
	case "advanced":
		c.SearchDepth = "advanced"
	default:
		c.SearchDepth = defaultSearchDepth
	}

	if c.MaxResults <= 0 {
		c.MaxResults = defaultMaxResults
	}

	switch strings.TrimSpace(strings.ToLower(c.LLMBackend)) {
	case "", "ollama":
		c.LLMBackend = defaultLLMBackend
	case "openai":
		c.LLMBackend = "openai"
	default:
		c.LLMBackend = defaultLLMBackend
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

	switch format := strings.TrimSpace(strings.ToLower(c.OutputFormat)); format {
	case "", "concise":
		c.OutputFormat = defaultOutputFormat
	case "learning", "explanatory", "oneliner":
		c.OutputFormat = format
	default:
		c.OutputFormat = defaultOutputFormat
	}

	switch theme := strings.TrimSpace(strings.ToLower(c.Theme)); theme {
	case "", "auto", "dark", "pastel", "light", "dracula", "tokyo-night", "mono", "mono-dark":
		if theme == "" {
			c.Theme = defaultTheme
		} else {
			c.Theme = theme
		}
	default:
		c.Theme = defaultTheme
	}

	if c.MaxTurns <= 0 {
		c.MaxTurns = defaultMaxTurns
	}
	if strings.TrimSpace(c.HistoryDBPath) == "" {
		c.HistoryDBPath = DefaultHistoryDBPath()
	}

	switch strings.TrimSpace(strings.ToLower(c.Engine)) {
	case "classic":
		c.Engine = "classic"
	default:
		c.Engine = defaultEngine
	}
	switch strings.TrimSpace(strings.ToLower(c.Web)) {
	case "always", "never":
		c.Web = strings.TrimSpace(strings.ToLower(c.Web))
	default:
		c.Web = defaultWeb
	}
	switch strings.TrimSpace(strings.ToLower(c.EmbedBackend)) {
	case "ollama", "openai", "none":
		c.EmbedBackend = strings.TrimSpace(strings.ToLower(c.EmbedBackend))
	default:
		c.EmbedBackend = defaultEmbedBackend
	}
	c.EmbedModel = strings.TrimSpace(c.EmbedModel)
	if strings.TrimSpace(c.CorpusDBPath) == "" {
		c.CorpusDBPath = DefaultCorpusDBPath()
	}
	if strings.TrimSpace(c.ServeAddr) == "" {
		c.ServeAddr = defaultServeAddr
	}
}

func initProviders(cfg Config) (search.SearchProvider, llm.LLMProvider, error) {
	searchProvider, err := search.NewTavily(cfg.TavilyAPIKey, cfg.SearchDepth, cfg.MaxResults)
	if err != nil {
		return nil, nil, fmt.Errorf("search setup failed: %w", err)
	}

	switch cfg.LLMBackend {
	case "ollama":
		return searchProvider, llm.NewOllama(cfg.OllamaURL, cfg.OllamaModel), nil
	case "openai":
		llmProvider, err := llm.NewOpenAI(cfg.OpenAIAPIKey, cfg.OpenAIBaseURL, cfg.OpenAIModel)
		if err != nil {
			return nil, nil, fmt.Errorf("openai setup failed: %w", err)
		}
		return searchProvider, llmProvider, nil
	default:
		return nil, nil, fmt.Errorf("unknown llm_backend: %q (use \"ollama\" or \"openai\")", cfg.LLMBackend)
	}
}
