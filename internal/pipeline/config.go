package pipeline

import (
	"fmt"
	"os"
	"time"

	"github.com/rl1809/text2sql/internal/generation"
	"github.com/rl1809/text2sql/internal/linking"
	"github.com/rl1809/text2sql/internal/llm"
	"github.com/rl1809/text2sql/internal/logging"
	"github.com/rl1809/text2sql/internal/representation"
	"github.com/rl1809/text2sql/internal/retrieval"
	"github.com/rl1809/text2sql/internal/schema"
)

// CandidateConfig describes how to generate a single SQL candidate.
type CandidateConfig struct {
	// Format is the schema representation format to use.
	Format representation.Format
	// Filtering controls schema filtering level.
	Filtering linking.Level
	// Model is the LLM model name.
	Model string
	// Provider is the LLM provider (openai, anthropic, gemini, azure).
	Provider string
	// Temperature controls sampling randomness. 0 uses the generator default (deterministic).
	Temperature float32
	// MaxTokens limits generated output. 0 means no limit.
	MaxTokens int
	// Timeout is the per-call deadline. 0 means no deadline.
	Timeout time.Duration
	// CoT enables chain-of-thought prompting for SQL generation.
	// When true, uses the CoT system prompt (requires reasoning before SQL output).
	// When false, uses the paper-accurate prompt (no CoT, SQL only).
	// Defaults to false (paper-accurate).
	CoT bool
}

// SchemaLinkConfig describes a schema linking call.
type SchemaLinkConfig struct {
	Format representation.Format
	Model  string
	Provider string
	// Temperature controls sampling randomness. 0 uses the default (deterministic).
	Temperature float32
	// MaxTokens limits generated output. 0 means no limit.
	MaxTokens int
	// Timeout is the per-call deadline. 0 means no deadline.
	Timeout time.Duration
}

// Config holds all configuration for the N-rep pipeline.
type Config struct {
	// SchemaLinkCandidates are the format/model combos for schema linking.
	// The paper uses DDL, MAC-Schema, and M-Schema formats with different models.
	SchemaLinkCandidates []SchemaLinkConfig
	// CandidateConfigs are the individual candidate generation configs.
	// The paper uses 5 configs.
	CandidateConfigs []CandidateConfig
	// FewShotExamples are static few-shot examples (or nil to use retrieval).
	FewShotExamples []generation.Example
	// Embedder for few-shot retrieval (nil = use static examples).
	Embedder LocalEmbedderConfig
	// LLM is the primary LLM client.
	LLM llm.Client
	// SelectorLLM is used for LLM-based pairwise voting in the candidate selector.
	// Can be the same as LLM.
	SelectorLLM llm.Client
	// Executor runs SQL queries.
	Executor *Executor
	// RewriteMaxRetries is the max rewrite retry attempts per candidate (0 = disabled).
	// Following the paper, this is typically 3 in the original implementation.
	RewriteMaxRetries int
	// Retriever performs few-shot retrieval (nil = use static FewShotExamples).
	Retriever RetrievalRetriever
	// Dialect is the SQL dialect (sqlite, mysql, postgres).
	Dialect string
	// DefaultFewShotCount is the number of few-shot examples to include per candidate.
	DefaultFewShotCount int
	// ProviderKeys maps provider names to API keys (e.g. "openai" -> "sk-...",
	// "gemini" -> "AIza..."). When set, each (provider, model) pair created via
	// GetClient uses its own key, enabling multi-provider pipelines with the
	// public Config API. When nil/empty for a provider, falls back to APIKey.
	// If both are empty, clients must be pre-built and passed via the underlying
	// pipeline.Config.
	ProviderKeys map[string]string

	// APIKey is the API key used for all LLM clients created via GetClient.
	// If empty, clients must be provided directly (only the shared LLM field is used).
	APIKey string
	// PerProviderAPIKeys maps provider names to API keys, overriding APIKey on a
	// per-provider basis. Use this to mix providers in one pipeline run, e.g.
	// {"openai": "sk-...", "gemini": "AIza..."}.
	PerProviderAPIKeys map[string]string
	// BaseURL is the base URL for OpenAI-compatible endpoints.
	BaseURL string
	// SelectorModel is the model name used for the LLM-based candidate selector.
	// Following the paper (Appendix B.1), Gemini 1.5 Flash was used for LLM-based
	// candidate selection. As of June 2026, the equivalent is gemini-3.5-flash.
	// If empty, defaults to "gemini-3.5-flash".
	SelectorModel string
	// SelectorConfig controls candidate selection behavior.
	SelectorConfig SelectorConfig
	// Rewrite is an optional override for the rewrite/retries config used by
	// candidate generators. If nil, DefaultRewriteConfig is used.
	Rewrite *generation.RewriteConfig
	// ContextTimeout sets a deadline on all LLM calls made by the pipeline.
	// A value of 0 means no deadline (use context cancellation instead).
	ContextTimeout time.Duration
	// IntrospectOptions controls database introspection. If nil, DefaultIntrospectOptions() is used.
	IntrospectOptions *schema.IntrospectOptions
	// Logger is an optional callback invoked at each pipeline stage boundary.
	// Deprecated: use StructuredLogger instead for structured logging with
	// log levels, caller info, and JSON output.
	Logger func(format string, args ...any)
	// StructuredLogger is an optional structured logger backed by slog/phuslu/log.
	// When set, the pipeline emits JSON-structured log entries at stage
	// boundaries with key fields (stage, question, duration, model, etc.).
	// When nil, the pipeline runs silently with zero overhead.
	StructuredLogger *logging.Logger

	// clients lazily-created per-(provider,model) LLM clients.
	clients map[string]llm.Client
}

// GetClient returns an LLM client for the given provider and model.
// Provider-specific keys in c.PerProviderAPIKeys take precedence over c.APIKey.
func (c *Config) GetClient(provider, model string) llm.Client {
	if c.APIKey == "" && len(c.PerProviderAPIKeys) == 0 {
		return c.LLM
	}
	if c.clients == nil {
		c.clients = make(map[string]llm.Client)
	}
	key := provider + ":" + model
	if client, ok := c.clients[key]; ok {
		return client
	}
	apiKey := c.APIKey
	if k, ok := c.PerProviderAPIKeys[provider]; ok && k != "" {
		apiKey = k
	}
	if apiKey == "" {
		return c.LLM
	}
	client, err := llm.NewClient(provider, apiKey, model, c.BaseURL)
	if err != nil {
		return c.LLM
	}
	c.clients[key] = client
	return client
}

// LocalEmbedderConfig holds embedder configuration for the Hugot local ONNX embedder.
type LocalEmbedderConfig struct {
	// Enabled controls whether few-shot retrieval is active.
	Enabled bool
	// ModelPath is the directory containing the ONNX model and tokenizer files.
	// If empty, uses retrieval.DefaultModelPath.
	// For TEXT2SQL_EMBEDDING_TYPE=local, Hugot will auto-download the model if not found.
	ModelPath string
}

// EmbeddingType constants for the embedding type configuration.
const (
	EmbeddingTypeLocal  = "local"
	EmbeddingTypeGemini = "gemini"
)

// SelectorConfig controls the candidate selection strategy.
type SelectorConfig struct {
	MaxPairwiseResultRows  int
	MaxPairwiseResultChars int
	// ForceLLMSelectWhenVotes forces LLM selection when there are fewer than this
	// many winning candidates after execution-based voting. 0 means always use execution.
	ForceLLMSelectWhenVotes int
	// NumCandidates is the number of schema/filter combos to use for candidate generation.
	// Lower values reduce cost at the expense of diversity. Valid range: 1-5.
	// If 0, defaults to 3.
	NumCandidates int
}

// DefaultConfig returns a configuration matching the paper's setup (Table 4, Appendix B),
// using gemini-3.5-flash as a single-provider default for easy out-of-the-box use.
// Mix providers (e.g. OpenAI + Gemini) by populating SchemaLinkCandidates /
// CandidateConfigs yourself and setting PerProviderAPIKeys.
func DefaultConfig(llmClient llm.Client) Config {
	return Config{
		SchemaLinkCandidates: []SchemaLinkConfig{
			{Format: representation.DDL, Provider: "gemini", Model: "gemini-3.5-flash"},
			{Format: representation.MACSchema, Provider: "gemini", Model: "gemini-3.5-flash"},
			{Format: representation.MSchema, Provider: "gemini", Model: "gemini-3.5-flash"},
		},
		CandidateConfigs: []CandidateConfig{
			{Format: representation.MACSchema, Filtering: linking.None, Provider: "gemini", Model: "gemini-3.5-flash", CoT: false},
			{Format: representation.MACSchema, Filtering: linking.Full, Provider: "gemini", Model: "gemini-3.5-flash", CoT: false},
			{Format: representation.MSchema, Filtering: linking.TableOnly, Provider: "gemini", Model: "gemini-3.5-flash", CoT: false},
			{Format: representation.MSchema, Filtering: linking.Full, Provider: "gemini", Model: "gemini-3.5-flash", CoT: false},
			{Format: representation.DDL, Filtering: linking.Full, Provider: "gemini", Model: "gemini-3.5-flash", CoT: false},
		},
		FewShotExamples:     nil,
		Executor:           nil,
		SelectorLLM:        llmClient,
		LLM:                llmClient,
		Dialect:            "sqlite",
		DefaultFewShotCount: 3,
		RewriteMaxRetries:  3,
		SelectorConfig: SelectorConfig{
			MaxPairwiseResultRows:  10,
			MaxPairwiseResultChars: 5000,
			NumCandidates:          3,
		},
	}
}

// NewEmbedderFromEnv creates an Embedder from environment variables:
//   - TEXT2SQL_EMBEDDING_TYPE: "local" or "gemini" (default: "gemini")
//   - TEXT2SQL_EMBEDDER_MODEL_PATH: model path for local embedder (default: "models/multilingual-e5-small")
func NewEmbedderFromEnv() (retrieval.Embedder, error) {
	embeddingType := os.Getenv("TEXT2SQL_EMBEDDING_TYPE")
	if embeddingType == "" {
		embeddingType = EmbeddingTypeGemini
	}

	switch embeddingType {
	case EmbeddingTypeLocal:
		modelPath := os.Getenv("TEXT2SQL_EMBEDDER_MODEL_PATH")
		return retrieval.NewLocalEmbedder(retrieval.LocalEmbedderConfig{
			ModelPath: modelPath,
		})
	case EmbeddingTypeGemini:
		return retrieval.NewGeminiEmbedder("")
	default:
		return nil, fmt.Errorf("unsupported embedding type: %q (supported: local, gemini)", embeddingType)
	}
}
