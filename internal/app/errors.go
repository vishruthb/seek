package app

import (
	"errors"
	"fmt"
	"strings"
	"time"

	llmpkg "seek/internal/llm"
	searchpkg "seek/internal/search"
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
			label := fallbackString(settings.Label, llmErr.Provider)
			if llmErr.Upstream != "" {
				// A router passed on a limit from the host that serves the model.
				text := fallbackString(settings.Model, "This model") + " is rate limited at " + llmErr.Upstream
				if llmErr.SharedPool {
					text += ", on free capacity shared by every " + label + " user"
				}
				hint := " Retry in a moment or switch models with /model."
				if llmErr.RetryAfter > 0 {
					hint = fmt.Sprintf(" Retry in %s or switch models with /model.", llmErr.RetryAfter.Round(time.Second))
				}
				return safe(text + "." + hint)
			}
			if reason := rateLimitReason(llmErr.Message); reason != "" {
				return safe(label + " rate limited the request (" + reason + ")." + retryHint(llmErr.RetryAfter))
			}
			return safe(label + " rate limited the request." + retryHint(llmErr.RetryAfter))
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

// rateLimitReason is the provider's own explanation when it says more than
// "rate limited", such as which quota ran out.
func rateLimitReason(message string) string {
	reason := strings.TrimRight(strings.TrimSpace(message), ".")
	lower := strings.ToLower(reason)
	if reason == "" || lower == "provider returned error" || strings.Contains(lower, "returned http") || len(reason) > 200 {
		return ""
	}
	return reason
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
