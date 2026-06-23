package llm

import (
	"context"
	"errors"
	"time"

	"github.com/zendev-sh/goai"
	"github.com/zendev-sh/goai/provider"
	"github.com/zendev-sh/goai/provider/anthropic"
	"github.com/zendev-sh/goai/provider/google"
	"github.com/zendev-sh/goai/provider/openai"
)

var ErrEmptyResponse = errors.New("llm: empty response from model")

// ChatRequest represents a single chat completion request.
type ChatRequest struct {
	Model     string
	Messages  []Message
	Temp      float32
	MaxTokens int
	// Timeout is the per-request deadline. Zero means no deadline (use context cancellation).
	Timeout time.Duration
}

// ChatResponse represents a chat completion response.
type ChatResponse struct {
	Content    string
	Model      string
	StopReason string
}

// StreamChunk represents a chunk of a streamed response.
type StreamChunk struct {
	Content string
	Stop    bool
	Err     error
}

// Message represents a single message in a chat conversation.
type Message struct {
	Role    Role
	Content string
}

// Role is the role of the message sender.
type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

func NewUserMessage(content string) Message      { return Message{Role: RoleUser, Content: content} }
func NewSystemMessage(content string) Message    { return Message{Role: RoleSystem, Content: content} }
func NewAssistantMessage(content string) Message { return Message{Role: RoleAssistant, Content: content} }

// Client is the interface for interacting with LLM providers.
type Client interface {
	Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error)
	ChatStream(ctx context.Context, req ChatRequest) (<-chan StreamChunk, error)
	Embed(ctx context.Context, texts []string) ([][]float32, error)
	Close() error
}

// goaiClient implements Client backed by goai.
type goaiClient struct {
	model      string
	provider   string
	lm         provider.LanguageModel
	embedder   provider.EmbeddingModel
	embedBase  string
	embedderOK bool
}

// NewOpenAIClient creates a client that talks to any OpenAI-compatible API.
func NewOpenAIClient(apiKey, model, baseURL string) (Client, error) {
	if model == "" {
		// Default to GPT-5.5 (OpenAI flagship as of June 2026).
		model = "gpt-5.5"
	}
	opts := []openai.Option{openai.WithAPIKey(apiKey)}
	if baseURL != "" {
		opts = append(opts, openai.WithBaseURL(baseURL))
	}
	lm := openai.Chat(model, opts...)
	embedModel := openai.Embedding("text-embedding-3-small", opts...)
	return &goaiClient{
		model:      model,
		provider:   "openai",
		lm:         lm,
		embedder:   embedModel,
		embedBase:  baseURL,
		embedderOK: true,
	}, nil
}

// NewAnthropicClient creates a client for Anthropic Claude.
func NewAnthropicClient(apiKey, model string) (Client, error) {
	if model == "" {
		// Default to Claude Sonnet 4.6 (current balanced Anthropic model as of June 2026).
		model = "claude-sonnet-4-6"
	}
	lm := anthropic.Chat(model, anthropic.WithAPIKey(apiKey))
	return &goaiClient{model: model, provider: "anthropic", lm: lm}, nil
}

// NewGeminiClient creates a client for Google Gemini.
func NewGeminiClient(apiKey, model string) (Client, error) {
	if model == "" {
		// Default to Gemini 3.5 Flash (current stable Google flash model as of June 2026).
		model = "gemini-3.5-flash"
	}
	lm := google.Chat(model, google.WithAPIKey(apiKey))
	embedModel := google.Embedding("gemini-embedding-001", google.WithAPIKey(apiKey))
	return &goaiClient{
		model:      model,
		provider:   "gemini",
		lm:         lm,
		embedder:   embedModel,
		embedderOK: true,
	}, nil
}

func toGoaiMessages(msgs []Message) []provider.Message {
	out := make([]provider.Message, len(msgs))
	for i, m := range msgs {
		switch m.Role {
		case RoleSystem:
			out[i] = goai.SystemMessage(m.Content)
		case RoleUser:
			out[i] = goai.UserMessage(m.Content)
		case RoleAssistant:
			out[i] = goai.AssistantMessage(m.Content)
		default:
			out[i] = goai.UserMessage(m.Content)
		}
	}
	return out
}

func (c *goaiClient) Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}

	opts := []goai.Option{goai.WithMessages(toGoaiMessages(req.Messages)...)}
	if req.Temp > 0 {
		opts = append(opts, goai.WithTemperature(float64(req.Temp)))
	}
	if req.MaxTokens > 0 {
		opts = append(opts, goai.WithMaxOutputTokens(req.MaxTokens))
	}

	result, err := goai.GenerateText(ctx, c.lm, opts...)
	if err != nil {
		return nil, err
	}

	content := result.Text
	if content == "" {
		return nil, ErrEmptyResponse
	}

	var stopReason string
	if result.FinishReason != "" {
		stopReason = string(result.FinishReason)
	}
	return &ChatResponse{Content: content, Model: c.model, StopReason: stopReason}, nil
}

func (c *goaiClient) ChatStream(ctx context.Context, req ChatRequest) (<-chan StreamChunk, error) {
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}

	opts := []goai.Option{goai.WithMessages(toGoaiMessages(req.Messages)...)}
	if req.Temp > 0 {
		opts = append(opts, goai.WithTemperature(float64(req.Temp)))
	}
	if req.MaxTokens > 0 {
		opts = append(opts, goai.WithMaxOutputTokens(req.MaxTokens))
	}

	stream, err := goai.StreamText(ctx, c.lm, opts...)
	if err != nil {
		return nil, err
	}

	ch := make(chan StreamChunk, 1)
	go func() {
		defer close(ch)
		defer stream.Result() // drain to get final state
		for text := range stream.TextStream() {
			select {
			case ch <- StreamChunk{Content: text}:
			case <-ctx.Done():
				return
			}
		}
		if err := stream.Err(); err != nil {
			select {
			case ch <- StreamChunk{Err: err}:
			default:
			}
		} else {
			select {
			case ch <- StreamChunk{Stop: true}:
			default:
			}
		}
	}()
	return ch, nil
}

func (c *goaiClient) Close() error { return nil }

func (c *goaiClient) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}

	// Prefer goai's native embedder when available (OpenAI, Google).
	if c.embedderOK && c.embedder != nil {
		result, err := goai.EmbedMany(ctx, c.embedder, texts,
			goai.WithEmbeddingProviderOptions(map[string]any{
				"google": map[string]any{
					"outputDimensionality": 768,
				},
			}),
		)
		if err != nil {
			return nil, err
		}
		vectors := make([][]float32, len(result.Embeddings))
		for i, emb := range result.Embeddings {
			vec := make([]float32, len(emb))
			for j, v := range emb {
				vec[j] = float32(v)
			}
			vectors[i] = vec
		}
		return vectors, nil
	}

	// Fallback: direct OpenAI-compatible HTTP call for other providers.
	return c.embedHTTP(ctx, texts)
}

func (c *goaiClient) embedHTTP(ctx context.Context, texts []string) ([][]float32, error) {
	baseURL := c.embedBase
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}

	result, err := goai.EmbedMany(ctx, openai.Embedding("text-embedding-3-small",
		openai.WithAPIKey(""),
		openai.WithBaseURL(baseURL),
	), texts)
	if err != nil {
		return nil, err
	}
	vectors := make([][]float32, len(result.Embeddings))
	for i, emb := range result.Embeddings {
		vec := make([]float32, len(emb))
		for j, v := range emb {
			vec[j] = float32(v)
		}
		vectors[i] = vec
	}
	return vectors, nil
}

// Config holds the configuration for an LLM client.
type Config struct {
	Provider string
	Model    string
	APIKey   string
	BaseURL  string
}
