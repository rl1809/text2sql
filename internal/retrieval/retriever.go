package retrieval

import "context"

// Embedder defines the interface for generating text embeddings.
type Embedder interface {
	// Embed returns embedding vectors for the given texts.
	// Each vector should be normalized (unit length) for cosine similarity.
	Embed(ctx context.Context, texts []string) ([][]float32, error)
	// EmbeddingDim returns the dimensionality of the embedding vectors.
	EmbeddingDim() int
	// Close releases any resources.
	Close() error
}
