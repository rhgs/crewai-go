// Package openai implements crewai.LLM for the OpenAI Chat Completions API and
// any compatible endpoint (Azure OpenAI, Groq, Together, Ollama, LM Studio,
// etc.), using only the standard library.
package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/internal/providererr"
)

const defaultBaseURL = "https://api.openai.com/v1"

// TokenSource provides a dynamic Bearer token (e.g. a renewable OAuth access
// token). When set, it takes precedence over the static key.
type TokenSource interface {
	// Token returns a valid access token, renewing it if necessary.
	Token(ctx context.Context) (string, error)
}

// Client talks to an OpenAI-compatible endpoint.
type Client struct {
	apiKey      string
	tokenSource TokenSource
	model       string
	baseURL     string
	temperature float64
	httpClient  *http.Client
	headers     map[string]string
	extraBody   map[string]any
	// noStreamUsage disables stream_options.include_usage (D-U7).
	noStreamUsage bool
	// provider is crewai.ProviderError.Provider for this client's errors.
	provider string
}

// Option configures the Client.
type Option func(*Client)

// WithBaseURL sets an alternative base URL (e.g. "http://localhost:11434/v1"
// for Ollama). Do not include a trailing slash.
func WithBaseURL(url string) Option { return func(c *Client) { c.baseURL = url } }

// WithProviderName sets the Provider field of the *crewai.ProviderError
// values this client returns (default "openai"), for OpenAI-compatible
// endpoints such as Groq, Azure or a gateway. The error text is unchanged.
func WithProviderName(name string) Option {
	return func(c *Client) {
		if name != "" {
			c.provider = name
		}
	}
}

// WithStreamUsage controls whether CallStream asks for token usage with
// stream_options: {"include_usage": true} (default true, D-U7). Turn it off
// for OpenAI-compatible gateways that reject stream_options; streamed calls
// then report no usage.
func WithStreamUsage(enabled bool) Option {
	return func(c *Client) { c.noStreamUsage = !enabled }
}

// WithTemperature adjusts the sampling temperature.
func WithTemperature(t float64) Option { return func(c *Client) { c.temperature = t } }

// WithHTTPClient injects a custom *http.Client (timeouts, proxy, etc.).
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.httpClient = h } }

// WithAPIKey sets the API key explicitly.
func WithAPIKey(key string) Option { return func(c *Client) { c.apiKey = key } }

// WithTokenSource uses a dynamic Bearer token (e.g. OAuth) instead of a static
// API key. Useful for subscription/OAuth authentication.
func WithTokenSource(ts TokenSource) Option { return func(c *Client) { c.tokenSource = ts } }

// WithHeader sets a static HTTP header sent with every request. Gateway
// specific headers (e.g. OrcaRouter's X-OrcaRouter-Session-Id) go here.
// Authorization and Content-Type cannot be overridden. Keys are stored in
// canonical form (http.CanonicalHeaderKey), so "x-foo" and "X-Foo" are the
// same header and the later call wins deterministically.
func WithHeader(key, value string) Option {
	return func(c *Client) {
		if c.headers == nil {
			c.headers = make(map[string]string, 1)
		}
		c.headers[http.CanonicalHeaderKey(key)] = value
	}
}

// WithHeaders merges static HTTP headers sent with every request. It can be
// combined with WithHeader; later calls win for duplicate keys, compared
// case-insensitively (keys are canonicalized as in WithHeader).
func WithHeaders(headers map[string]string) Option {
	return func(c *Client) {
		if c.headers == nil {
			c.headers = make(map[string]string, len(headers))
		}
		for k, v := range headers {
			c.headers[http.CanonicalHeaderKey(k)] = v
		}
	}
}

// WithExtraBody merges gateway-specific fields into the JSON request body.
// Core protocol keys (model, messages, temperature, tools, stream, and their
// variants) are reserved and silently ignored in extras. Use it for
// extensions such as OrcaRouter's nested "extra_body" fallback chain.
func WithExtraBody(fields map[string]any) Option {
	return func(c *Client) {
		if c.extraBody == nil {
			c.extraBody = make(map[string]any, len(fields))
		}
		for k, v := range fields {
			c.extraBody[k] = v
		}
	}
}

// New creates a client for the given model. If no key is passed via WithAPIKey,
// the OPENAI_API_KEY environment variable is used.
func New(model string, opts ...Option) *Client {
	c := &Client{
		apiKey:      os.Getenv("OPENAI_API_KEY"),
		model:       model,
		baseURL:     defaultBaseURL,
		temperature: 0.7,
		httpClient:  &http.Client{Timeout: 120 * time.Second},
		provider:    "openai",
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// Model implements crewai.LLM.
func (c *Client) Model() string { return c.model }

type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
	Usage *wireUsage `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

// authToken resolves the auth token (dynamic OAuth takes precedence over the
// static key).
func (c *Client) authToken(ctx context.Context) (string, error) {
	if c.tokenSource != nil {
		return c.tokenSource.Token(ctx)
	}
	if c.apiKey == "" {
		return "", fmt.Errorf("openai: missing credentials (set OPENAI_API_KEY, use WithAPIKey or WithTokenSource)")
	}
	return c.apiKey, nil
}

// applyHeaders copies the client's static headers onto req. Content-Type and
// Authorization are owned by the client (protocol and credentials) and cannot
// be overridden. Callers that need other protocol headers (e.g. the SSE
// Accept in CallStream) set them after applyHeaders so they win.
func (c *Client) applyHeaders(req *http.Request) {
	for k, v := range c.headers {
		if strings.EqualFold(k, "Content-Type") || strings.EqualFold(k, "Authorization") {
			continue
		}
		req.Header.Set(k, v)
	}
}

// reservedBodyKeys lists protocol fields owned by the typed request structs.
// They cannot be replaced through WithExtraBody.
var reservedBodyKeys = map[string]struct{}{
	"model": {}, "messages": {}, "temperature": {}, "tools": {},
	"tool_choice": {}, "stream": {}, "stream_options": {},
	"max_tokens": {}, "max_completion_tokens": {}, "response_format": {},
	"web_search_options": {}, "system": {}, "input": {},
}

// encodeRequest marshals payload and merges the client's extra body fields.
// It is a no-op fast path when no extras are configured.
func (c *Client) encodeRequest(payload any) ([]byte, error) {
	if len(c.extraBody) == 0 {
		return json.Marshal(payload)
	}
	buf, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	// UseNumber keeps numbers as json.Number so the re-encode is lossless
	// (no float64 rounding of large integers in tool schemas or extras).
	var body map[string]any
	dec := json.NewDecoder(bytes.NewReader(buf))
	dec.UseNumber()
	if err := dec.Decode(&body); err != nil {
		return nil, err
	}
	for k, v := range c.extraBody {
		if _, reserved := reservedBodyKeys[k]; reserved {
			continue
		}
		body[k] = v
	}
	return json.Marshal(body)
}

// Call implements crewai.LLM.
func (c *Client) Call(ctx context.Context, messages []crewai.Message) (string, error) {
	token, err := c.authToken(ctx)
	if err != nil {
		return "", err
	}

	reqBody := chatRequest{
		Model:       c.model,
		Temperature: c.temperature,
		Messages:    make([]chatMessage, len(messages)),
	}
	for i, m := range messages {
		reqBody.Messages[i] = chatMessage{Role: string(m.Role), Content: m.Content}
	}

	buf, err := c.encodeRequest(reqBody)
	if err != nil {
		return "", fmt.Errorf("openai: encoding request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(buf))
	if err != nil {
		return "", fmt.Errorf("openai: creating request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	c.applyHeaders(req)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", providererr.Wrap(c.provider, c.model, nil, fmt.Errorf("openai: sending request: %w", err))
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, crewai.MaxProviderResponseBytes))
	if err != nil {
		return "", providererr.Wrap(c.provider, c.model, resp, fmt.Errorf("openai: reading response: %w", err))
	}

	var parsed chatResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		return "", providererr.Wrap(c.provider, c.model, resp, fmt.Errorf("openai: decoding response (status %d): %w", resp.StatusCode, err))
	}
	crewai.ReportUsage(ctx, parsed.Usage.toUsage())
	if parsed.Error != nil {
		return "", providererr.API(c.provider, c.model, resp, parsed.Error.Type, parsed.Error.Message, fmt.Errorf("openai: API error: %s", parsed.Error.Message))
	}
	if resp.StatusCode != http.StatusOK {
		// Do not echo the body: providers may include request headers or
		// partial credentials in error payloads.
		return "", providererr.Wrap(c.provider, c.model, resp, fmt.Errorf("openai: unexpected status %d", resp.StatusCode))
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("openai: response with no choices")
	}
	return parsed.Choices[0].Message.Content, nil
}

// openAIToolCall matches the OpenAI wire format where arguments is a string.
type openAIToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// openAIChatRequestWithTools extends chatRequest with tools.
type openAIChatRequestWithTools struct {
	Model       string            `json:"model"`
	Messages    []openAIChatMsg   `json:"messages"`
	Temperature float64           `json:"temperature"`
	Tools       []crewai.ToolSpec `json:"tools,omitempty"`
}

// openAIChatMsg extends chatMessage with tool_calls and tool_call_id.
// OpenAI's Chat Completions API requires tool results to carry
// tool_call_id (matching the id of the preceding tool_calls entry).
// tool_name is NOT a recognised field and must not be sent.
type openAIChatMsg struct {
	Role       string           `json:"role"`
	Content    string           `json:"content"`
	ToolCalls  []openAIToolCall `json:"tool_calls,omitempty"`
	ToolCallID string           `json:"tool_call_id,omitempty"`
}

// openAIChatResponseWithTools extends chatResponse with tool_calls.
type openAIChatResponseWithTools struct {
	Choices []struct {
		Message struct {
			Role      string           `json:"role"`
			Content   string           `json:"content"`
			ToolCalls []openAIToolCall `json:"tool_calls"`
		} `json:"message"`
	} `json:"choices"`
	Usage *wireUsage `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

// CallWithTools implements crewai.ToolCallingLLM.
func (c *Client) CallWithTools(ctx context.Context, messages []crewai.Message, tools []crewai.ToolSpec) (*crewai.ToolCallResponse, error) {
	token, err := c.authToken(ctx)
	if err != nil {
		return nil, err
	}

	reqBody := openAIChatRequestWithTools{
		Model:       c.model,
		Temperature: c.temperature,
		Tools:       tools,
		Messages:    make([]openAIChatMsg, len(messages)),
	}
	for i, m := range messages {
		reqBody.Messages[i] = openAIChatMsg{
			Role:       string(m.Role),
			Content:    m.Content,
			ToolCalls:  nil, // openAIToolCall uses string args; set below
			ToolCallID: m.ToolCallID,
		}
		// Convert crewai.ToolCall (json.RawMessage args) to openAIToolCall (string args).
		if len(m.ToolCalls) > 0 {
			otcs := make([]openAIToolCall, len(m.ToolCalls))
			for j, tc := range m.ToolCalls {
				otcs[j] = openAIToolCall{
					ID:   tc.ID,
					Type: "function",
				}
				otcs[j].Function.Name = tc.Function.Name
				otcs[j].Function.Arguments = string(tc.Function.Arguments)
			}
			reqBody.Messages[i].ToolCalls = otcs
		}
	}

	buf, err := c.encodeRequest(reqBody)
	if err != nil {
		return nil, fmt.Errorf("openai: encoding request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(buf))
	if err != nil {
		return nil, fmt.Errorf("openai: creating request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	c.applyHeaders(req)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, providererr.Wrap(c.provider, c.model, nil, fmt.Errorf("openai: sending request: %w", err))
	}
	defer resp.Body.Close()

	body := io.LimitReader(resp.Body, crewai.MaxProviderResponseBytes)
	data, err := io.ReadAll(body)
	if err != nil {
		return nil, providererr.Wrap(c.provider, c.model, resp, fmt.Errorf("openai: reading response: %w", err))
	}

	var parsed openAIChatResponseWithTools
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, providererr.Wrap(c.provider, c.model, resp, fmt.Errorf("openai: decoding response (status %d): %w", resp.StatusCode, err))
	}
	crewai.ReportUsage(ctx, parsed.Usage.toUsage())
	if parsed.Error != nil {
		return nil, providererr.API(c.provider, c.model, resp, parsed.Error.Type, parsed.Error.Message, fmt.Errorf("openai: API error: %s", parsed.Error.Message))
	}
	if resp.StatusCode != http.StatusOK {
		return nil, providererr.Wrap(c.provider, c.model, resp, fmt.Errorf("openai: unexpected status %d", resp.StatusCode))
	}
	if len(parsed.Choices) == 0 {
		return &crewai.ToolCallResponse{}, nil
	}

	choice := parsed.Choices[0]
	result := &crewai.ToolCallResponse{
		Content: choice.Message.Content,
	}

	// Normalize OpenAI string arguments to json.RawMessage.
	for _, otc := range choice.Message.ToolCalls {
		var args json.RawMessage
		if err := json.Unmarshal([]byte(otc.Function.Arguments), &args); err != nil {
			// Best-effort: keep raw bytes if not valid JSON.
			args = json.RawMessage(otc.Function.Arguments)
		}
		result.ToolCalls = append(result.ToolCalls, crewai.ToolCall{
			ID: otc.ID,
			Function: crewai.ToolCallFunction{
				Name:      otc.Function.Name,
				Arguments: args,
			},
		})
	}

	return result, nil
}

// webSearchUserLocationApproximate holds the approximate location for
// local search results.
type webSearchUserLocationApproximate struct {
	Country string `json:"country,omitempty"`
	City    string `json:"city,omitempty"`
	Region  string `json:"region,omitempty"`
}

// webSearchUserLocation provides user location to improve local search.
type webSearchUserLocation struct {
	Type        string                           `json:"type"` // "approximate"
	Approximate webSearchUserLocationApproximate `json:"approximate"`
}

// webSearchOptions is the value of the web_search_options field.
// Can optionally include user_location. Note: search_context_size is
// NOT supported in Chat Completions (it is a Responses API feature only).
type webSearchOptions struct {
	UserLocation *webSearchUserLocation `json:"user_location,omitempty"`
}

// webSearchChatRequest is the body for a chat completion with web search.
// OpenAI uses the web_search_options field (NOT tools) to enable web search
// in the Chat Completions API. This requires a search-capable model such as
// gpt-4o-search-preview or gpt-5-search-api.
type webSearchChatRequest struct {
	Model            string            `json:"model"`
	Messages         []chatMessage     `json:"messages"`
	WebSearchOptions *webSearchOptions `json:"web_search_options,omitempty"`
	Temperature      float64           `json:"temperature"`
}

// webSearchAnnotationURLCitation holds the URL citation metadata.
type webSearchAnnotationURLCitation struct {
	URL        string `json:"url"`
	Title      string `json:"title"`
	StartIndex int    `json:"start_index"`
	EndIndex   int    `json:"end_index"`
}

// webSearchAnnotation is a single annotation on the response message.
// OpenAI Chat Completions uses a NESTED format:
// {"type": "url_citation", "url_citation": {"url": "...", "title": "...", ...}}
type webSearchAnnotation struct {
	Type        string                         `json:"type"` // always "url_citation"
	URLCitation webSearchAnnotationURLCitation `json:"url_citation"`
}

// webSearchChatResponse captures the response when web_search_options is used.
type webSearchChatResponse struct {
	Choices []struct {
		Message struct {
			Content     string                `json:"content"`
			Annotations []webSearchAnnotation `json:"annotations"`
		} `json:"message"`
	} `json:"choices"`
	Usage *wireUsage `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

// WebSearch implements crewai.WebSearcher.
//
// OpenAI does not have a standalone search API. The Chat Completions API
// supports web search via the web_search_options field, which requires a
// search-capable model (gpt-4o-search-preview, gpt-5-search-api, etc).
//
// This method sends the query as a user message with web_search_options
// enabled. The model searches the web and returns results as annotations
// (url_citation blocks with title and URL). We extract the annotations
// and use the message content as the combined snippet.
//
// IMPORTANT: This method uses c.model as-is. The caller must configure
// the client with a search-capable model (e.g. "gpt-4o-search-preview").
// If the configured model does not support web search, the API returns
// an error.
//
// Note: this consumes tokens (the model is involved), unlike Ollama's
// pure search endpoint. For high-volume search, consider using the
// WebSearchTool with a Brave or Google provider instead.
func (c *Client) WebSearch(ctx context.Context, query string, max int) ([]crewai.SearchHit, error) {
	token, err := c.authToken(ctx)
	if err != nil {
		return nil, err
	}

	if max <= 0 || max > 10 {
		max = 5
	}

	reqBody := webSearchChatRequest{
		Model: c.model,
		Messages: []chatMessage{
			{
				Role: "user",
				// Ask the model to return up to max results so we can
				// clamp the annotations we extract.
				Content: fmt.Sprintf("Search the web for: %s. Return the top %d results.", query, max),
			},
		},
		WebSearchOptions: &webSearchOptions{},
		Temperature:      c.temperature,
	}

	buf, err := c.encodeRequest(reqBody)
	if err != nil {
		return nil, fmt.Errorf("openai: encoding web search request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(buf))
	if err != nil {
		return nil, fmt.Errorf("openai: creating web search request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	c.applyHeaders(req)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, providererr.Wrap(c.provider, c.model, nil, fmt.Errorf("openai: sending web search request: %w", err))
	}
	defer resp.Body.Close()

	body := io.LimitReader(resp.Body, crewai.MaxProviderResponseBytes)
	data, err := io.ReadAll(body)
	if err != nil {
		return nil, providererr.Wrap(c.provider, c.model, resp, fmt.Errorf("openai: reading web search response: %w", err))
	}

	var parsed webSearchChatResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, providererr.Wrap(c.provider, c.model, resp, fmt.Errorf("openai: decoding web search response: %w", err))
	}
	crewai.ReportUsage(ctx, parsed.Usage.toUsage())
	if parsed.Error != nil {
		return nil, providererr.API(c.provider, c.model, resp, parsed.Error.Type, parsed.Error.Message, fmt.Errorf("openai: API error: %s", parsed.Error.Message))
	}
	if resp.StatusCode != http.StatusOK {
		return nil, providererr.Wrap(c.provider, c.model, resp, fmt.Errorf("openai: web search HTTP %d", resp.StatusCode))
	}

	if len(parsed.Choices) == 0 {
		return nil, nil
	}

	choice := parsed.Choices[0]

	// Extract hits from annotations (url_citation blocks).
	// Each annotation has type "url_citation" and a nested
	// url_citation object with url, title, start_index, end_index.
	var hits []crewai.SearchHit
	for _, ann := range choice.Message.Annotations {
		if ann.Type == "url_citation" && ann.URLCitation.URL != "" {
			hits = append(hits, crewai.SearchHit{
				Title:   ann.URLCitation.Title,
				URL:     ann.URLCitation.URL,
				Content: choice.Message.Content,
			})
		}
	}

	// If no annotations, try to use content as a single result.
	if len(hits) == 0 && choice.Message.Content != "" {
		hits = []crewai.SearchHit{{
			Title:   query,
			URL:     "",
			Content: choice.Message.Content,
		}}
	}

	// Clamp to max.
	if len(hits) > max {
		hits = hits[:max]
	}

	return hits, nil
}

// Compile-time check.
var _ crewai.WebSearcher = (*Client)(nil)

// Compile-time check.
var _ crewai.ToolCallingLLM = (*Client)(nil)
