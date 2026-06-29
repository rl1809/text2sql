// Package text2sql provides a high-level API for the N-rep text-to-SQL library.
package text2sql

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"time"

	"github.com/rl1809/text2sql/internal/generation"
	"github.com/rl1809/text2sql/internal/llm"
	"github.com/rl1809/text2sql/internal/linking"
	"github.com/rl1809/text2sql/internal/logging"
	"github.com/rl1809/text2sql/internal/pipeline"
	"github.com/rl1809/text2sql/internal/representation"
	"github.com/rl1809/text2sql/internal/retrieval"
	"github.com/rl1809/text2sql/internal/schema"
)

// DialectDB is re-exported from internal/pipeline so external users can implement
// the interface without importing the internal package.
type DialectDB = pipeline.DialectDB

// Option configures a Text2SQL client.
// Options are applied in the order given; last option wins.
type Option func(*config)

// WithSelectorModel overrides the LLM model used for the candidate selector.
// By default the selector uses the same provider/model as the main pipeline.
func WithSelectorModel(provider, model string) Option {
	return func(c *config) {
		c.selectorProvider = provider
		c.selectorModel = model
	}
}

// WithBaseURL sets the base URL for OpenAI-compatible endpoints.
func WithBaseURL(url string) Option {
	return func(c *config) { c.baseURL = url }
}

// WithDialect sets the SQL dialect explicitly, overriding the positional argument.
func WithDialect(dialect string) Option {
	return func(c *config) { c.dialect = dialect }
}

// WithRewriteRetries sets the maximum rewrite retry attempts per candidate.
// The paper default is 3; pass 0 to disable retries.
func WithRewriteRetries(n int) Option {
	return func(c *config) {
		c.rewriteRetries = n
		c.rewriteRetriesSet = true
	}
}

// WithRewriteConfig provides the full rewrite configuration.
// When set, WithRewriteRetries is ignored.
func WithRewriteConfig(cfg generation.RewriteConfig) Option {
	return func(c *config) { c.rewrite = &cfg }
}

// WithContextTimeout sets a deadline on all LLM calls.
// A value of 0 means no deadline (use context cancellation instead).
func WithContextTimeout(d time.Duration) Option {
	return func(c *config) { c.contextTimeout = d }
}

// WithIntrospectOptions controls database introspection.
func WithIntrospectOptions(opts schema.IntrospectOptions) Option {
	return func(c *config) { c.introspectOpts = opts }
}

// WithStructuredLogger sets a structured logger (slog-backed via phuslu/log)
// for JSON-structured stage logs with key fields and timing.
// StructuredLogger is nil by default (zero-overhead when not configured).
func WithStructuredLogger(lg *logging.Logger) Option {
	return func(c *config) { c.structuredLogger = lg }
}

// WithEmbeddingType sets the embedding type for few-shot retrieval.
// Valid values: "local" (ONNX/Hugot) or "gemini" (Google API).
// Default is "gemini" when TEXT2SQL_EMBEDDING_TYPE env var is not set.
func WithEmbeddingType(embeddingType string) Option {
	return func(c *config) { c.embeddingType = embeddingType }
}

// Preset defines a configuration preset for the pipeline.
type Preset string

const (
	// PresetFast uses 1 schema-linker and 1 candidate for fast, low-cost queries.
	PresetFast Preset = "fast"
	// PresetBalanced uses 2 schema-linkers and 3 candidates (good quality/cost balance).
	PresetBalanced Preset = "balanced"
	// PresetQuality uses the full paper setup: 3 schema-linkers and 5 candidates.
	PresetQuality Preset = "quality"
)

// WithPreset applies a configuration preset. This is a convenience method that
// sets both schema-link and candidate configs. Mutually exclusive with custom configs.
func WithPreset(p Preset) Option {
	return func(c *config) { c.preset = p }
}

// WithProviderKey sets an API key for a specific provider, overriding
// the primary API key for that provider. Use this to mix providers in
// a single pipeline run.
func WithProviderKey(provider, apiKey string) Option {
	return func(c *config) {
		if c.providerKeys == nil {
			c.providerKeys = make(map[string]string)
		}
		c.providerKeys[provider] = apiKey
	}
}

// Text2SQL is the main entry point for the N-rep text-to-SQL library.
type Text2SQL struct {
	pipeline      *pipeline.Pipeline
	db            *sql.DB
	dialect       string
	introspectOpts schema.IntrospectOptions
}

// New constructs a Text2SQL client backed by db.
// dialect must be one of: "sqlite", "mysql", "postgres".
// provider, apiKey, and model are required.
// All other behaviour is set via Option; last option wins.
func New(db *sql.DB, dialect, provider, apiKey, model string, opts ...Option) (*Text2SQL, error) {
	if dialect == "" {
		dialect = "sqlite"
	}
	if model == "" {
		model = defaultModel(provider)
	}

	cfg := &config{
		db:               db,
		dialect:          dialect,
		provider:         provider,
		apiKey:           apiKey,
		model:            model,
	}
	// Get preset defaults first
	presetCfg := configsForPreset(cfg.preset, provider, model)
	// Apply preset defaults only if user did not explicitly set them
	if !cfg.rewriteRetriesSet {
		if presetCfg.rewriteRetries > 0 {
			cfg.rewriteRetries = presetCfg.rewriteRetries
		} else {
			cfg.rewriteRetries = 3
		}
	}
	if !cfg.defaultFewShotSet {
		if presetCfg.defaultFewShot > 0 {
			cfg.defaultFewShot = presetCfg.defaultFewShot
		} else {
			cfg.defaultFewShot = 3
		}
	}

	for _, opt := range opts {
		opt(cfg)
	}

	llmClient, err := llm.NewClient(provider, apiKey, model, cfg.baseURL)
	if err != nil {
		return nil, fmt.Errorf("create LLM client: %w", err)
	}

	selProvider := provider
	selModel := model
	if cfg.selectorProvider != "" {
		selProvider = cfg.selectorProvider
	}
	if cfg.selectorModel != "" {
		selModel = cfg.selectorModel
	}
	var selectorLLM llm.Client = llmClient
	if selProvider != provider || selModel != model {
		selectorLLM, err = llm.NewClient(selProvider, apiKey, selModel, cfg.baseURL)
		if err != nil {
			return nil, fmt.Errorf("create selector LLM client: %w", err)
		}
	}

	var executor *pipeline.Executor
	if db != nil {
		executor = pipeline.NewExecutor(pipeline.ExecutorConfig{
			DB:      db,
			Dialect: dialect,
		})
	}

	var retriever pipeline.RetrievalRetriever

	if cfg.embeddingType != "" {
		embedder, err := pipeline.NewEmbedderFromEnv()
		if err != nil {
			return nil, fmt.Errorf("create embedder: %w", err)
		}

		storePath := retrieval.IndexPathForType(cfg.embeddingType)
		store, err := retrieval.LoadChromemStore(storePath)
		if err != nil {
			return nil, fmt.Errorf("load chromem store from %s: %w", storePath, err)
		}
		retriever = store.AsRetriever(embedder)
	}

	schemaLinkConfigs := presetCfg.schemaLinkConfigs
	candidateConfigs := presetCfg.candidateConfigs

	pipeCfg := pipeline.Config{
		SchemaLinkCandidates: schemaLinkConfigs,
		CandidateConfigs:     candidateConfigs,
		LLM:                  llmClient,
		SelectorLLM:           selectorLLM,
		Executor:              executor,
		Retriever:             retriever,
		Dialect:              dialect,
		DefaultFewShotCount:  cfg.defaultFewShot,
		RewriteMaxRetries:    cfg.rewriteRetries,
		Rewrite:               cfg.rewrite,
		ContextTimeout:        cfg.contextTimeout,
		IntrospectOptions:    introspectOpts(cfg.introspectOpts),
		SelectorConfig:        pipeline.SelectorConfig{},
		SelectorModel:         selModel,
		StructuredLogger:       cfg.structuredLogger,
		APIKey:                apiKey,
		PerProviderAPIKeys:    cfg.providerKeys,
		BaseURL:               cfg.baseURL,
	}

	pipe := pipeline.NewPipeline(pipeCfg)
	return &Text2SQL{pipeline: pipe, db: db, dialect: dialect, introspectOpts: cfg.introspectOpts}, nil
}

// NewFromEnv creates a Text2SQL client using environment variables.
// Required: TEXT2SQL_PROVIDER and the corresponding API key env var
//   (OPENAI_API_KEY, ANTHROPIC_API_KEY, GOOGLE_API_KEY, AZURE_OPENAI_API_KEY).
// Optional: TEXT2SQL_MODEL, TEXT2SQL_DB_URI, TEXT2SQL_DIALECT.
func NewFromEnv() (*Text2SQL, error) {
	provider := os.Getenv("TEXT2SQL_PROVIDER")
	model := os.Getenv("TEXT2SQL_MODEL")
	dbURI := os.Getenv("TEXT2SQL_DB_URI")
	dialect := os.Getenv("TEXT2SQL_DIALECT")

	apiKey := resolveProviderAPIKey(provider)

	var db *sql.DB
	if dbURI != "" {
		var err error
		db, err = sql.Open("sqlite3", dbURI)
		if err != nil {
			return nil, fmt.Errorf("open database: %w", err)
		}
	}

	return New(db, dialect, provider, apiKey, model)
}

// resolveProviderAPIKey returns the API key for the given provider by checking
// the standard per-provider environment variables.
func resolveProviderAPIKey(provider string) string {
	switch provider {
	case "openai", "openrouter", "azure":
		return os.Getenv("OPENAI_API_KEY")
	case "anthropic":
		return os.Getenv("ANTHROPIC_API_KEY")
	case "gemini":
		return os.Getenv("GOOGLE_API_KEY")
	default:
		return ""
	}
}

// defaultModel returns the provider-appropriate model default when none is given.
func defaultModel(provider string) string {
	switch provider {
	case "openai", "openrouter", "azure":
		return "gpt-5.5"
	case "anthropic":
		return "claude-sonnet-4-6"
	case "gemini":
		return "gemini-3.5-flash"
	default:
		return ""
	}
}

// presetConfig holds preset-specific pipeline and generation parameters.
type presetConfig struct {
	schemaLinkConfigs  []pipeline.SchemaLinkConfig
	candidateConfigs   []pipeline.CandidateConfig
	rewriteRetries     int
	defaultFewShot     int
}

// configsForPreset returns schema link and candidate configs based on the preset.
// Uses the provided provider and model instead of hardcoded defaults.
func configsForPreset(p Preset, provider, model string) presetConfig {
	switch p {
	case PresetFast:
		return presetConfig{
			schemaLinkConfigs: []pipeline.SchemaLinkConfig{
				{Format: representation.MACSchema, Provider: provider, Model: model},
			},
			candidateConfigs: []pipeline.CandidateConfig{
				{Format: representation.MACSchema, Filtering: linking.Full, Provider: provider, Model: model},
			},
			rewriteRetries: 0,
			defaultFewShot: 0,
		}
	case PresetBalanced:
		return presetConfig{
			schemaLinkConfigs: []pipeline.SchemaLinkConfig{
				{Format: representation.MACSchema, Provider: provider, Model: model},
				{Format: representation.MSchema, Provider: provider, Model: model},
			},
			candidateConfigs: []pipeline.CandidateConfig{
				{Format: representation.MACSchema, Filtering: linking.None, Provider: provider, Model: model},
				{Format: representation.MSchema, Filtering: linking.Full, Provider: provider, Model: model},
				{Format: representation.DDL, Filtering: linking.Full, Provider: provider, Model: model},
			},
			rewriteRetries: 2,
			defaultFewShot: 2,
		}
	default: // PresetQuality or empty
		return presetConfig{
			schemaLinkConfigs: []pipeline.SchemaLinkConfig{
				{Format: representation.DDL, Provider: provider, Model: model},
				{Format: representation.MACSchema, Provider: provider, Model: model},
				{Format: representation.MSchema, Provider: provider, Model: model},
			},
			candidateConfigs: []pipeline.CandidateConfig{
				{Format: representation.MACSchema, Filtering: linking.None, Provider: provider, Model: model},
				{Format: representation.MACSchema, Filtering: linking.Full, Provider: provider, Model: model},
				{Format: representation.MSchema, Filtering: linking.TableOnly, Provider: provider, Model: model},
				{Format: representation.MSchema, Filtering: linking.Full, Provider: provider, Model: model},
				{Format: representation.DDL, Filtering: linking.Full, Provider: provider, Model: model},
			},
			rewriteRetries: 3,
			defaultFewShot: 3,
		}
	}
}

// TextToSQL converts a natural-language question to SQL and executes it against
// the configured database.
func (n *Text2SQL) TextToSQL(ctx context.Context, question string) (string, error) {
	return n.TextToSQLWithEvidence(ctx, question, "")
}

// TextToSQLWithEvidence converts a question to SQL with an optional evidence/hint.
// The evidence parameter is used by schema linking and candidate generation to
// resolve ambiguous queries (especially useful with the BIRD dataset).
func (n *Text2SQL) TextToSQLWithEvidence(ctx context.Context, question string, evidence string) (string, error) {
	if n.db == nil {
		return "", fmt.Errorf("text2sql: no database configured")
	}
	opts := introspectOpts(n.introspectOpts)
	sqlStr, _, err := n.pipeline.TextToSQLWithEvidence(ctx, question, &dbWrapper{db: n.db, dialect: n.dialect}, *opts, evidence)
	return sqlStr, err
}

// GenerateSQL converts a question to SQL without executing it.
// The caller must provide a pre-introspected schema.
func (n *Text2SQL) GenerateSQL(ctx context.Context, question string, s schema.Schema) (string, error) {
	return n.GenerateSQLWithEvidence(ctx, question, s, "")
}

// GenerateSQLWithEvidence converts a question to SQL with optional evidence,
// without executing the result.
func (n *Text2SQL) GenerateSQLWithEvidence(ctx context.Context, question string, s schema.Schema, evidence string) (string, error) {
	sqlStr, _, err := n.pipeline.GenerateWithEvidence(ctx, question, s, evidence)
	return sqlStr, err
}

// DB returns the underlying database handle.
func (n *Text2SQL) DB() *sql.DB {
	return n.db
}

// Dialect returns the configured SQL dialect.
func (n *Text2SQL) Dialect() string {
	return n.dialect
}

// DialectDB returns n as a pipeline.DialectDB.
func (n *Text2SQL) AsDialectDB() DialectDB {
	return &dbWrapper{db: n.db, dialect: n.dialect}
}

// config holds all configuration for a Text2SQL client.
type config struct {
	db               *sql.DB
	dialect          string
	provider         string
	apiKey           string
	model            string
	selectorProvider string
	selectorModel    string
	baseURL          string
	embeddingType    string
	rewriteRetries   int
	rewrite          *generation.RewriteConfig
	contextTimeout   time.Duration
	introspectOpts   schema.IntrospectOptions
	structuredLogger *logging.Logger
	defaultFewShot   int
	providerKeys     map[string]string
	preset          Preset
	// Flags to track if user explicitly set these values
	rewriteRetriesSet   bool
	defaultFewShotSet   bool
}

type dbWrapper struct {
	db      *sql.DB
	dialect string
}

func (w *dbWrapper) DB() *sql.DB    { return w.db }
func (w *dbWrapper) Dialect() string { return w.dialect }

func introspectOpts(opts schema.IntrospectOptions) *schema.IntrospectOptions {
	if opts.SampleValuesPerColumn == 0 && opts.MaxColumnsPerTable == 0 {
		defaults := schema.DefaultIntrospectOptions()
		return &defaults
	}
	return &opts
}
