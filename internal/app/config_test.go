package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"seek/internal/llm"
)

func TestLoadConfigAppliesFileThenEnvOverrides(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	configDir := filepath.Join(home, ".config", "seek")
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}

	configBody := `
tavily_api_key = "config-tavily"
search_depth = "advanced"
max_results = 7
llm_backend = "openai"
openai_api_key = "config-openai"
openai_base_url = "https://api.example.com/openai"
openai_model = "config-model"
output_format = "learning"
theme = "light"
max_turns = 4
`
	if err := os.WriteFile(filepath.Join(configDir, "config.toml"), []byte(configBody), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	t.Setenv("TAVILY_API_KEY", "env-tavily")
	t.Setenv("OPENAI_API_KEY", "env-openai")
	t.Setenv("SEEK_OPENAI_MODEL", "env-model")
	t.Setenv("SEEK_FORMAT", "oneliner")
	t.Setenv("SEEK_HISTORY_DB_PATH", filepath.Join(home, "custom-history.db"))
	t.Setenv("SEEK_HISTORY_ENABLED", "false")

	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}

	if cfg.TavilyAPIKey != "env-tavily" {
		t.Fatalf("expected env Tavily key, got %q", cfg.TavilyAPIKey)
	}
	if cfg.OpenAIAPIKey != "env-openai" {
		t.Fatalf("expected env OpenAI key, got %q", cfg.OpenAIAPIKey)
	}
	if cfg.OpenAIModel != "env-model" {
		t.Fatalf("expected env model, got %q", cfg.OpenAIModel)
	}
	if cfg.OutputFormat != "oneliner" {
		t.Fatalf("expected env format override, got %q", cfg.OutputFormat)
	}
	if cfg.SearchDepth != "advanced" || cfg.MaxResults != 7 {
		t.Fatalf("expected config file values to remain, got depth=%q results=%d", cfg.SearchDepth, cfg.MaxResults)
	}
	if cfg.Theme != "light" || cfg.MaxTurns != 4 {
		t.Fatalf("expected config file values to remain, got theme=%q max_turns=%d", cfg.Theme, cfg.MaxTurns)
	}
	if cfg.HistoryEnabled {
		t.Fatalf("expected history to be disabled by env override")
	}
	if cfg.HistoryDBPath != filepath.Join(home, "custom-history.db") {
		t.Fatalf("expected history db path override, got %q", cfg.HistoryDBPath)
	}
}

func clearProviderEnv(t *testing.T) {
	t.Helper()
	for _, preset := range llm.Presets {
		for _, name := range preset.KeyEnv {
			t.Setenv(name, "")
		}
	}
	for _, name := range []string{"SEEK_PROVIDER", "SEEK_MODEL", "SEEK_BASE_URL", "SEEK_API_KEY", "OPENAI_BASE_URL"} {
		t.Setenv(name, "")
	}
}

func TestApplyFlagOverridesModelAndLegacyBackend(t *testing.T) {
	clearProviderEnv(t)
	cfg := DefaultConfig()
	cfg.LLMBackend = "openai"
	cfg.ApplyFlagOverrides("", "openai", "my-model", "advanced", "learning", 9)
	got := cfg.resolveModel()
	if got.Model != "my-model" || got.Provider != "groq" || got.BaseURL != defaultOpenAIURL {
		t.Fatalf("legacy openai backend: %+v", got)
	}
	if cfg.SearchDepth != "advanced" || cfg.OutputFormat != "learning" || cfg.MaxResults != 9 {
		t.Fatalf("unexpected overrides: depth=%q format=%q results=%d", cfg.SearchDepth, cfg.OutputFormat, cfg.MaxResults)
	}

	cfg = DefaultConfig()
	cfg.ApplyFlagOverrides("", "ollama", "qwen2.5:7b", "", "", 0)
	if got := cfg.resolveModel(); got.Provider != "ollama" || got.Model != "qwen2.5:7b" || !got.Local {
		t.Fatalf("legacy ollama backend: %+v", got)
	}
}

func TestResolveModelOrder(t *testing.T) {
	clearProviderEnv(t)
	cfg := DefaultConfig()
	if got := cfg.resolveModel(); got.Provider != "ollama" || got.Model != defaultOllamaModel {
		t.Fatalf("no config and no keys should use local ollama, got %+v", got)
	}

	t.Setenv("GROQ_API_KEY", "gsk-env")
	if got := cfg.resolveModel(); got.Provider != "groq" || got.APIKey != "gsk-env" {
		t.Fatalf("a provider key in the environment should be detected, got %+v", got)
	}

	cfg.Provider = "openrouter"
	got := cfg.resolveModel()
	if got.Provider != "openrouter" || got.Model != "openrouter/free" || got.BaseURL != "https://openrouter.ai/api/v1" {
		t.Fatalf("openrouter preset: %+v", got)
	}
	if got.APIKey != "" {
		t.Fatalf("the Groq key must never be sent to OpenRouter, got %q", got.APIKey)
	}

	cfg.Keys = map[string]string{"openrouter": "sk-or-file", "groq": "gsk-file"}
	if got := cfg.resolveModel(); got.APIKey != "sk-or-file" {
		t.Fatalf("expected the openrouter key from [keys], got %q", got.APIKey)
	}
	t.Setenv("OPENROUTER_API_KEY", "sk-or-env")
	if got := cfg.resolveModel(); got.APIKey != "sk-or-env" {
		t.Fatalf("env key should win over [keys], got %q", got.APIKey)
	}

	cfg = DefaultConfig()
	cfg.Provider = "custom"
	cfg.BaseURL = "http://10.0.0.7:8000/v1"
	cfg.Model = "local-model"
	if got := cfg.resolveModel(); got.BaseURL != "http://10.0.0.7:8000/v1" || got.Model != "local-model" {
		t.Fatalf("custom endpoint: %+v", got)
	}
}

func TestUpdateConfigFileKeepsFileValuesAndSkipsEnvSecrets(t *testing.T) {
	clearProviderEnv(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := ConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	body := "provider = \"openrouter\"\nhistory_enabled = false\n[keys]\nopenrouter = \"sk-or-file\"\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TAVILY_API_KEY", "tvly-from-env")
	t.Setenv("GROQ_API_KEY", "gsk-from-env")

	if err := updateConfigFile(path, func(c *Config) { c.Theme = "light" }); err != nil {
		t.Fatal(err)
	}
	written, _ := os.ReadFile(path)
	for _, secret := range []string{"tvly-from-env", "gsk-from-env"} {
		if strings.Contains(string(written), secret) {
			t.Fatalf("env secret %q was written to disk:\n%s", secret, written)
		}
	}
	cfg, err := loadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Theme != "light" || cfg.HistoryEnabled || cfg.Provider != "openrouter" || cfg.Keys["openrouter"] != "sk-or-file" {
		t.Fatalf("config did not round-trip: %+v\n%s", cfg, written)
	}
}

// SEEK_PROVIDER must not inherit model or base_url written for another
// provider, or that provider's key goes to the wrong host.
func TestEnvProviderDoesNotReuseFileEndpoint(t *testing.T) {
	clearProviderEnv(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := ConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	body := "provider = \"custom\"\nbase_url = \"https://a.example/v1\"\nmodel = \"openrouter/free\"\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SEEK_PROVIDER", "groq")
	t.Setenv("GROQ_API_KEY", "gsk-env")
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	got := cfg.resolveModel()
	if got.BaseURL != "https://api.groq.com/openai/v1" || got.Model == "openrouter/free" {
		t.Fatalf("Groq key would go to %s with model %q", got.BaseURL, got.Model)
	}
}

// A custom endpoint never receives OPENAI_API_KEY: it may be any host.
func TestCustomEndpointIgnoresOpenAIKey(t *testing.T) {
	clearProviderEnv(t)
	t.Setenv("OPENAI_API_KEY", "sk-openai")
	cfg := DefaultConfig()
	cfg.Provider, cfg.BaseURL, cfg.Model = "custom", "https://a.example/v1", "m"
	if got := cfg.resolveModel(); got.APIKey != "" {
		t.Fatalf("custom endpoint got the OpenAI key")
	}
	t.Setenv("SEEK_API_KEY", "seek-key")
	if got := cfg.resolveModel(); got.APIKey != "seek-key" {
		t.Fatalf("expected SEEK_API_KEY, got %q", got.APIKey)
	}
}

func TestNormalizeKeepsEverySearchDepth(t *testing.T) {
	for input, want := range map[string]string{
		"":           "fast",
		"nonsense":   "fast",
		"Ultra-Fast": "ultra-fast",
		" fast ":     "fast",
		"basic":      "basic",
		"advanced":   "advanced",
	} {
		cfg := Config{SearchDepth: input}
		cfg.normalize()
		if cfg.SearchDepth != want {
			t.Fatalf("normalize(%q) = %q, want %q", input, cfg.SearchDepth, want)
		}
	}
}

// Picking a provider in /settings clears llm_backend. A key saved in the
// legacy openai_* block for that same host must keep working.
func TestProviderReusesLegacyKeyForTheSameHost(t *testing.T) {
	clearProviderEnv(t)
	cfg := DefaultConfig()
	cfg.OpenAIBaseURL = "https://openrouter.ai/api"
	cfg.OpenAIAPIKey = "sk-or-legacy"
	cfg.OpenAIModel = "vendor/model:free"

	cfg.Provider = "openrouter"
	if got := cfg.resolveModel(); got.APIKey != "sk-or-legacy" || got.Model != "vendor/model:free" {
		t.Fatalf("expected the legacy key and model for openrouter, got key=%q model=%q", got.APIKey, got.Model)
	}
	if keyState(cfg) != "set" {
		t.Fatalf("expected the key to show as set, got %q", keyState(cfg))
	}

	// An explicit model or [keys] entry still wins.
	cfg.Model = "other/model"
	cfg.Keys = map[string]string{"openrouter": "sk-or-new"}
	if got := cfg.resolveModel(); got.APIKey != "sk-or-new" || got.Model != "other/model" {
		t.Fatalf("expected explicit settings to win, got key=%q model=%q", got.APIKey, got.Model)
	}

	// The key is never offered to another host.
	cfg.Model, cfg.Keys = "", nil
	for _, provider := range []string{"groq", "openai", "custom"} {
		cfg.Provider = provider
		if got := cfg.resolveModel(); got.APIKey != "" || got.Model == "vendor/model:free" {
			t.Fatalf("%s got the openrouter key or model: key=%q model=%q", provider, got.APIKey, got.Model)
		}
	}
	cfg.Provider, cfg.BaseURL = "openrouter", "https://proxy.example.com/v1"
	if got := cfg.resolveModel(); got.APIKey != "" {
		t.Fatalf("a custom base_url got the legacy key: %q", got.APIKey)
	}
}

func TestAnthropicProviderResolvesKeyAndDefaultModel(t *testing.T) {
	clearProviderEnv(t)
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-env")
	cfg := DefaultConfig()
	cfg.Provider = "anthropic"
	got := cfg.resolveModel()
	if got.Provider != "anthropic" || got.Label != "Anthropic" || got.APIKey != "sk-ant-env" || got.Model != "claude-sonnet-5-5" {
		t.Fatalf("unexpected settings: provider=%q label=%q model=%q key set=%v", got.Provider, got.Label, got.Model, got.APIKey != "")
	}
	client, err := newModelClient(cfg)
	if err != nil {
		t.Fatalf("newModelClient: %v", err)
	}
	if _, ok := client.(*llm.AnthropicClient); !ok || client.Name() != "anthropic/claude-sonnet-5-5" {
		t.Fatalf("expected the Anthropic client, got %T %q", client, client.Name())
	}
	// The key never goes to another provider.
	cfg.Provider = "openai"
	if key := cfg.resolveModel().APIKey; key != "" {
		t.Fatalf("openai got the Anthropic key")
	}
}

func TestModelPickerShowsPrices(t *testing.T) {
	m := &model{models: []llm.ModelInfo{
		{ID: "a/free", Free: true},
		{ID: "b/paid", Priced: true, InputPrice: 2, OutputPrice: 10},
		{ID: "c/unknown"},
	}}
	items := modelOptions(m)
	if len(items) != 3 || items[0].Detail != "free" || items[1].Detail != "$2 in, $10 out per 1M tokens" || items[2].Detail != "" {
		t.Fatalf("unexpected picker rows: %#v", items)
	}
	list := modelListMarkdown(m.models, "b/paid")
	if !strings.Contains(list, "- `b/paid` $2 in, $10 out per 1M tokens (active)") || !strings.Contains(list, "- `c/unknown`\n") {
		t.Fatalf("unexpected list:\n%s", list)
	}
}
