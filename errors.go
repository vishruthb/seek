package main

import (
	"errors"
	"fmt"
	"strings"
	"time"

	llmpkg "seek/llm"
	searchpkg "seek/search"
)

// friendlyError turns provider errors into one or two sentences that say
// what failed and what to do.
func friendlyError(err error, cfg Config) string {
	if err == nil {
		return ""
	}
	safe := func(text string) string { return strings.TrimSpace(sanitizeTerminalText(text)) }

	var searchErr *searchpkg.APIError
	if errors.As(err, &searchErr) {
		switch searchErr.StatusCode {
		case 401, 403:
			return safe(fmt.Sprintf("Tavily rejected the API key. Update tavily_api_key in %s or set TAVILY_API_KEY. Get a key at https://tavily.com", ConfigPath()))
		case 429:
			return safe("Tavily rate limited the request." + retryHint(searchErr.RetryAfter))
		}
	}

	var llmErr *llmpkg.APIError
	if errors.As(err, &llmErr) {
		settings := cfg.resolveModel()
		switch llmErr.StatusCode {
		case 401, 403:
			if settings.Local {
				return safe(llmErr.Message)
			}
			return safe(fmt.Sprintf("%s rejected the API key. Add it under [keys] in %s or export %s.", fallbackString(settings.Label, llmErr.Provider), ConfigPath(), keyEnvHint(settings.Provider)))
		case 404:
			return safe(llmErr.Message + ". Check the model id with /models.")
		case 429:
			return safe(fallbackString(settings.Label, llmErr.Provider) + " rate limited the request." + retryHint(llmErr.RetryAfter))
		}
	}

	msg := err.Error()
	switch {
	case strings.Contains(strings.ToLower(msg), "tavily api key is missing"):
		return safe(fmt.Sprintf("Tavily API key is missing. Set tavily_api_key in %s or TAVILY_API_KEY. Get a key at https://tavily.com", ConfigPath()))
	case strings.HasPrefix(msg, "Cannot connect to"):
		return safe(msg + " Or switch providers with /provider.")
	default:
		return safe(msg)
	}
}

func retryHint(after time.Duration) string {
	if after > 0 {
		return fmt.Sprintf(" Retry in %s.", after.Round(time.Second))
	}
	return " Try again in a moment."
}

func keyEnvHint(provider string) string {
	if preset, ok := llmpkg.LookupPreset(provider); ok && len(preset.KeyEnv) > 0 {
		return preset.KeyEnv[0]
	}
	return "SEEK_API_KEY"
}

func activeModel(cfg Config) string { return cfg.resolveModel().Model }
