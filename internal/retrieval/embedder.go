package retrieval

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/knights-analytics/hugot"
	"github.com/knights-analytics/hugot/pipelines"
	"github.com/gomlx/go-huggingface/hub"
)

const (
	// DefaultModelPath is the default path for the ONNX embedding model.
	DefaultModelPath = "models/multilingual-e5-small"
	// DefaultEmbeddingDim is the default dimension for multilingual-e5-small.
	DefaultEmbeddingDim = 384
	// HuggingFace model ID for the default embedding model.
	huggingFaceModelID = "intfloat/multilingual-e5-small"
)

// LocalEmbedder generates vector embeddings for text using Hugot's GoMLX backend.
type LocalEmbedder struct {
	session  *hugot.Session
	pipeline *pipelines.FeatureExtractionPipeline
	dim      int
}

// LocalEmbedderConfig configures a LocalEmbedder.
type LocalEmbedderConfig struct {
	// ModelPath is the directory containing the ONNX model and tokenizer files.
	// If the path doesn't exist and starts with "models/", Hugot will attempt
	// to download the model from Hugging Face.
	// Default: "models/multilingual-e5-small"
	ModelPath string
}

// NewLocalEmbedder creates a LocalEmbedder using the GoMLX backend (pure Go, no CGO required).
// If the model path doesn't exist, Hugot will automatically download the model from Hugging Face.
func NewLocalEmbedder(cfg LocalEmbedderConfig) (*LocalEmbedder, error) {
	modelPath := cfg.ModelPath
	if modelPath == "" {
		modelPath = DefaultModelPath
	}

	ctx := context.Background()
	if err := EnsureModel(ctx, modelPath); err != nil {
		return nil, fmt.Errorf("download model: %w", err)
	}

	session, err := hugot.NewGoSession(ctx)
	if err != nil {
		return nil, err
	}

	pipeline, err := hugot.NewPipeline(session, hugot.FeatureExtractionConfig{
		ModelPath: modelPath,
		Name:      "embed",
	})
	if err != nil {
		session.Destroy()
		return nil, fmt.Errorf("create embedder pipeline (model path: %s): %w", modelPath, err)
	}

	return &LocalEmbedder{
		session:  session,
		pipeline: pipeline,
		dim:      inferDim(pipeline),
	}, nil
}

// EnsureModel ensures the model is available at the given path.
// If the model doesn't exist, it downloads it from Hugging Face.
func EnsureModel(ctx context.Context, modelPath string) error {
	if modelPath == "" {
		modelPath = DefaultModelPath
	}

	// Check if model already exists (model.onnx and tokenizer files)
	if _, err := os.Stat(filepath.Join(modelPath, "model.onnx")); err == nil {
		if _, err := os.Stat(filepath.Join(modelPath, "tokenizer.json")); err == nil {
			return nil // Model and tokenizer already exist
		}
	}

	// Create parent directory if needed
	dir := filepath.Dir(modelPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("create model directory: %w", err)
	}

	// Download ONNX model using Hugot's built-in downloader
	opts := hugot.NewDownloadOptions()
	opts.OnnxFilePath = "onnx/model.onnx"
	_, err := hugot.DownloadModel(ctx, huggingFaceModelID, modelPath, opts)
	if err != nil {
		return fmt.Errorf("download model from HuggingFace: %w", err)
	}

	// Download tokenizer files using go-huggingface hub
	repo := hub.New(huggingFaceModelID)
	tokenizerFiles := []string{
		"tokenizer.json",
		"tokenizer_config.json",
		"special_tokens_map.json",
		"config.json",
	}
	for _, file := range tokenizerFiles {
		cachedPath, err := repo.DownloadFile(file)
		if err != nil {
			return fmt.Errorf("download tokenizer file %s: %w", file, err)
		}
		// Copy from HF cache to modelPath
		dst := filepath.Join(modelPath, file)
		if err := copyFile(cachedPath, dst); err != nil {
			return fmt.Errorf("copy tokenizer file %s: %w", file, err)
		}
	}

	return nil
}

// Embed generates embeddings for the given texts.
func (e *LocalEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	prefixed := make([]string, len(texts))
	for i, t := range texts {
		prefixed[i] = "query: " + t
	}

	result, err := e.pipeline.RunPipeline(ctx, prefixed)
	if err != nil {
		return nil, err
	}

	embeddings := result.Embeddings
	for i := range embeddings {
		normalize(embeddings[i])
	}
	return embeddings, nil
}

// EmbeddingDim returns the dimension of the embeddings produced by this embedder.
func (e *LocalEmbedder) EmbeddingDim() int { return e.dim }

// Close releases resources held by the embedder.
func (e *LocalEmbedder) Close() error {
	return e.session.Destroy()
}

func normalize(v []float32) {
	var sum float32
	for _, x := range v {
		sum += x * x
	}
	if sum == 0 {
		return
	}
	norm := 1 / float32(math.Sqrt(float64(sum)))
	for i := range v {
		v[i] *= norm
	}
}

func inferDim(p *pipelines.FeatureExtractionPipeline) int {
	meta := p.GetMetadata()
	if len(meta.OutputsInfo) == 0 {
		return 384
	}
	dims := meta.OutputsInfo[0].Dimensions
	if len(dims) == 0 {
		return 384
	}
	lastDim := dims[len(dims)-1]
	if lastDim <= 0 {
		return 384
	}
	return int(lastDim)
}

func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0644)
}
