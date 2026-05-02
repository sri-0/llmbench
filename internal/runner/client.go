package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
	"github.com/openai/openai-go/shared"
)

// Client wraps the official openai-go client, configured to talk to any
// OpenAI-compatible endpoint (OpenRouter, vLLM, llama.cpp server, etc.).
type Client struct {
	inner openai.Client
}

func NewClient(baseURL, apiKey string, timeout time.Duration) *Client {
	httpClient := &http.Client{Timeout: timeout}

	opts := []option.RequestOption{
		option.WithBaseURL(strings.TrimRight(baseURL, "/")),
		option.WithHTTPClient(httpClient),
		option.WithHeader("HTTP-Referer", "https://github.com/sri/llmbench"),
		option.WithHeader("X-Title", "llmbench"),
	}
	if apiKey != "" {
		opts = append(opts, option.WithAPIKey(apiKey))
	}

	return &Client{inner: openai.NewClient(opts...)}
}

// ChatRequest is the high-level request for a single completion.
type ChatRequest struct {
	ModelID     string
	System      string
	Prompt      string
	Temperature *float64
	MaxTokens   int
	// Reasoning is sent as the top-level `reasoning` field
	// (OpenRouter / Anthropic extended thinking / OpenAI reasoning effort).
	Reasoning any
	// Extra is merged into the request body verbatim for any other
	// provider-specific passthroughs (top_p, frequency_penalty, etc.).
	Extra map[string]any
}

// ChatResult holds the relevant outputs of a single completion.
type ChatResult struct {
	Text             string
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	Cost             float64
}

func (c *Client) Chat(ctx context.Context, r ChatRequest) (*ChatResult, error) {
	msgs := make([]openai.ChatCompletionMessageParamUnion, 0, 2)
	if r.System != "" {
		msgs = append(msgs, openai.SystemMessage(r.System))
	}
	msgs = append(msgs, openai.UserMessage(r.Prompt))

	params := openai.ChatCompletionNewParams{
		Model:    shared.ChatModel(r.ModelID),
		Messages: msgs,
	}
	if r.Temperature != nil {
		params.Temperature = openai.Float(*r.Temperature)
	}
	if r.MaxTokens > 0 {
		params.MaxTokens = openai.Int(int64(r.MaxTokens))
	}

	reqOpts := []option.RequestOption{
		// OpenRouter usage.cost extension — harmless for upstream OpenAI.
		option.WithJSONSet("usage", map[string]any{"include": true}),
	}
	if r.Reasoning != nil {
		reqOpts = append(reqOpts, option.WithJSONSet("reasoning", r.Reasoning))
	}
	for k, v := range r.Extra {
		reqOpts = append(reqOpts, option.WithJSONSet(k, v))
	}

	resp, err := c.inner.Chat.Completions.New(ctx, params, reqOpts...)
	if err != nil {
		return nil, err
	}
	if len(resp.Choices) == 0 {
		return nil, fmt.Errorf("api returned no choices")
	}

	out := &ChatResult{
		Text:             resp.Choices[0].Message.Content,
		PromptTokens:     int(resp.Usage.PromptTokens),
		CompletionTokens: int(resp.Usage.CompletionTokens),
		TotalTokens:      int(resp.Usage.TotalTokens),
	}

	// OpenRouter returns `cost` inside `usage` as an unknown-to-SDK field.
	// `Valid()` is false for ExtraFields (no typed schema), but `Raw()` still
	// holds the raw JSON, so unmarshal directly from there.
	if extra, ok := resp.Usage.JSON.ExtraFields["cost"]; ok {
		if raw := extra.Raw(); raw != "" {
			_ = json.Unmarshal([]byte(raw), &out.Cost)
		}
	}
	return out, nil
}
