package llm

import (
	"net/url"
	"os"
	"strings"
)

// Preset names a model provider. All but Anthropic are OpenAI-compatible
// endpoints, and their base URLs were checked against each provider's live
// /models endpoint. Anthropic uses its own Messages API (see anthropic.go). Model is set only where a default is
// known to exist; otherwise the user picks one (seek --models lists them).
type Preset struct {
	Name    string
	Label   string
	BaseURL string
	KeyEnv  []string
	Model   string
	Local   bool
}

var Presets = []Preset{
	{Name: "openrouter", Label: "OpenRouter", BaseURL: "https://openrouter.ai/api/v1", KeyEnv: []string{"OPENROUTER_API_KEY"}, Model: "openrouter/free"},
	{Name: "groq", Label: "Groq", BaseURL: "https://api.groq.com/openai/v1", KeyEnv: []string{"GROQ_API_KEY"}},
	{Name: "cerebras", Label: "Cerebras", BaseURL: "https://api.cerebras.ai/v1", KeyEnv: []string{"CEREBRAS_API_KEY"}},
	{Name: "together", Label: "Together", BaseURL: "https://api.together.xyz/v1", KeyEnv: []string{"TOGETHER_API_KEY"}},
	{Name: "fireworks", Label: "Fireworks", BaseURL: "https://api.fireworks.ai/inference/v1", KeyEnv: []string{"FIREWORKS_API_KEY"}},
	{Name: "deepinfra", Label: "DeepInfra", BaseURL: "https://api.deepinfra.com/v1/openai", KeyEnv: []string{"DEEPINFRA_API_KEY", "DEEPINFRA_TOKEN"}},
	{Name: "huggingface", Label: "Hugging Face", BaseURL: "https://router.huggingface.co/v1", KeyEnv: []string{"HF_TOKEN", "HUGGINGFACE_API_KEY"}},
	{Name: "nvidia", Label: "NVIDIA", BaseURL: "https://integrate.api.nvidia.com/v1", KeyEnv: []string{"NVIDIA_API_KEY"}},
	{Name: "sambanova", Label: "SambaNova", BaseURL: "https://api.sambanova.ai/v1", KeyEnv: []string{"SAMBANOVA_API_KEY"}},
	{Name: "novita", Label: "Novita", BaseURL: "https://api.novita.ai/v3/openai", KeyEnv: []string{"NOVITA_API_KEY"}},
	{Name: "hyperbolic", Label: "Hyperbolic", BaseURL: "https://api.hyperbolic.xyz/v1", KeyEnv: []string{"HYPERBOLIC_API_KEY"}},
	{Name: "mistral", Label: "Mistral", BaseURL: "https://api.mistral.ai/v1", KeyEnv: []string{"MISTRAL_API_KEY"}},
	{Name: "deepseek", Label: "DeepSeek", BaseURL: "https://api.deepseek.com/v1", KeyEnv: []string{"DEEPSEEK_API_KEY"}},
	{Name: "xai", Label: "xAI", BaseURL: "https://api.x.ai/v1", KeyEnv: []string{"XAI_API_KEY"}},
	{Name: "openai", Label: "OpenAI", BaseURL: "https://api.openai.com/v1", KeyEnv: []string{"OPENAI_API_KEY"}},
	{Name: AnthropicPreset, Label: "Anthropic", BaseURL: anthropicBaseURL, KeyEnv: []string{"ANTHROPIC_API_KEY"}, Model: "claude-sonnet-5-5"},
	{Name: "ollama", Label: "Ollama", BaseURL: "http://localhost:11434", Model: "llama3.1:8b", Local: true},
	{Name: "lmstudio", Label: "LM Studio", BaseURL: "http://localhost:1234/v1", Local: true},
	{Name: "llamacpp", Label: "llama.cpp", BaseURL: "http://localhost:8080/v1", Local: true},
	{Name: "vllm", Label: "vLLM", BaseURL: "http://localhost:8000/v1", Local: true},
}

// CustomPreset is used for a base URL that matches no preset.
const CustomPreset = "custom"

// LookupPreset returns the preset with the given name.
func LookupPreset(name string) (Preset, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, preset := range Presets {
		if preset.Name == name {
			return preset, true
		}
	}
	return Preset{}, false
}

// PresetForBaseURL infers a preset from a base URL's host, for configs that
// only name an endpoint.
func PresetForBaseURL(baseURL string) (Preset, bool) {
	parsed, err := url.Parse(normalizeBaseURL(baseURL, "https://localhost"))
	if err != nil {
		return Preset{}, false
	}
	host := strings.ToLower(parsed.Hostname())
	for _, preset := range Presets {
		if preset.Local {
			continue
		}
		presetURL, err := url.Parse(preset.BaseURL)
		if err == nil && strings.EqualFold(presetURL.Hostname(), host) {
			return preset, true
		}
	}
	return Preset{}, false
}

// KeyFromEnv returns the first non-empty API key among the preset's env vars.
func (p Preset) KeyFromEnv() string {
	for _, name := range p.KeyEnv {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			return value
		}
	}
	return ""
}

// DetectPreset returns the first hosted preset that has a key in the
// environment, so exporting e.g. GROQ_API_KEY is enough to use Groq.
func DetectPreset() (Preset, bool) {
	for _, preset := range Presets {
		if !preset.Local && preset.KeyFromEnv() != "" {
			return preset, true
		}
	}
	return Preset{}, false
}

// PresetNames lists preset names in display order.
func PresetNames() []string {
	names := make([]string, 0, len(Presets))
	for _, preset := range Presets {
		names = append(names, preset.Name)
	}
	return names
}
