package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"seek/internal/llm"
)

func TestRunSetupWizardWritesConfigFile(t *testing.T) {
	clearProviderEnv(t)
	restore := listModels
	listModels = func(context.Context, modelSettings) ([]llm.ModelInfo, error) {
		return []llm.ModelInfo{{ID: "openrouter/free", Free: true}, {ID: "x/paid"}}, nil
	}
	defer func() { listModels = restore }()

	path := filepath.Join(t.TempDir(), "seek", "config.toml")
	input := strings.NewReader(strings.Join([]string{
		"openrouter",
		"sk-or-test",
		"",
		"tvly-test",
		"advanced",
		"8",
		"learning",
		"fullscreen",
		"",
	}, "\n"))

	var output strings.Builder
	if err := runSetupWizard(input, &output, path); err != nil {
		t.Fatalf("runSetupWizard: %v", err)
	}

	cfg, err := loadConfigFile(path)
	if err != nil {
		t.Fatalf("loadConfigFile: %v", err)
	}

	if got := cfg.resolveModel(); got.Provider != "openrouter" || got.Model != "openrouter/free" || got.APIKey != "sk-or-test" {
		t.Fatalf("unexpected model settings %+v", got)
	}
	if cfg.TavilyAPIKey != "tvly-test" || cfg.Display != "fullscreen" {
		t.Fatalf("expected tavily key and display, got %+v", cfg)
	}
	if !strings.Contains(output.String(), "openrouter/free  free") {
		t.Fatalf("expected model list in output, got %q", output.String())
	}
	if cfg.SearchDepth != "advanced" || cfg.MaxResults != 8 || cfg.OutputFormat != "learning" {
		t.Fatalf("unexpected search config: depth=%q results=%d format=%q", cfg.SearchDepth, cfg.MaxResults, cfg.OutputFormat)
	}
	if cfg.Theme != "auto" {
		t.Fatalf("expected setup to keep auto theme by default, got %q", cfg.Theme)
	}
	if !strings.Contains(output.String(), "wrote config to") {
		t.Fatalf("expected success output, got %q", output.String())
	}
	if !strings.Contains(output.String(), "search queries are sent to Tavily") {
		t.Fatalf("expected privacy note in setup output, got %q", output.String())
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat config: %v", err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("expected config to avoid group/world permissions, got %o", info.Mode().Perm())
	}
}

func TestRunSetupWizardKeepsExistingConfigWhenOverwriteDeclined(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	original := []byte("llm_backend = \"ollama\"\nollama_model = \"llama3.1:8b\"\n")
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatalf("write existing config: %v", err)
	}

	var output strings.Builder
	if err := runSetupWizard(strings.NewReader("n\n"), &output, path); err != nil {
		t.Fatalf("runSetupWizard: %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if string(got) != string(original) {
		t.Fatalf("expected config to remain unchanged, got %q", string(got))
	}
	if !strings.Contains(output.String(), "setup cancelled") {
		t.Fatalf("expected cancel message, got %q", output.String())
	}
	if !strings.Contains(output.String(), "search queries are sent to Tavily") {
		t.Fatalf("expected privacy note in setup output, got %q", output.String())
	}
}
