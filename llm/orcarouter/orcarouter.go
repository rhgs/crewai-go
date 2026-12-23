// Package orcarouter implements crewai.LLM for OrcaRouter, an
// OpenAI-compatible AI gateway (https://www.orcarouter.ai).
//
// OrcaRouter exposes 200+ models behind one key and one base URL. Model ids
// use the vendor/model form (e.g. "anthropic/claude-opus-4.8"); AutoModel
// lets the gateway pick a model per request.
//
//	llm := orcarouter.NewAuto() // uses ORCAROUTER_API_KEY
//
// The client reuses llm/openai, so tool calling, streaming and web search keep
// the same wire behavior as any OpenAI-compatible endpoint.
package orcarouter

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/openai"
)

const (
	// DefaultBaseURL is the OpenAI-compatible OrcaRouter endpoint.
	DefaultBaseURL = "https://api.orcarouter.ai/v1"

	// AutoModel lets OrcaRouter pick a model per request.
	AutoModel = "orcarouter/auto"

	// apiKeyEnv is the environment variable read by New when no key is passed.
	apiKeyEnv = "ORCAROUTER_API_KEY"

	// sessionHeader keeps a conversation on the same model and prompt cache.
	sessionHeader = "X-OrcaRouter-Session-Id"

	// maxFallbackModels mirrors the gateway limit for fallback chains.
	maxFallbackModels = 5
)

// Client is an OrcaRouter LLM. It wraps an OpenAI-compatible client.
type Client struct {
	inner  *openai.Client
	apiKey string
}

// Option configures the Client.
type Option func(*config)

type config struct {
	apiKey    string
	baseURL   string
	sessionID string
	headers   map[string]string
	fallbacks []string
	extra     []openai.Option
}

// WithAPIKey sets the API key explicitly. Keys start with "sk-orca-".
func WithAPIKey(key string) Option { return func(c *config) { c.apiKey = key } }

// WithBaseURL overrides the endpoint (useful for proxies or tests).
func WithBaseURL(url string) Option { return func(c *config) { c.baseURL = url } }

// WithTemperature adjusts the sampling temperature.
func WithTemperature(t float64) Option {
	return func(c *config) { c.extra = append(c.extra, openai.WithTemperature(t)) }
}

// WithStreamUsage controls whether CallStream asks for token usage
// (stream_options.include_usage, default true). See openai.WithStreamUsage.
func WithStreamUsage(enabled bool) Option {
	return func(c *config) { c.extra = append(c.extra, openai.WithStreamUsage(enabled)) }
}

// WithHTTPClient injects a custom *http.Client (timeouts, proxy, etc.).
func WithHTTPClient(h *http.Client) Option {
	return func(c *config) { c.extra = append(c.extra, openai.WithHTTPClient(h)) }
}

// WithHeaders merges static HTTP headers sent with every request. Keys are
// canonicalized (http.CanonicalHeaderKey), so WithSessionID always wins over
// any casing of X-OrcaRouter-Session-Id passed here.
func WithHeaders(headers map[string]string) Option {
	return func(c *config) {
		if c.headers == nil {
			c.headers = make(map[string]string, len(headers))
		}
		for k, v := range headers {
			c.headers[http.CanonicalHeaderKey(k)] = v
		}
	}
}

// WithSessionID sends X-OrcaRouter-Session-Id so OrcaRouter keeps a
// conversation on the same model and prompt cache across turns.
func WithSessionID(id string) Option { return func(c *config) { c.sessionID = id } }

// WithFallbackModels configures an ordered fallback chain: if the primary
// model fails upstream, OrcaRouter tries each entry in order. The gateway
// accepts at most 5 models; extras are truncated. Empty entries are ignored.
func WithFallbackModels(models ...string) Option {
	return func(c *config) { c.fallbacks = append([]string(nil), models...) }
}

// New creates a client for a vendor/model id (e.g. "anthropic/claude-opus-4.8").
// If no key is passed, ORCAROUTER_API_KEY is used.
func New(model string, opts ...Option) *Client {
	cfg := &config{
		apiKey:  os.Getenv(apiKeyEnv),
		baseURL: DefaultBaseURL,
	}
	for _, o := range opts {
		o(cfg)
	}
	return build(model, cfg)
}

// NewAuto creates a client using orcarouter/auto, which lets OrcaRouter pick a
// model per request.
func NewAuto(opts ...Option) *Client { return New(AutoModel, opts...) }

func build(model string, cfg *config) *Client {
	headers := make(map[string]string, len(cfg.headers)+1)
	for k, v := range cfg.headers {
		headers[k] = v
	}
	if cfg.sessionID != "" {
		// Canonical key: must collide with any casing from WithHeaders so the
		// session ID wins deterministically.
		headers[http.CanonicalHeaderKey(sessionHeader)] = cfg.sessionID
	}

	oopts := []openai.Option{
		openai.WithProviderName("orcarouter"),
		openai.WithBaseURL(cfg.baseURL),
		openai.WithAPIKey(cfg.apiKey),
	}
	if len(headers) > 0 {
		oopts = append(oopts, openai.WithHeaders(headers))
	}

	chain := make([]string, 0, len(cfg.fallbacks))
	for _, m := range cfg.fallbacks {
		if m = strings.TrimSpace(m); m != "" {
			chain = append(chain, m)
		}
	}
	if len(chain) > maxFallbackModels {
		chain = chain[:maxFallbackModels]
	}
	if len(chain) > 0 {
		// OrcaRouter expects the chain under a top-level "extra_body" object
		// (see the OpenAPI OrcaExtraBody schema), not flattened at the root.
		oopts = append(oopts, openai.WithExtraBody(map[string]any{
			"extra_body": map[string]any{
				"models": chain,
				"route":  "fallback",
			},
		}))
	}

	oopts = append(oopts, cfg.extra...)
	return &Client{inner: openai.New(model, oopts...), apiKey: cfg.apiKey}
}

// creds reports a missing API key before any network call, with a message that
// names the OrcaRouter variable (the inner client would mention OPENAI_API_KEY).
func (c *Client) creds() error {
	if c.apiKey == "" {
		return fmt.Errorf("orcarouter: missing credentials (set %s or use WithAPIKey)", apiKeyEnv)
	}
	return nil
}

// Call implements crewai.LLM.
func (c *Client) Call(ctx context.Context, messages []crewai.Message) (string, error) {
	if err := c.creds(); err != nil {
		return "", err
	}
	return c.inner.Call(ctx, messages)
}

// CallWithTools implements crewai.ToolCallingLLM by delegating to the
// underlying OpenAI-compatible client. OrcaRouter supports the same tool
// calling wire format as OpenAI.
func (c *Client) CallWithTools(ctx context.Context, messages []crewai.Message, tools []crewai.ToolSpec) (*crewai.ToolCallResponse, error) {
	if err := c.creds(); err != nil {
		return nil, err
	}
	return c.inner.CallWithTools(ctx, messages, tools)
}

// CallStream implements crewai.StreamingLLM by delegating to the underlying
// OpenAI-compatible client. The channel is never nil.
func (c *Client) CallStream(ctx context.Context, messages []crewai.Message) <-chan crewai.StreamChunk {
	if err := c.creds(); err != nil {
		ch := make(chan crewai.StreamChunk, 1)
		ch <- crewai.StreamChunk{Err: err}
		close(ch)
		return ch
	}
	return c.inner.CallStream(ctx, messages)
}

// WebSearch implements crewai.WebSearcher by delegating to the underlying
// OpenAI-compatible client. It uses web_search_options, so the configured
// model must support web search.
func (c *Client) WebSearch(ctx context.Context, query string, max int) ([]crewai.SearchHit, error) {
	if err := c.creds(); err != nil {
		return nil, err
	}
	return c.inner.WebSearch(ctx, query, max)
}

// Model implements crewai.LLM.
func (c *Client) Model() string { return c.inner.Model() }

// Compile-time checks.
var (
	_ crewai.LLM            = (*Client)(nil)
	_ crewai.ToolCallingLLM = (*Client)(nil)
	_ crewai.StreamingLLM   = (*Client)(nil)
	_ crewai.WebSearcher    = (*Client)(nil)
)
