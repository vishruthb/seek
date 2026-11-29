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
}

type chatChunk struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			Reasoning        string `json:"reasoning"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"delta"`
	} `json:"choices"`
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
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpointURL(c.baseURL, "models"), nil)
	if err != nil {
		return
	}
	c.authorize(req)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
}

// ModelInfo describes one entry of the endpoint's /models list.
type ModelInfo struct {
	ID   string
	Free bool
}

// Models lists the endpoint's models. Free is set when the provider reports
// zero prompt and completion prices (OpenRouter does).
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
		models = append(models, ModelInfo{ID: entry.ID, Free: free})
	}
	sort.SliceStable(models, func(i, j int) bool {
		if models[i].Free != models[j].Free {
			return models[i].Free
		}
		return models[i].ID < models[j].ID
	})
	return models, nil
}

func isZeroPrice(value string) bool {
	f, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	return err == nil && f == 0
}

func (c *Client) StreamChat(ctx context.Context, messages []Message, onDelta StreamCallback) (string, error) {
	if c.apiKey == "" && !c.local {
		return "", fmt.Errorf("No API key set for %s. Set api_key in the config or export %s.", c.label, c.keyHint())
	}
	if c.model == "" {
		return "", fmt.Errorf("No model set for %s. Run `seek --models` to list them, then pass --model or use /model.", c.label)
	}
	body, err := json.Marshal(chatRequest{Model: c.model, Messages: messages, Stream: true})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpointURL(c.baseURL, "chat/completions"), bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	c.authorize(req)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", c.connectionError(ctx, err)
	}
	defer resp.Body.Close()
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
	if retryAfter := strings.TrimSpace(resp.Header.Get("Retry-After")); retryAfter != "" {
		if seconds, err := strconv.Atoi(retryAfter); err == nil {
			apiErr.RetryAfter = time.Duration(seconds) * time.Second
		}
	}
	return apiErr
}
