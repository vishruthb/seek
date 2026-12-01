package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

const (
	// AnthropicPreset is the one provider that does not speak the
	// OpenAI-compatible API. It uses Anthropic's Messages API through the
	// official SDK.
	AnthropicPreset = "anthropic"

	anthropicBaseURL = "https://api.anthropic.com"

	// Streaming has no HTTP timeout to stay under, so current models get room
	// for thinking plus a long answer.
	anthropicMaxTokens       = 64000
	anthropicLegacyMaxTokens = 16000
)

// AnthropicClient streams answers from Claude through the Messages API.
type AnthropicClient struct {
	label      string
	apiKey     string
	baseURL    string
	model      string
	httpClient *http.Client
	client     anthropic.Client

	mu   sync.Mutex
	last Report
}

// LastUsage is what the most recent answer reported: token counts from the
// stream and rate limits from the response headers.
func (c *AnthropicClient) LastUsage() Report {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

// NewAnthropicClient builds a client from cfg. With no key in cfg the SDK
// looks for credentials itself (ANTHROPIC_API_KEY, ANTHROPIC_AUTH_TOKEN or a
// profile from `ant auth login`).
func NewAnthropicClient(cfg ClientConfig) (*AnthropicClient, error) {
	baseURL, parsed, err := validateBaseURL(cfg.BaseURL, anthropicBaseURL, "base_url", true)
	if err != nil {
		return nil, err
	}
	httpClient := newStreamingHTTPClient()
	options := []option.RequestOption{option.WithHTTPClient(httpClient)}
	if key := strings.TrimSpace(cfg.APIKey); key != "" {
		options = append(options, option.WithAPIKey(key))
	}
	// The SDK adds /v1 itself, so a base URL written as
	// https://api.anthropic.com/v1 is reduced to the host. The URL is always
	// passed explicitly: seek's own config decides where a key is sent, not
	// an ANTHROPIC_BASE_URL left in the environment.
	if strings.EqualFold(parsed.Hostname(), "api.anthropic.com") {
		baseURL = anthropicBaseURL
	}
	options = append(options, option.WithBaseURL(baseURL))
	label := strings.TrimSpace(cfg.Label)
	if label == "" {
		label = "Anthropic"
	}
	return &AnthropicClient{
		label:      label,
		apiKey:     strings.TrimSpace(cfg.APIKey),
		baseURL:    baseURL,
		model:      strings.TrimSpace(cfg.Model),
		httpClient: httpClient,
		client:     anthropic.NewClient(options...),
	}, nil
}

func (c *AnthropicClient) Name() string {
	if c.model == "" {
		return AnthropicPreset
	}
	return AnthropicPreset + "/" + c.model
}

func (c *AnthropicClient) Provider() string { return AnthropicPreset }
func (c *AnthropicClient) Model() string    { return c.model }

// Preconnect opens a connection to the API so the first question skips DNS,
// TCP and TLS setup. It sends no prompt and spends no tokens.
func (c *AnthropicClient) Preconnect(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, c.baseURL+"/v1/models", nil)
	if err != nil {
		return
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return
	}
	_ = resp.Body.Close()
}

// Models lists Claude models, newest first, as the API returns them. The
// API reports no prices.
func (c *AnthropicClient) Models(ctx context.Context) ([]ModelInfo, error) {
	var models []ModelInfo
	pager := c.client.Models.ListAutoPaging(ctx, anthropic.ModelListParams{})
	for pager.Next() {
		if id := strings.TrimSpace(pager.Current().ID); id != "" {
			models = append(models, ModelInfo{ID: id})
		}
	}
	if err := pager.Err(); err != nil {
		return nil, c.apiError(ctx, err)
	}
	return models, nil
}

func (c *AnthropicClient) StreamChat(ctx context.Context, messages []Message, onDelta StreamCallback) (string, error) {
	if c.model == "" {
		return "", fmt.Errorf("No model set for %s. Run `seek --models` to list them, then pass --model or use /model.", c.label)
	}
	params := anthropic.BetaMessageNewParams{
		Model:     c.model,
		MaxTokens: anthropicLegacyMaxTokens,
	}
	for _, message := range messages {
		text := message.Content
		if strings.TrimSpace(text) == "" {
			continue
		}
		switch message.Role {
		case "system":
			params.System = append(params.System, anthropic.BetaTextBlockParam{Text: text})
		case "assistant":
			params.Messages = append(params.Messages, anthropic.BetaMessageParam{OfAssistant: &anthropic.BetaAssistantMessageParam{
				Content: []anthropic.BetaContentBlockParamUnion{anthropic.NewBetaTextBlock(text)},
			}})
		default:
			params.Messages = append(params.Messages, anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(text)))
		}
	}
	if adaptiveThinking(c.model) {
		// Summaries of the model's thinking feed seek's reasoning line; the
		// default would send empty thinking blocks. Low effort keeps a search
		// answer quick.
		params.MaxTokens = anthropicMaxTokens
		params.Thinking = anthropic.BetaThinkingConfigParamUnion{OfAdaptive: &anthropic.BetaThinkingConfigAdaptiveParam{
			Display: anthropic.BetaThinkingConfigAdaptiveDisplaySummarized,
		}}
		params.OutputConfig = anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffortLow}
	}
	if serverFallback(c.model) {
		// A request the safety classifiers decline is retried on the model
		// Anthropic recommends, inside the same call.
		params.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
		params.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
	}

	var (
		full     strings.Builder
		refused  bool
		reason   string
		report   Report
		response *http.Response
	)
	defer func() {
		if response != nil {
			report.Limits = ParseRateLimits(response.Header)
		}
		c.mu.Lock()
		c.last = report
		c.mu.Unlock()
	}()
	stream := c.client.Beta.Messages.NewStreaming(ctx, params, option.WithResponseInto(&response))
	defer stream.Close()
	for stream.Next() {
		switch event := stream.Current().AsAny().(type) {
		case anthropic.BetaRawMessageStartEvent:
			usage := event.Message.Usage
			report.HasUsage = true
			report.Usage.InputTokens = usage.InputTokens + usage.CacheCreationInputTokens + usage.CacheReadInputTokens
			report.Usage.OutputTokens = usage.OutputTokens
		case anthropic.BetaRawContentBlockDeltaEvent:
			var delta Delta
			switch part := event.Delta.AsAny().(type) {
			case anthropic.BetaTextDelta:
				delta.Content = part.Text
			case anthropic.BetaThinkingDelta:
				delta.Reasoning = part.Thinking
			}
			if delta.Content == "" && delta.Reasoning == "" {
				continue
			}
			full.WriteString(delta.Content)
			if onDelta != nil {
				onDelta(delta)
			}
		case anthropic.BetaRawMessageDeltaEvent:
			report.HasUsage = true
			report.Usage.OutputTokens = event.Usage.OutputTokens
			if event.Delta.StopReason == anthropic.BetaStopReasonRefusal {
				refused = true
				reason = strings.TrimSpace(event.Delta.StopDetails.Explanation)
			}
		}
	}
	if err := stream.Err(); err != nil {
		var apiErr *anthropic.Error
		if response == nil && errors.As(err, &apiErr) {
			response = apiErr.Response
		}
		return full.String(), c.apiError(ctx, err)
	}
	if refused {
		message := "Claude declined this request."
		if reason != "" {
			message += " " + reason
		}
		return full.String(), &APIError{Provider: AnthropicPreset, Message: message}
	}
	return full.String(), nil
}

// apiError turns an SDK error into seek's APIError so the usual hints for a
// bad key, an unknown model or a rate limit apply.
func (c *AnthropicClient) apiError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var apiErr *anthropic.Error
	if !errors.As(err, &apiErr) {
		// The SDK's own report lists every credential source it tried. Its
		// error type is internal, so the message is the only handle.
		if strings.Contains(err.Error(), "no Anthropic credentials found") {
			return fmt.Errorf("No API key set for %s. Add it under [keys] in the config or export ANTHROPIC_API_KEY.", c.label)
		}
		return err
	}
	message := strings.TrimSpace(apiErr.Message)
	if message == "" {
		message = fmt.Sprintf("%s returned HTTP %d", c.label, apiErr.StatusCode)
	}
	out := &APIError{Provider: AnthropicPreset, StatusCode: apiErr.StatusCode, Message: message}
	if apiErr.Response != nil {
		if seconds, convErr := strconv.Atoi(strings.TrimSpace(apiErr.Response.Header.Get("Retry-After"))); convErr == nil {
			out.RetryAfter = time.Duration(seconds) * time.Second
		}
	}
	return out
}

// modelFamily reports whether model is one of the given Claude families,
// written as id prefixes such as "claude-opus-5".
func modelFamily(model string, prefixes ...string) bool {
	model = strings.ToLower(strings.TrimSpace(model))
	for _, prefix := range prefixes {
		if model == prefix || strings.HasPrefix(model, prefix+"-") {
			return true
		}
	}
	return false
}

// adaptiveThinking reports whether model takes thinking {type: "adaptive"}
// and output_config.effort. Older models reject both.
func adaptiveThinking(model string) bool {
	return modelFamily(model,
		"claude-fable-5", "claude-mythos-5",
		"claude-opus-5", "claude-opus-4-8", "claude-opus-4-7", "claude-opus-4-6",
		"claude-sonnet-5", "claude-sonnet-4-6",
		"claude-haiku-5-5",
	)
}

// serverFallback reports whether model supports the server-side refusal
// fallback. Claude Haiku 5.5 and earlier generations have none.
func serverFallback(model string) bool {
	return modelFamily(model, "claude-fable-5", "claude-mythos-5", "claude-opus-5", "claude-sonnet-5-5")
}
