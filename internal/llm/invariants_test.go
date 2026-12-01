package llm

import "testing"

// validateBaseURL with requireTLSForRemote (as NewClient calls it) accepts
// plain http only for hosts on this machine or a private network: localhost,
// *.local, single-label names, and loopback, private, link-local, CGNAT or
// unspecified IPs. These cases pin that behaviour.
func TestInvariantValidateBaseURLLocalHTTP(t *testing.T) {
	accepted := map[string]string{
		"http://192.168.1.5:11434": "http://192.168.1.5:11434",
		"http://ollama.local":      "http://ollama.local",
		"http://localhost:11434":   "http://localhost:11434",
		"http://127.0.0.1/":        "http://127.0.0.1",
		"http://[::1]:8080":        "http://[::1]:8080",
		"http://10.0.0.2":          "http://10.0.0.2",
		"http://172.16.0.1":        "http://172.16.0.1",
		"http://169.254.1.1":       "http://169.254.1.1",
		"http://[fd00::1]":         "http://[fd00::1]",
		"https://example.com/v1":   "https://example.com/v1",
		"192.168.1.5:11434":        "http://192.168.1.5:11434", // no scheme on a private host: http, as OLLAMA_HOST is usually written
		"http://ollama:11434":      "http://ollama:11434",      // single-label host, e.g. a compose service name
		"http://100.64.0.1":        "http://100.64.0.1",        // shared address space (CGNAT, Tailscale)
		"http://0.0.0.0":           "http://0.0.0.0",           // OLLAMA_HOST=0.0.0.0 reaches the local server
		"api.groq.com/openai":      "https://api.groq.com/openai",
	}
	for input, want := range accepted {
		got, _, err := validateBaseURL(input, "https://api.groq.com/openai", "openai_base_url", true)
		if err != nil || got != want {
			t.Errorf("validateBaseURL(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	rejected := []string{
		"http://example.com",
		"http://localhost.example.com", // only the exact name localhost is trusted
		"ftp://192.168.1.5",            // scheme
		"http://",                      // no host
	}
	for _, input := range rejected {
		if got, _, err := validateBaseURL(input, "https://api.groq.com/openai", "openai_base_url", true); err == nil {
			t.Errorf("validateBaseURL(%q) = %q, want an error", input, got)
		}
	}
}

// endpointURL keeps a base that already has a version segment and adds /v1
// otherwise.
func TestInvariantChatCompletionsURLKnownBases(t *testing.T) {
	for base, want := range map[string]string{
		"https://api.groq.com/openai":  "https://api.groq.com/openai/v1/chat/completions",
		"https://openrouter.ai/api/v1": "https://openrouter.ai/api/v1/chat/completions",
		"https://api.openai.com":       "https://api.openai.com/v1/chat/completions",
		"https://api.together.xyz/v1/": "https://api.together.xyz/v1/chat/completions",
		"http://localhost:11434/v1":    "http://localhost:11434/v1/chat/completions",
	} {
		if got := endpointURL(base, "chat/completions"); got != want {
			t.Errorf("endpointURL(%q) = %q, want %q", base, got, want)
		}
	}
}
