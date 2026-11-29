package llm

import (
	"context"
	"errors"
	"strings"
)

// JSONProvider is implemented by backends with a native JSON output mode.
type JSONProvider interface {
	ChatJSON(ctx context.Context, messages []Message) (string, error)
}

// CompleteJSON returns the model's reply as the text of one JSON object. It
// prefers the backend's JSON mode and falls back to plain chat for servers
// that reject it.
func CompleteJSON(ctx context.Context, provider LLMProvider, messages []Message) (string, error) {
	if provider == nil {
		return "", errors.New("no language model configured")
	}
	if jsonProvider, ok := provider.(JSONProvider); ok {
		out, err := jsonProvider.ChatJSON(ctx, messages)
		if err == nil {
			return ExtractJSON(out), nil
		}
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != 400 {
			return "", err
		}
	}
	out, err := provider.StreamChat(ctx, messages, nil)
	if err != nil {
		return "", err
	}
	return ExtractJSON(out), nil
}

// ExtractJSON pulls the JSON object out of a model reply that may wrap it in
// prose, code fences or reasoning tags. It returns "" when the object is
// missing or cut off: a reply truncated mid-object must not be mistaken for
// one of the smaller objects nested inside it.
func ExtractJSON(raw string) string {
	if idx := strings.LastIndex(raw, "</think>"); idx >= 0 {
		raw = raw[idx+len("</think>"):]
	}
	start := strings.IndexByte(raw, '{')
	if start < 0 {
		return ""
	}
	end := matchBrace(raw, start)
	if end < start {
		return ""
	}
	return raw[start : end+1]
}

func matchBrace(s string, start int) int {
	depth := 0
	inString := false
	escaped := false
	for idx := start; idx < len(s); idx++ {
		c := s[idx]
		switch {
		case escaped:
			escaped = false
		case inString:
			switch c {
			case '\\':
				escaped = true
			case '"':
				inString = false
			}
		case c == '"':
			inString = true
		case c == '{':
			depth++
		case c == '}':
			depth--
			if depth == 0 {
				return idx
			}
		}
	}
	return -1
}
