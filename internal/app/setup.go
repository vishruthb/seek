package app

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"seek/internal/llm"
	searchpkg "seek/internal/search"
)

func runSetup() error {
	return runSetupWizard(os.Stdin, os.Stdout, ConfigPath())
}

// listModels is a variable so tests can stub the network.
var listModels = func(ctx context.Context, settings modelSettings) ([]llm.ModelInfo, error) {
	client, err := llm.New(llm.ClientConfig{
		Provider: settings.Provider,
		Label:    settings.Label,
		BaseURL:  settings.BaseURL,
		APIKey:   settings.APIKey,
		Local:    settings.Local,
	})
	if err != nil {
		return nil, err
	}
	return client.Models(ctx)
}

func runSetupWizard(in io.Reader, out io.Writer, path string) error {
	cfg, err := loadConfigFile(path)
	if err != nil {
		return fmt.Errorf("load existing config: %w", err)
	}

	reader := bufio.NewReader(in)
	exists := false
	if _, err := os.Stat(path); err == nil {
		exists = true
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("stat config path: %w", err)
	}

	fmt.Fprintln(out, "seek setup")
	fmt.Fprintln(out, "press enter to keep the value in brackets.")
	fmt.Fprintln(out, "note: search queries are sent to Tavily. Attached file contents and search results are sent to your model provider.")
	fmt.Fprintf(out, "config path: %s\n\n", path)

	if exists {
		overwrite, err := promptBool(reader, out, "overwrite the existing config", true)
		if err != nil {
			return err
		}
		if !overwrite {
			fmt.Fprintln(out, "setup cancelled.")
			return nil
		}
		fmt.Fprintln(out)
	}

	current := cfg.resolveModel().Provider
	if cfg.Provider == "" {
		if detected, ok := llm.DetectPreset(); ok {
			current = detected.Name
		}
	}
	if current == "" {
		current = "openrouter"
	}
	fmt.Fprintln(out, "providers: "+strings.Join(llm.PresetNames(), ", ")+", custom")
	provider, err := promptChoice(reader, out, "provider", current, append(llm.PresetNames(), llm.CustomPreset))
	if err != nil {
		return err
	}
	if provider != cfg.Provider {
		cfg.Model, cfg.BaseURL = "", ""
	}
	cfg.Provider, cfg.LLMBackend = provider, ""
	preset, known := llm.LookupPreset(provider)

	if !known || preset.Local {
		fallbackURL := preset.BaseURL
		if provider == "ollama" {
			fallbackURL = cfg.OllamaURL
		}
		baseURL, err := promptString(reader, out, "base url", fallbackString(cfg.BaseURL, fallbackURL))
		if err != nil {
			return err
		}
		if baseURL != fallbackURL {
			cfg.BaseURL = baseURL
		}
	}
	if !preset.Local {
		label := provider + " api key"
		if envKey := preset.KeyFromEnv(); envKey != "" {
			label += " (" + preset.KeyEnv[0] + " is set and wins)"
		}
		key, err := promptSecret(reader, in, out, label, cfg.Keys[provider])
		if err != nil {
			return err
		}
		if key != "" {
			if cfg.Keys == nil {
				cfg.Keys = map[string]string{}
			}
			cfg.Keys[provider] = key
		}
	}

	settings := cfg.presetSettings(provider)
	suggested := settings.Model
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	models, listErr := listModels(ctx, settings)
	cancel()
	if listErr == nil && len(models) > 0 {
		fmt.Fprintln(out, "models:")
		for i, info := range models {
			if i == 12 {
				fmt.Fprintf(out, "  ... %d more, see seek --models\n", len(models)-i)
				break
			}
			mark := ""
			if price := info.PriceLabel(); price != "" {
				mark = "  " + price
			}
			fmt.Fprintf(out, "  %s%s\n", info.ID, mark)
		}
		if suggested == "" {
			suggested = models[0].ID
		}
	}
	model, err := promptString(reader, out, "model", suggested)
	if err != nil {
		return err
	}
	if model != "" && model != settings.Model {
		cfg.Model = model
	} else if model == settings.Model {
		cfg.Model = ""
	}
	if provider == "ollama" && cfg.Model != "" {
		cfg.OllamaModel, cfg.Model = cfg.Model, ""
	}

	cfg.TavilyAPIKey, err = promptSecret(reader, in, out, "tavily api key", cfg.TavilyAPIKey)
	if err != nil {
		return err
	}
	cfg.SearchDepth, err = promptChoice(reader, out, "search depth", cfg.SearchDepth, searchpkg.Depths)
	if err != nil {
		return err
	}
	cfg.MaxResults, err = promptInt(reader, out, "max results", cfg.MaxResults)
	if err != nil {
		return err
	}
	cfg.OutputFormat, err = promptChoice(reader, out, "answer style", cfg.OutputFormat, outputFormats)
	if err != nil {
		return err
	}
	cfg.Display, err = promptChoice(reader, out, "display", cfg.Display, []string{"inline", "fullscreen"})
	if err != nil {
		return err
	}

	if err := writeConfigFile(path, cfg); err != nil {
		return err
	}

	fmt.Fprintln(out)
	fmt.Fprintf(out, "wrote config to %s\n", path)
	fmt.Fprintln(out, "try: seek \"how do I read a file line by line in go\"")
	return nil
}

func promptString(reader *bufio.Reader, out io.Writer, label, current string) (string, error) {
	fmt.Fprintf(out, "%s [%s]: ", label, current)
	line, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return "", fmt.Errorf("read %s: %w", label, err)
	}
	value := strings.TrimSpace(line)
	if value == "" {
		return current, nil
	}
	return value, nil
}

func promptSecret(reader *bufio.Reader, in io.Reader, out io.Writer, label, current string) (string, error) {
	hint := "blank"
	if strings.TrimSpace(current) != "" {
		hint = "currently set"
	}
	fmt.Fprintf(out, "%s [%s]: ", label, hint)

	if file, ok := in.(*os.File); ok && term.IsTerminal(int(file.Fd())) {
		line, err := term.ReadPassword(int(file.Fd()))
		fmt.Fprintln(out)
		if err != nil {
			return "", fmt.Errorf("read %s: %w", label, err)
		}
		value := strings.TrimSpace(string(line))
		if value == "" {
			return current, nil
		}
		return value, nil
	}

	line, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return "", fmt.Errorf("read %s: %w", label, err)
	}
	value := strings.TrimSpace(line)
	if value == "" {
		return current, nil
	}
	return value, nil
}

func promptChoice(reader *bufio.Reader, out io.Writer, label, current string, allowed []string) (string, error) {
	for {
		fmt.Fprintf(out, "%s [%s] (%s): ", label, current, strings.Join(allowed, "/"))
		line, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return "", fmt.Errorf("read %s: %w", label, err)
		}
		value := strings.TrimSpace(strings.ToLower(line))
		if value == "" {
			return current, nil
		}
		for _, option := range allowed {
			if value == option {
				return value, nil
			}
		}
		fmt.Fprintf(out, "enter one of: %s\n", strings.Join(allowed, ", "))
	}
}

func promptInt(reader *bufio.Reader, out io.Writer, label string, current int) (int, error) {
	for {
		fmt.Fprintf(out, "%s [%d]: ", label, current)
		line, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return 0, fmt.Errorf("read %s: %w", label, err)
		}
		value := strings.TrimSpace(line)
		if value == "" {
			return current, nil
		}
		n, err := strconv.Atoi(value)
		if err == nil && n > 0 {
			return n, nil
		}
		fmt.Fprintln(out, "enter a positive number.")
	}
}

func promptBool(reader *bufio.Reader, out io.Writer, label string, current bool) (bool, error) {
	defaultValue := "y"
	if !current {
		defaultValue = "n"
	}
	for {
		fmt.Fprintf(out, "%s [y/n] (%s): ", label, defaultValue)
		line, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return false, fmt.Errorf("read %s: %w", label, err)
		}
		value := strings.TrimSpace(strings.ToLower(line))
		switch value {
		case "":
			return current, nil
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		default:
			fmt.Fprintln(out, "enter y or n.")
		}
	}
}
