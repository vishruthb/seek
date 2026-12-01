package llm

import (
	"context"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Usage is what one answer consumed, as the provider reported it.
type Usage struct {
	InputTokens  int64
	OutputTokens int64
	// Cost is in US dollars. HasCost is false when the provider reports none.
	Cost    float64
	HasCost bool
}

// RateLimit is one limit a provider reported in its response headers, such
// as requests per minute or tokens per day.
type RateLimit struct {
	Name         string
	Limit        int64
	Remaining    int64
	HasLimit     bool
	HasRemaining bool
	// Reset is how long until the limit refills. Zero when not reported.
	Reset time.Duration
}

// Report is what the last request told us. Either part can be empty: a
// provider may send token counts, rate limits, both or neither.
type Report struct {
	Usage    Usage
	HasUsage bool
	Limits   []RateLimit
}

// Fact is one line of account information, already worded for display.
type Fact struct {
	Label string
	Value string
}

// UsageReporter is a provider that remembers its last response's usage.
type UsageReporter interface {
	LastUsage() Report
}

// AccountReporter is a provider that can describe the account behind the key:
// quota, spend, credit. It returns no facts when the provider has no endpoint
// for that.
type AccountReporter interface {
	Account(ctx context.Context) ([]Fact, error)
}

var (
	openAIRateLimitRE    = regexp.MustCompile(`^x-ratelimit-(limit|remaining|reset)(?:-(.+))?$`)
	anthropicRateLimitRE = regexp.MustCompile(`^anthropic-ratelimit-(.+)-(limit|remaining|reset)$`)
)

// ParseRateLimits reads the rate limit headers that OpenAI-compatible
// providers (x-ratelimit-*) and Anthropic (anthropic-ratelimit-*) send.
func ParseRateLimits(header http.Header) []RateLimit {
	byName := map[string]*RateLimit{}
	for key, values := range header {
		if len(values) == 0 {
			continue
		}
		key = strings.ToLower(key)
		var field, name string
		if match := openAIRateLimitRE.FindStringSubmatch(key); match != nil {
			field, name = match[1], match[2]
		} else if match := anthropicRateLimitRE.FindStringSubmatch(key); match != nil {
			name, field = match[1], match[2]
		} else {
			continue
		}
		if name == "" {
			name = "requests"
		}
		name = strings.ReplaceAll(name, "-", " ")
		limit := byName[name]
		if limit == nil {
			limit = &RateLimit{Name: name}
			byName[name] = limit
		}
		value := strings.TrimSpace(values[0])
		switch field {
		case "limit":
			if n, err := strconv.ParseFloat(value, 64); err == nil {
				limit.Limit, limit.HasLimit = int64(n), true
			}
		case "remaining":
			if n, err := strconv.ParseFloat(value, 64); err == nil {
				limit.Remaining, limit.HasRemaining = int64(n), true
			}
		case "reset":
			limit.Reset = parseReset(value, time.Now())
		}
	}
	limits := make([]RateLimit, 0, len(byName))
	for _, limit := range byName {
		if limit.HasLimit || limit.HasRemaining {
			limits = append(limits, *limit)
		}
	}
	sort.Slice(limits, func(i, j int) bool { return limits[i].Name < limits[j].Name })
	return limits
}

// parseReset reads the forms providers use for a reset time: a Go-style
// duration ("6m0s"), seconds ("59.5"), a Unix time in seconds or
// milliseconds, or an RFC 3339 timestamp.
func parseReset(value string, now time.Time) time.Duration {
	if value == "" {
		return 0
	}
	var wait time.Duration
	if number, err := strconv.ParseFloat(value, 64); err == nil {
		switch {
		case number > 1e11:
			wait = time.UnixMilli(int64(number)).Sub(now)
		case number > 1e9:
			wait = time.Unix(int64(number), 0).Sub(now)
		default:
			wait = time.Duration(number * float64(time.Second))
		}
	} else if duration, err := time.ParseDuration(value); err == nil {
		wait = duration
	} else if at, err := time.Parse(time.RFC3339, value); err == nil {
		wait = at.Sub(now)
	}
	if wait < 0 {
		return 0
	}
	return wait
}
