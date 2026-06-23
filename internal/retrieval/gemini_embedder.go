package retrieval

import (
	"context"
	"os"

	"github.com/zendev-sh/goai"
	"github.com/zendev-sh/goai/provider"
	"github.com/zendev-sh/goai/provider/google"
)

const (
	// GeminiEmbeddingModel is the default model used for Gemini embeddings.
	// text-embedding-004 was deprecated on Jan 14, 2026.
	// Use gemini-embedding-001 instead.
	GeminiEmbeddingModel = "gemini-embedding-001"
)

// GeminiEmbedder generates vector embeddings using Google Gemini's embedding API.
type GeminiEmbedder struct {
	embedder     provider.EmbeddingModel
	model        string
	embeddingDim int
}

// NewGeminiEmbedder creates a GeminiEmbedder using the Google Generative Language API.
func NewGeminiEmbedder(apiKey string) (*GeminiEmbedder, error) {
	if apiKey == "" {
		apiKey = os.Getenv("GOOGLE_API_KEY")
	}
	if apiKey == "" {
		return nil, ErrNoAPIKey
	}

	model := os.Getenv("TEXT2SQL_EMBEDDING_MODEL")
	if model == "" {
		model = GeminiEmbeddingModel
	}

	embedder := google.Embedding(model, google.WithAPIKey(apiKey))

	return &GeminiEmbedder{
		embedder:     embedder,
		model:        model,
		embeddingDim: 768, // gemini-embedding-001 with output_dimensionality=768
	}, nil
}

// Embed returns embeddings for the given texts using Gemini API.
func (e *GeminiEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}

	result, err := goai.EmbedMany(ctx, e.embedder, texts,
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

// EmbeddingDim returns the dimensionality of the embeddings (3072 for gemini-embedding-001).
func (e *GeminiEmbedder) EmbeddingDim() int {
	return e.embeddingDim
}

// Close releases resources. No-op for API-based embedder.
func (e *GeminiEmbedder) Close() error {
	return nil
}

// ErrNoAPIKey is returned when no API key is provided.
var ErrNoAPIKey = &MissingAPIKeyError{Provider: "Gemini"}

// MissingAPIKeyError indicates that the required API key is not set.
type MissingAPIKeyError struct {
	Provider string
}

func (e *MissingAPIKeyError) Error() string {
	return "retrieval: no API key set for " + e.Provider + " (set GOOGLE_API_KEY or provide apiKey)"
}
