package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These tests pin the external surface: flags, env vars, config keys, slash
// commands and the install script contract. Renames must keep the old names
// working.

func TestSurfaceFlagsStayRegistered(t *testing.T) {
	var stdout, stderr bytes.Buffer
	runWithArgs([]string{"-h"}, &stdout, &stderr)
	usage := stderr.String()
	for _, flag := range []string{
		"provider", "models", "inline", "fullscreen",
		"backend", "model", "depth", "format", "results", "history", "project",
		"recent", "stats", "clear-history", "last-error", "resume", "open",
		"config", "setup", "update", "version",
	} {
		if !strings.Contains(usage, "-"+flag) {
			t.Errorf("flag -%s missing from usage:\n%s", flag, usage)
		}
	}
}

func TestSurfaceEnvOverridesStayMapped(t *testing.T) {
	env := map[string]string{
		"TAVILY_API_KEY":       "tvly-env",
		"SEEK_OLLAMA_MODEL":    "qwen:env",
		"OLLAMA_HOST":          "http://10.0.0.2:11434",
		"OPENAI_API_KEY":       "sk-env",
		"OPENAI_BASE_URL":      "https://example.test/v1",
		"SEEK_OPENAI_MODEL":    "env-model",
		"SEEK_FORMAT":          "learning",
		"SEEK_THEME":           "light",
		"SEEK_HISTORY_DB_PATH": "/tmp/seek-env.db",
		"SEEK_HISTORY_ENABLED": "false",
	}
	for key, value := range env {
		t.Setenv(key, value)
	}
	cfg := DefaultConfig()
	applyEnvOverrides(&cfg)
	checks := map[string]string{
		"TAVILY_API_KEY":       cfg.TavilyAPIKey,
		"SEEK_OLLAMA_MODEL":    cfg.OllamaModel,
		"OLLAMA_HOST":          cfg.OllamaURL,
		"OPENAI_API_KEY":       cfg.OpenAIAPIKey,
		"OPENAI_BASE_URL":      cfg.OpenAIBaseURL,
		"SEEK_OPENAI_MODEL":    cfg.OpenAIModel,
		"SEEK_FORMAT":          cfg.OutputFormat,
		"SEEK_THEME":           cfg.Theme,
		"SEEK_HISTORY_DB_PATH": cfg.HistoryDBPath,
	}
	for key, got := range checks {
		if got != env[key] {
			t.Errorf("%s: got %q, want %q", key, got, env[key])
		}
	}
	if cfg.HistoryEnabled {
		t.Errorf("SEEK_HISTORY_ENABLED=false not applied")
	}
}

func TestSurfaceLegacyConfigKeysStayReadable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	legacy := `tavily_api_key = "tvly-file"
search_depth = "advanced"
max_results = 7
llm_backend = "openai"
ollama_url = "http://localhost:11434"
ollama_model = "llama3.1:8b"
openai_api_key = "sk-file"
openai_base_url = "https://api.groq.com/openai"
openai_model = "llama-3.3-70b-versatile"
output_format = "explanatory"
theme = "dark"
print_on_exit = true
browser = "firefox"
max_turns = 4
history_enabled = false
history_db_path = "/tmp/seek-file.db"
`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfigFile(path)
	if err != nil {
		t.Fatalf("loadConfigFile: %v", err)
	}
	if cfg.TavilyAPIKey != "tvly-file" || cfg.SearchDepth != "advanced" || cfg.MaxResults != 7 {
		t.Errorf("search keys not read: %+v", cfg)
	}
	if cfg.LLMBackend != "openai" || cfg.OpenAIAPIKey != "sk-file" || cfg.OpenAIModel != "llama-3.3-70b-versatile" {
		t.Errorf("openai keys not read: %+v", cfg)
	}
	if cfg.OutputFormat != "explanatory" || !cfg.PrintOnExit || cfg.Browser != "firefox" || cfg.MaxTurns != 4 {
		t.Errorf("ui keys not read: %+v", cfg)
	}
	if cfg.HistoryEnabled || cfg.HistoryDBPath != "/tmp/seek-file.db" {
		t.Errorf("history keys not read: %+v", cfg)
	}
}

func TestSurfaceSlashCommandsStayKnown(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, command := range []string{
		"/new", "/resume", "/backend openai", "/mode concise", "/model m", "/depth basic",
		"/results 5", "/toggle", "/context", "/history q", "/recent", "/stats",
		"/clear-history", "/copy", "/show", "/status", "/help", "/exit", "/quit", "/settings", "/usage",
		"/side", "/back", "/chats", "/threads", "/remember x", "/memory", "/forget all",
	} {
		m := NewModelWithOptions(DefaultConfig(), "", &fakeSearchProvider{}, &fakeLLMProvider{name: "fake/m"}, ModelOptions{})
		m.width, m.height = 100, 30
		m.runSlashCommand(command)
		if strings.Contains(strings.ToLower(m.flashText), "unknown command") {
			t.Errorf("%s reported as unknown", command)
		}
	}
}

// repoRoot is the repository root, relative to this package.
const repoRoot = "../.."

func TestSurfaceInstallScriptsMatch(t *testing.T) {
	root, err := os.ReadFile(filepath.Join(repoRoot, "scripts", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	served, err := os.ReadFile(filepath.Join(repoRoot, "landing", "public", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(root, served) {
		t.Fatalf("scripts/install.sh and landing/public/install.sh differ")
	}
	for _, contract := range []string{"SEEK_INSTALL_DIR", "SEEK_VERSION"} {
		if !bytes.Contains(root, []byte(contract)) {
			t.Errorf("install.sh no longer reads %s (used by seek --update)", contract)
		}
	}
}

func TestSurfaceConfigExampleLoads(t *testing.T) {
	cfg, err := loadConfigFile(filepath.Join(repoRoot, "config.example.toml"))
	if err != nil {
		t.Fatalf("config.example.toml does not load: %v", err)
	}
	if cfg.Provider != "openrouter" || cfg.Display != "inline" || len(cfg.Keys) != 0 {
		t.Fatalf("unexpected example config %+v", cfg)
	}
}
