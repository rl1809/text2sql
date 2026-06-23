package pipeline

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/rl1809/text2sql/internal/linking"
	"github.com/rl1809/text2sql/internal/llm"
	"github.com/rl1809/text2sql/internal/representation"
)

func TestConfigGetClient(t *testing.T) {
	cfg := &Config{
		APIKey:  "fake-key",
		LLM:     &mockClient{},
		clients: nil,
	}

	client := cfg.GetClient("unknown-provider", "unknown-model")
	assert.Same(t, cfg.LLM, client)
}

func TestConfigGetClientCaches(t *testing.T) {
	cfg := &Config{
		APIKey: "fake-key",
		LLM:    &mockClient{},
	}

	c1 := cfg.GetClient("unknown", "model1")
	c2 := cfg.GetClient("unknown", "model1")
	assert.Same(t, c1, c2)
}

func TestDefaultConfig(t *testing.T) {
	client := &mockClient{}
	cfg := DefaultConfig(client)

	assert.Equal(t, "sqlite", cfg.Dialect)
	assert.Equal(t, 3, cfg.DefaultFewShotCount)
	assert.Equal(t, 3, cfg.RewriteMaxRetries)
	assert.Len(t, cfg.SchemaLinkCandidates, 3)
	assert.Len(t, cfg.CandidateConfigs, 5)
	assert.Same(t, client, cfg.LLM)
	assert.Same(t, client, cfg.SelectorLLM)
}

func TestSchemaLinkConfig(t *testing.T) {
	cfg := SchemaLinkConfig{
		Format:   representation.MACSchema,
		Model:    "gpt-5.5",
		Provider: "openai",
	}
	assert.Equal(t, representation.MACSchema, cfg.Format)
	assert.Equal(t, "gpt-5.5", cfg.Model)
	assert.Equal(t, "openai", cfg.Provider)
}

func TestCandidateConfig(t *testing.T) {
	cfg := CandidateConfig{
		Format:    representation.MSchema,
		Filtering: linking.Full,
		Model:     "gpt-5.5",
		Provider:  "openai",
	}
	assert.Equal(t, representation.MSchema, cfg.Format)
	assert.Equal(t, linking.Full, cfg.Filtering)
	assert.Equal(t, "gpt-5.5", cfg.Model)
	assert.Equal(t, "openai", cfg.Provider)
}

func TestEmbedderConfig(t *testing.T) {
	cfg := LocalEmbedderConfig{
		Enabled:   true,
		ModelPath: "models/multilingual-e5-small",
	}
	assert.True(t, cfg.Enabled)
	assert.Equal(t, "models/multilingual-e5-small", cfg.ModelPath)
}

func TestDefaultConfigCandidateConfigs(t *testing.T) {
	client := &mockClient{}
	cfg := DefaultConfig(client)

	expected := []CandidateConfig{
		{Format: representation.MACSchema, Filtering: linking.None, Provider: "gemini", Model: "gemini-3.5-flash"},
		{Format: representation.MACSchema, Filtering: linking.Full, Provider: "gemini", Model: "gemini-3.5-flash"},
		{Format: representation.MSchema, Filtering: linking.TableOnly, Provider: "gemini", Model: "gemini-3.5-flash"},
		{Format: representation.MSchema, Filtering: linking.Full, Provider: "gemini", Model: "gemini-3.5-flash"},
		{Format: representation.DDL, Filtering: linking.Full, Provider: "gemini", Model: "gemini-3.5-flash"},
	}
	assert.Equal(t, expected, cfg.CandidateConfigs)
}

func TestDefaultConfigSchemaLinkConfigs(t *testing.T) {
	client := &mockClient{}
	cfg := DefaultConfig(client)

	assert.Len(t, cfg.SchemaLinkCandidates, 3)
	formats := make([]representation.Format, 3)
	for i, sc := range cfg.SchemaLinkCandidates {
		formats[i] = sc.Format
	}
	assert.Contains(t, formats, representation.DDL)
	assert.Contains(t, formats, representation.MACSchema)
	assert.Contains(t, formats, representation.MSchema)
}

type mockClient struct{}

func (m *mockClient) Chat(ctx context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
	return nil, nil
}
func (m *mockClient) ChatStream(ctx context.Context, req llm.ChatRequest) (<-chan llm.StreamChunk, error) {
	ch := make(<-chan llm.StreamChunk)
	return ch, nil
}
func (m *mockClient) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	return nil, nil
}
func (m *mockClient) Close() error { return nil }
