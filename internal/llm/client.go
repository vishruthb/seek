package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Client streams chat completions from any OpenAI-compatible endpoint:
// hosted providers, Ollama's /v1 API, LM Studio, llama.cpp or vLLM.
type Client struct {
	provider   string
	label      string
	local      bool
	apiKey     string
	baseURL    string
	model      string
	httpClient *http.Client

	mu   sync.Mutex
	last Report
	// plainStream is set once the endpoint rejects stream_options, so later
	// requests leave it out.
	plainStream bool
}

type ClientConfig struct {
	Provider string
	Label    string
	BaseURL  string
	APIKey   string
	Model    string
	Local    bool
}

type chatRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
	Stream   bool      `json:"stream"`
	// StreamOptions asks for token counts in the last stream event.
	StreamOptions *streamOptions `json:"stream_options,omitempty"`
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type chatChunk struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			Reasoning        string `json:"reasoning"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"delta"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int64    `json:"prompt_tokens"`
		CompletionTokens int64    `json:"completion_tokens"`
		Cost             *float64 `json:"cost"`
	} `json:"usage"`
	Error json.RawMessage `json:"error"`
}

func NewClient(cfg ClientConfig) (*Client, error) {
	baseURL, parsed, err := validateBaseURL(cfg.BaseURL, "https://localhost", "base_url", true)
	if err != nil {
		return nil, err
	}
	provider := strings.TrimSpace(cfg.Provider)
	if provider == "" {
		provider = hostLabel(parsed.Hostname())
	}
	label := strings.TrimSpace(cfg.Label)
	if label == "" {
		label = provider
	}
	return &Client{
		provider:   provider,
		label:      label,
		local:      cfg.Local || isLocalEndpointHost(parsed.Hostname()),
		apiKey:     strings.TrimSpace(cfg.APIKey),
		baseURL:    baseURL,
		model:      strings.TrimSpace(cfg.Model),
		httpClient: newStreamingHTTPClient(),
	}, nil
}

// Name is provider/model, without repeating a provider prefix the model
// already carries (openrouter/free stays openrouter/free).
func (c *Client) Name() string {
	if c.model == "" {
		return c.provider
	}
	if strings.HasPrefix(c.model, c.provider+"/") {
		return c.model
	}
	return c.provider + "/" + c.model
}

func (c *Client) Provider() string { return c.provider }
func (c *Client) Model() string    { return c.model }

// Preconnect opens a connection to the endpoint so the first real request
// skips DNS, TCP and TLS setup. It sends no prompt and spends no tokens.
func (c *Client) Preconnect(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	// HEAD needs no auth and no body; any status warms the connection.
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, endpointURL(c.baseURL, "models"), nil)
	if err != nil {
		return
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return
	}
	_ = resp.Body.Close()
}

// ModelInfo describes one entry of the endpoint's /models list.
type ModelInfo struct {
	ID   string
	Free bool
	// Priced is set when the provider reports prices. InputPrice and
	// OutputPrice are US dollars per million tokens.
	Priced      bool
	InputPrice  float64
	OutputPrice float64
}

// PriceLabel is "free", the input and output prices, or "" when the provider
// reports none.
func (m ModelInfo) PriceLabel() string {
	switch {
	case m.Free:
		return "free"
	case m.Priced:
		return formatUSD(m.InputPrice) + " in, " + formatUSD(m.OutputPrice) + " out per 1M tokens"
	default:
		return ""
	}
}

func formatUSD(value float64) string {
	switch {
	case value >= 0.01:
		return "$" + strings.TrimSuffix(strconv.FormatFloat(value, 'f', 2, 64), ".00")
	case value > 0:
		return "$" + strconv.FormatFloat(value, 'g', 2, 64)
	default:
		return "$0"
	}
}

// perMillion converts a per-token price string to dollars per million tokens.
func perMillion(perToken string) (float64, bool) {
	value, err := strconv.ParseFloat(strings.TrimSpace(perToken), 64)
	if err != nil || value < 0 {
		return 0, false
	}
	return value * 1e6, true
}

// Models lists the endpoint's models: free ones first, then priced ones from
// cheapest, then the rest by id. Prices come from the provider's own list
// (OpenRouter reports them); nothing is guessed.
func (c *Client) Models(ctx context.Context) ([]ModelInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpointURL(c.baseURL, "models"), nil)
	if err != nil {
		return nil, err
	}
	c.authorize(req)
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, c.connectionError(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, readAPIError(resp, c.provider)
	}
	var payload struct {
		Data []struct {
			ID      string `json:"id"`
			Pricing *struct {
				Prompt     string `json:"prompt"`
				Completion string `json:"completion"`
			} `json:"pricing"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("decode %s models: %w", c.provider, err)
	}
	models := make([]ModelInfo, 0, len(payload.Data))
	for _, entry := range payload.Data {
		if strings.TrimSpace(entry.ID) == "" {
			continue
		}
		free := strings.HasSuffix(entry.ID, ":free") || entry.ID == "openrouter/free"
		if entry.Pricing != nil && isZeroPrice(entry.Pricing.Prompt) && isZeroPrice(entry.Pricing.Completion) {
			free = true
		}
		info := ModelInfo{ID: entry.ID, Free: free}
		if entry.Pricing != nil && !free {
			input, okIn := perMillion(entry.Pricing.Prompt)
			output, okOut := perMillion(entry.Pricing.Completion)
			if okIn && okOut {
				info.Priced, info.InputPrice, info.OutputPrice = true, input, output
			}
		}
		models = append(models, info)
	}
	sort.SliceStable(models, func(i, j int) bool {
		a, b := models[i], models[j]
		if a.Free != b.Free {
			return a.Free
		}
		if a.Priced != b.Priced {
			return a.Priced
		}
		if costA, costB := a.InputPrice+a.OutputPrice, b.InputPrice+b.OutputPrice; costA != costB {
			return costA < costB
		}
		return a.ID < b.ID
	})
	return models, nil
}

func isZeroPrice(value string) bool {
	f, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	return err == nil && f == 0
}

func (c *Client) StreamChat(ctx context.Context, messages []Message, onDelta StreamCallback) (string, error) {
	if c.apiKey == "" && !c.local {
		return "", fmt.Errorf("No API key set for %s. Add it under [keys] in the config or export %s.", c.label, c.keyHint())
	}
	if c.model == "" {
		return "", fmt.Errorf("No model set for %s. Run `seek --models` to list them, then pass --model or use /model.", c.label)
	}
	c.mu.Lock()
	withUsage := !c.plainStream
	c.mu.Unlock()
	resp, err := c.send(ctx, messages, withUsage)
	if err != nil {
		return "", err
	}
	// Most endpoints accept stream_options. One that rejects the request
	// outright gets it again without, and is remembered.
	if withUsage && (resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity) {
		first := readAPIError(resp, c.provider)
		resp.Body.Close()
		if resp, err = c.send(ctx, messages, false); err != nil {
			return "", err
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			resp.Body.Close()
			return "", first
		}
		c.mu.Lock()
		c.plainStream = true
		c.mu.Unlock()
	}
	defer resp.Body.Close()
	report := Report{Limits: ParseRateLimits(resp.Header)}
	defer func() {
		c.mu.Lock()
		c.last = report
		c.mu.Unlock()
	}()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", readAPIError(resp, c.provider)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var (
		full strings.Builder
		data []string
	)
	process := func() (bool, error) {
		if len(data) == 0 {
			return false, nil
		}
		payload := strings.Join(data, "\n")
		data = data[:0]
		if payload == "[DONE]" {
			return true, nil
		}
		var chunk chatChunk
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			return false, fmt.Errorf("%s sent an unreadable stream event: %w", c.provider, err)
		}
		if message := errorMessage(chunk.Error); message != "" {
			return false, &APIError{Provider: c.provider, Message: message}
		}
		if chunk.Usage != nil {
			report.HasUsage = true
			report.Usage = Usage{InputTokens: chunk.Usage.PromptTokens, OutputTokens: chunk.Usage.CompletionTokens}
			if chunk.Usage.Cost != nil {
				report.Usage.Cost, report.Usage.HasCost = *chunk.Usage.Cost, true
			}
		}
		for _, choice := range chunk.Choices {
			delta := Delta{
				Content:   choice.Delta.Content,
				Reasoning: choice.Delta.Reasoning + choice.Delta.ReasoningContent,
			}
			if delta.Content == "" && delta.Reasoning == "" {
				continue
			}
			full.WriteString(delta.Content)
			if onDelta != nil {
				onDelta(delta)
			}
		}
		return false, nil
	}

	for scanner.Scan() {
		line := scanner.Text()
		if strings.TrimSpace(line) == "" {
			done, err := process()
			if err != nil {
				return full.String(), err
			}
			if done {
				return full.String(), nil
			}
			continue
		}
		if value, ok := strings.CutPrefix(line, "data:"); ok {
			data = append(data, strings.TrimSpace(value))
		}
	}
	if err := scanner.Err(); err != nil {
		if ctx.Err() != nil {
			return full.String(), ctx.Err()
		}
		return full.String(), err
	}
	if _, err := process(); err != nil {
		return full.String(), err
	}
	return full.String(), nil
}

func (c *Client) send(ctx context.Context, messages []Message, withUsage bool) (*http.Response, error) {
	request := chatRequest{Model: c.model, Messages: messages, Stream: true}
	if withUsage {
		request.StreamOptions = &streamOptions{IncludeUsage: true}
	}
	body, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpointURL(c.baseURL, "chat/completions"), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	c.authorize(req)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, c.connectionError(ctx, err)
	}
	return resp, nil
}

// LastUsage is what the most recent answer reported.
func (c *Client) LastUsage() Report {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

// Account describes the account behind the key. Only OpenRouter has an
// endpoint for it; other providers return no facts.
func (c *Client) Account(ctx context.Context) ([]Fact, error) {
	if c.provider != "openrouter" {
		return nil, nil
	}
	var key struct {
		Data struct {
			IsFreeTier   bool     `json:"is_free_tier"`
			Usage        float64  `json:"usage"`
			UsageDaily   float64  `json:"usage_daily"`
			UsageMonthly float64  `json:"usage_monthly"`
			Limit        *float64 `json:"limit"`
			Remaining    *float64 `json:"limit_remaining"`
			ExpiresAt    string   `json:"expires_at"`
			FreeDaily    *struct {
				Limit     int64 `json:"limit"`
				Remaining int64 `json:"remaining"`
			} `json:"free_model_daily_requests"`
		} `json:"data"`
	}
	if err := c.getJSON(ctx, "key", &key); err != nil {
		return nil, err
	}
	data := key.Data
	var facts []Fact
	if data.FreeDaily != nil && data.FreeDaily.Limit > 0 {
		facts = append(facts, Fact{"Free model requests today", fmt.Sprintf("%d of %d left", data.FreeDaily.Remaining, data.FreeDaily.Limit)})
	}
	plan := "paid"
	if data.IsFreeTier {
		plan = "free tier"
	}
	facts = append(facts,
		Fact{"Plan", plan},
		Fact{"Spent", fmt.Sprintf("%s today, %s this month, %s in total", formatUSD(data.UsageDaily), formatUSD(data.UsageMonthly), formatUSD(data.Usage))},
	)
	var credits struct {
		Data struct {
			Total float64 `json:"total_credits"`
			Used  float64 `json:"total_usage"`
		} `json:"data"`
	}
	// Credits are a second call. If it fails the rest still shows.
	if err := c.getJSON(ctx, "credits", &credits); err == nil && credits.Data.Total > 0 {
		facts = append(facts, Fact{"Credits", fmt.Sprintf("%s left of %s", formatUSD(credits.Data.Total-credits.Data.Used), formatUSD(credits.Data.Total))})
	}
	if data.Limit != nil && *data.Limit > 0 && data.Remaining != nil {
		facts = append(facts, Fact{"Key spending limit", fmt.Sprintf("%s left of %s", formatUSD(*data.Remaining), formatUSD(*data.Limit))})
	}
	if at, err := time.Parse(time.RFC3339, data.ExpiresAt); err == nil {
		facts = append(facts, Fact{"Key expires", at.Local().Format("2 Jan 2006")})
	}
	return facts, nil
}

func (c *Client) getJSON(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpointURL(c.baseURL, path), nil)
	if err != nil {
		return err
	}
	c.authorize(req)
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return c.connectionError(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return readAPIError(resp, c.provider)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
}

func (c *Client) authorize(req *http.Request) {
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	if c.provider == "openrouter" {
		req.Header.Set("HTTP-Referer", "https://seekcli.vercel.app")
		req.Header.Set("X-Title", "seek")
	}
}

func (c *Client) keyHint() string {
	if preset, ok := LookupPreset(c.provider); ok && len(preset.KeyEnv) > 0 {
		return preset.KeyEnv[0]
	}
	return "SEEK_API_KEY"
}

func (c *Client) connectionError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if c.local && isConnectionError(err) {
		host := strings.TrimPrefix(strings.TrimPrefix(c.baseURL, "http://"), "https://")
		hint := ""
		if c.provider == "ollama" {
			hint = " (ollama serve)"
		}
		return fmt.Errorf("Cannot connect to %s at %s. Is it running?%s", c.label, host, hint)
	}
	return err
}

var versionSegmentRE = regexp.MustCompile(`^v\d+(?:(?:alpha|beta)\d*)?$`)

// endpointURL joins an API path onto a base URL. Bases that already carry a
// version segment anywhere in the path (/v1, /openai/v1, /v1beta/openai,
// /v3/openai) are used as is; bare hosts and legacy bases such as
// https://api.groq.com/openai get /v1.
func endpointURL(baseURL, path string) string {
	baseURL = strings.TrimRight(baseURL, "/")
	if parsed, err := url.Parse(baseURL); err == nil {
		for _, segment := range strings.Split(parsed.Path, "/") {
			if versionSegmentRE.MatchString(segment) {
				return baseURL + "/" + path
			}
		}
	}
	return baseURL + "/v1/" + path
}

func hostLabel(host string) string {
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	if preset, ok := PresetForBaseURL("https://" + host); ok {
		return preset.Name
	}
	if host == "" {
		return CustomPreset
	}
	return host
}

func normalizeBaseURL(rawURL, defaultURL string) string {
	value := strings.TrimSpace(rawURL)
	if value == "" {
		return defaultURL
	}
	if !strings.Contains(value, "://") {
		scheme := "http"
		if parsed, err := url.Parse(defaultURL); err == nil && parsed.Scheme != "" {
			scheme = parsed.Scheme
		}
		if host, _, _ := strings.Cut(value, "/"); isLocalEndpointHost(stripPort(host)) {
			scheme = "http"
		}
		value = scheme + "://" + value
	}
	return strings.TrimRight(value, "/")
}

func stripPort(hostport string) string {
	if host, _, err := net.SplitHostPort(hostport); err == nil {
		return host
	}
	return hostport
}

func isConnectionError(err error) bool {
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection refused") || strings.Contains(msg, "no such host")
}

func errorMessage(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var obj struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &obj) == nil && strings.TrimSpace(obj.Message) != "" {
		return strings.TrimSpace(obj.Message)
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return strings.TrimSpace(text)
	}
	return ""
}

func readAPIError(resp *http.Response, provider string) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	message := strings.TrimSpace(string(body))
	var payload struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
		Detail  json.RawMessage `json:"detail"`
	}
	if len(body) > 0 && json.Unmarshal(body, &payload) == nil {
		switch {
		case errorMessage(payload.Error) != "":
			message = errorMessage(payload.Error)
		case strings.TrimSpace(payload.Message) != "":
			message = strings.TrimSpace(payload.Message)
		case errorMessage(payload.Detail) != "":
			message = errorMessage(payload.Detail)
		}
	}
	if message == "" {
		message = fmt.Sprintf("%s returned HTTP %d", provider, resp.StatusCode)
	}
	apiErr := &APIError{Provider: provider, StatusCode: resp.StatusCode, Message: message}
	// OpenRouter says which host behind it failed, and whether the limit hit
	// is one all its users share.
	var routed struct {
		Error struct {
			Metadata struct {
				ProviderName string `json:"provider_name"`
				LimitSource  string `json:"limit_source"`
			} `json:"metadata"`
		} `json:"error"`
	}
	if len(body) > 0 && json.Unmarshal(body, &routed) == nil {
		apiErr.Upstream = strings.TrimSpace(routed.Error.Metadata.ProviderName)
		apiErr.SharedPool = strings.Contains(routed.Error.Metadata.LimitSource, "shared_pool")
	}
	if retryAfter := strings.TrimSpace(resp.Header.Get("Retry-After")); retryAfter != "" {
		if seconds, err := strconv.Atoi(retryAfter); err == nil {
			apiErr.RetryAfter = time.Duration(seconds) * time.Second
		}
	}
	return apiErr
}
