package pipeline

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/rl1809/text2sql/internal/generation"
	"github.com/rl1809/text2sql/internal/linking"
	"github.com/rl1809/text2sql/internal/logging"
	"github.com/rl1809/text2sql/internal/llm"
	"github.com/rl1809/text2sql/internal/representation"
	"github.com/rl1809/text2sql/internal/retrieval"
	"github.com/rl1809/text2sql/internal/schema"
)

// filterExamplesByFormat returns examples that match the given schema format
// by checking whether the example carries a non-empty schema string for that
// representation. Falls back to the full list when no match is found.
func filterExamplesByFormat(examples []generation.Example, fmt representation.Format) []generation.Example {
	if len(examples) == 0 {
		return examples
	}
	key := retrieval.SchemaKeyForFormat(fmt)
	var filtered []generation.Example
	for _, ex := range examples {
		if s, ok := ex.Schemas[key]; ok && s != "" {
			filtered = append(filtered, ex)
			continue
		}
		if ex.Schema != "" {
			filtered = append(filtered, ex)
		}
	}
	if len(filtered) == 0 {
		return examples
	}
	return filtered
}

// applyExampleSchema picks the matching schema string for each example based
// on the candidate's representation format and stores it in ex.Schema. This is
// the per-candidate override step that complements filterExamplesByFormat.
func applyExampleSchema(examples []generation.Example, fmt representation.Format) []generation.Example {
	if len(examples) == 0 {
		return examples
	}
	key := retrieval.SchemaKeyForFormat(fmt)
	out := make([]generation.Example, len(examples))
	for i, ex := range examples {
		if s, ok := ex.Schemas[key]; ok && s != "" {
			ex.Schema = s
		}
		out[i] = ex
	}
	return out
}

// Pipeline is the core N-rep text-to-SQL pipeline.
type Pipeline struct {
	cfg       Config
	selector  *CandidateSelector
	retriever RetrievalRetriever
}

// RetrievalRetriever defines the interface for few-shot retrieval.
type RetrievalRetriever interface {
	Index(examples []generation.Example) error
	Query(question string, topK int) ([]generation.Example, error)
}

// NewPipeline creates a new N-rep pipeline.
func NewPipeline(cfg Config) *Pipeline {
	if cfg.SelectorLLM == nil {
		cfg.SelectorLLM = cfg.LLM
	}
	if cfg.SelectorModel == "" {
		cfg.SelectorModel = "gemini-3.5-flash"
	}
	return &Pipeline{
		cfg:       cfg,
		selector:  NewCandidateSelector(cfg.SelectorLLM, cfg.SelectorModel, cfg.Executor, cfg.SelectorConfig),
		retriever: cfg.Retriever,
	}
}

// Generate runs the full N-rep pipeline.
// The evidence parameter provides optional hints/evidence (e.g., from the BIRD dataset)
// that are passed to both schema linking and candidate generation for better accuracy.
func (p *Pipeline) Generate(ctx context.Context, question string, s schema.Schema) (string, *SelectionResult, error) {
	return p.GenerateWithEvidence(ctx, question, s, "")
}

// GenerateWithEvidence runs the full N-rep pipeline with an evidence/hint string.
// The evidence is passed to schema linking (to resolve ambiguous queries) and
// forwarded to the candidate selector for pairwise comparison.
func (p *Pipeline) GenerateWithEvidence(ctx context.Context, question string, s schema.Schema, evidence string) (string, *SelectionResult, error) {
	if p.cfg.ContextTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, p.cfg.ContextTimeout)
		defer cancel()
	}

	start := time.Now()
	p.stage("start", logging.LevelInfo, "question", question, "schema_tables", len(s.Tables))

	// Step 1: Run schema linking (parallel per format).
	linkStart := time.Now()
	p.stage("schema_linking_start", logging.LevelInfo,
		"candidate_count", len(p.cfg.SchemaLinkCandidates),
		"question", truncate(question, 80),
	)

	linkResults, err := p.runSchemaLinking(ctx, question, s, evidence)
	linkDur := time.Since(linkStart)
	if err != nil {
		p.stage("schema_linking_end", logging.LevelError,
			"status", "failed",
			"error", err.Error(),
			"duration_ms", linkDur.Milliseconds(),
		)
		return "", nil, fmt.Errorf("schema linking: %w", err)
	}

	successLinks := len(linkResults.LinkResults)
	p.stage("schema_linking_end", logging.LevelInfo,
		"status", "ok",
		"successful_linkers", successLinks,
		"total_linkers", len(p.cfg.SchemaLinkCandidates),
		"duration_ms", linkDur.Milliseconds(),
	)

	// Step 2: Retrieve few-shot examples (if retriever is configured).
	fewShot := p.cfg.FewShotExamples
	if p.retriever != nil {
		examples, err := p.retriever.Query(question, p.cfg.DefaultFewShotCount)
		if err == nil {
			fewShot = examples
		}
	}
	if fewShot == nil {
		fewShot = p.cfg.FewShotExamples
	}
	p.stage("fewshot_resolved", logging.LevelDebug,
		"count", len(fewShot),
		"source", sourceOf(fewShot, p.retriever != nil),
	)

	// Step 3: Generate SQL candidates (parallel per config).
	candStart := time.Now()
	p.stage("candidate_generation_start", logging.LevelInfo,
		"config_count", len(p.cfg.CandidateConfigs),
	)

	candidates, err := p.runCandidateGeneration(ctx, question, s, linkResults, fewShot, evidence)
	candDur := time.Since(candStart)
	if err != nil {
		p.stage("candidate_generation_end", logging.LevelError,
			"status", "failed",
			"error", err.Error(),
			"duration_ms", candDur.Milliseconds(),
		)
		return "", nil, fmt.Errorf("candidate generation: %w", err)
	}

	p.stage("candidate_generation_end", logging.LevelInfo,
		"status", "ok",
		"candidate_count", len(candidates),
		"duration_ms", candDur.Milliseconds(),
	)

	if len(candidates) == 0 {
		p.stage("pipeline_end", logging.LevelError,
			"status", "no_candidates",
			"duration_ms", time.Since(start).Milliseconds(),
		)
		return "", nil, fmt.Errorf("no valid SQL candidates generated")
	}

	// Step 4: Two-stage candidate selection.
	selStart := time.Now()
	p.stage("selection_start", logging.LevelInfo,
		"candidate_count", len(candidates),
	)

	result, err := p.selector.Select(ctx, question, candidates, s)
	selDur := time.Since(selStart)
	if err != nil {
		p.stage("selection_end", logging.LevelError,
			"status", "failed",
			"error", err.Error(),
			"duration_ms", selDur.Milliseconds(),
		)
		return "", nil, fmt.Errorf("candidate selection: %w", err)
	}

	p.stage("selection_end", logging.LevelInfo,
		"status", "ok",
		"winner_idx", result.WinnerIdx,
		"used_llm_select", result.UsedLLMSelect,
		"vote_counts", result.VoteCounts,
		"duration_ms", selDur.Milliseconds(),
	)

	p.stage("pipeline_end", logging.LevelInfo,
		"status", "ok",
		"winner_idx", result.WinnerIdx,
		"total_duration_ms", time.Since(start).Milliseconds(),
		"question", truncate(question, 80),
	)

	return result.SelectedSQL, result, nil
}

// stage emits a structured log entry when a logger is configured.
func (p *Pipeline) stage(name string, level logging.Level, args ...any) {
	// Build the legacy logger message from key-value pairs
	if p.cfg.Logger != nil {
		// Build a format string and args for the legacy logger
		var format strings.Builder
		format.WriteString("[")
		format.WriteString(name)
		format.WriteString("] ")
		logArgs := make([]any, 0, len(args))
		for i := 0; i+1 < len(args); i += 2 {
			if i > 0 {
				format.WriteString(", ")
			}
			format.WriteString(fmt.Sprintf("%v=", args[i]))
			format.WriteString("%v")
			logArgs = append(logArgs, args[i+1])
		}
		p.cfg.Logger(format.String(), logArgs...)
	}

	if p.cfg.StructuredLogger == nil {
		return
	}
	attrs := make([]slog.Attr, 0, len(args)/2+1)
	attrs = append(attrs, slog.String("stage", name))
	for i := 0; i+1 < len(args); i += 2 {
		attrs = append(attrs, slog.Any(fmt.Sprintf("%v", args[i]), args[i+1]))
	}
	lg := p.cfg.StructuredLogger.Logger()
	lg.LogAttrs(nil, level, "", attrs...)
}

// logf is a nil-safe legacy logger invocation for backwards compatibility.
func (p *Pipeline) logf(format string, args ...any) {
	if p.cfg.Logger != nil {
		p.cfg.Logger(format, args...)
	}
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

func sourceOf(examples []generation.Example, hasRetriever bool) string {
	if len(examples) > 0 {
		return "retriever"
	}
	return "static"
}

// SchemaLinkOutput holds the results of schema linking across all formats.
type SchemaLinkOutput struct {
	// LinkResults keyed by schema link config index.
	LinkResults map[int]*linking.SchemaLinkResult
	// Representations keyed by schema link config index.
	Representations map[int]string
}

// runSchemaLinking runs schema linking in parallel across all schema link candidates.
func (p *Pipeline) runSchemaLinking(ctx context.Context, question string, s schema.Schema, evidence string) (*SchemaLinkOutput, error) {
	if len(p.cfg.SchemaLinkCandidates) == 0 {
		return &SchemaLinkOutput{
			LinkResults:     map[int]*linking.SchemaLinkResult{},
			Representations: map[int]string{},
		}, nil
	}

	var retrievedEx []linking.FewShotExample
	if p.retriever != nil {
		retrieved, err := p.retriever.Query(question, p.cfg.DefaultFewShotCount)
		if err == nil && len(retrieved) > 0 {
			retrievedEx = make([]linking.FewShotExample, 0, len(retrieved))
			for _, ex := range retrieved {
				retrievedEx = append(retrievedEx, linking.FewShotExample{
					Question:   ex.Question,
					SchemaText: ex.Schema,
					Evidence:   ex.Evidence,
					Expected:   nil,
				})
			}
		}
	}

	type result struct {
		idx  int
		link *linking.SchemaLinkResult
		repr string
		err  error
	}

	resultCh := make(chan result, len(p.cfg.SchemaLinkCandidates))
	var wg sync.WaitGroup

	wg.Add(len(p.cfg.SchemaLinkCandidates))
	for i, cfg := range p.cfg.SchemaLinkCandidates {
		go func(idx int, c SchemaLinkConfig) {
			defer wg.Done()

			examples := linking.GetSchemaLinkExamplesForFormat(linking.SchemaFormat(c.Format))
			if len(retrievedEx) > 0 {
				merged := make([]linking.FewShotExample, 0, len(examples)+len(retrievedEx))
				merged = append(merged, examples...)
				merged = append(merged, retrievedEx...)
				examples = merged
			}

			repr := representation.New(c.Format)
			schemaText := repr.Represent(s)

			client := p.cfg.GetClient(c.Provider, c.Model)
			linker := linking.NewSchemaLinker(client, c.Model, c.Format, examples)
			link, err := linker.LinkWithEvidence(ctx, question, s, c.Format, evidence,
				linking.WithTimeout(c.Timeout))

			resultCh <- result{idx: idx, link: link, repr: schemaText, err: err}
		}(i, cfg)
	}
	wg.Wait()
	close(resultCh)

	out := &SchemaLinkOutput{
		LinkResults:     make(map[int]*linking.SchemaLinkResult),
		Representations: make(map[int]string),
	}
	var linkErrs []error
	for r := range resultCh {
		if r.err != nil {
			linkErrs = append(linkErrs, r.err)
			p.stage("schema_linker_error", logging.LevelWarn,
				"index", r.idx,
				"error", r.err.Error(),
			)
			continue
		}
		out.LinkResults[r.idx] = r.link
		out.Representations[r.idx] = r.repr
	}

	if len(out.LinkResults) == 0 && len(linkErrs) > 0 {
		p.stage("all_linkers_failed", logging.LevelWarn,
			"error_count", len(linkErrs),
			"first_error", linkErrs[0].Error(),
		)
	}
	return out, nil
}

// runCandidateGeneration generates SQL candidates in parallel.
func (p *Pipeline) runCandidateGeneration(
	ctx context.Context,
	question string,
	s schema.Schema,
	linkOutput *SchemaLinkOutput,
	fewShot []generation.Example,
	evidence string,
) ([]Candidate, error) {
	if len(p.cfg.CandidateConfigs) == 0 {
		return nil, fmt.Errorf("no candidate configs")
	}

	linkResults := make(map[representation.Format]*linking.SchemaLinkResult)
	for idx, lr := range linkOutput.LinkResults {
		if idx < 0 || idx >= len(p.cfg.SchemaLinkCandidates) {
			continue
		}
		linkResults[p.cfg.SchemaLinkCandidates[idx].Format] = lr
	}

	// Respect NumCandidates config: limit the number of candidate configs to generate.
	numCandidates := len(p.cfg.CandidateConfigs)
	if p.cfg.SelectorConfig.NumCandidates > 0 && p.cfg.SelectorConfig.NumCandidates < numCandidates {
		numCandidates = p.cfg.SelectorConfig.NumCandidates
	}

	linkCfgByFormat := make(map[representation.Format]SchemaLinkConfig, len(p.cfg.SchemaLinkCandidates))
	for _, lc := range p.cfg.SchemaLinkCandidates {
		linkCfgByFormat[lc.Format] = lc
	}

	for _, cfg := range p.cfg.CandidateConfigs {
		if _, ok := linkResults[cfg.Format]; !ok {
			var client llm.Client
			var model string
			if lc, has := linkCfgByFormat[cfg.Format]; has {
				client = p.cfg.GetClient(lc.Provider, lc.Model)
				model = lc.Model
			} else {
				client = p.cfg.LLM
				model = "default"
			}
			linker := linking.NewSchemaLinker(client, model, cfg.Format, nil)
			lr, err := linker.LinkWithEvidence(ctx, question, s, cfg.Format, evidence,
				linking.WithTimeout(cfg.Timeout))
			if err == nil {
				linkResults[cfg.Format] = lr
			}
		}
	}

	type candidateResult struct {
		idx  int
		cand *Candidate
		err  error
	}

	resultCh := make(chan candidateResult, numCandidates)
	var wg sync.WaitGroup

	wg.Add(numCandidates)
	for i, c := range p.cfg.CandidateConfigs[:numCandidates] {
		go func(idx int, cfg CandidateConfig) {
			defer wg.Done()

			filteredSchema := s
			filteredSchema, _ = applyLinkResult(idx, filteredSchema, s, c, linkResults)

			repr := representation.New(cfg.Format)
			schemaText := repr.Represent(filteredSchema)

			client := p.cfg.GetClient(cfg.Provider, cfg.Model)

			filteredFewShot := filterExamplesByFormat(fewShot, cfg.Format)
			filteredFewShot = applyExampleSchema(filteredFewShot, cfg.Format)

			var genOpts []generation.GeneratorOption
			if cfg.Temperature != 0 {
				genOpts = append(genOpts, generation.WithTemperature(cfg.Temperature))
			}
			if cfg.MaxTokens != 0 {
				genOpts = append(genOpts, generation.WithMaxTokens(cfg.MaxTokens))
			}
			var timeout time.Duration
			if cfg.Timeout != 0 {
				timeout = cfg.Timeout
			} else if p.cfg.ContextTimeout > 0 {
				timeout = p.cfg.ContextTimeout
			}
			if timeout > 0 {
				genOpts = append(genOpts, generation.WithTimeout(timeout))
			}

			var sql string
			if p.cfg.Executor != nil && p.cfg.RewriteMaxRetries > 0 {
				rewriteCfg := generation.DefaultRewriteConfig(p.cfg.Executor)
				if p.cfg.Rewrite != nil {
					rewriteCfg = *p.cfg.Rewrite
				} else {
					rewriteCfg.MaxRetries = p.cfg.RewriteMaxRetries
				}
				gen := generation.NewCandidateGeneratorWithRewrite(client, cfg.Model, filteredFewShot, rewriteCfg, p.cfg.Dialect)
				gen.Apply(genOpts...)
				gen.SetMultiTurn(true)
				gen.SetCoT(cfg.CoT)
				result, err := gen.GenerateWithRewrite(ctx, question, filteredSchema, schemaText, evidence)
				if err != nil {
					resultCh <- candidateResult{idx: idx, err: err}
					return
				}
				sql = result.SQL
			} else {
				gen := generation.NewCandidateGenerator(client, cfg.Model, filteredFewShot, p.cfg.Dialect)
				gen.Apply(genOpts...)
				gen.SetMultiTurn(true)
				gen.SetCoT(cfg.CoT)
				var err error
				sql, err = gen.Generate(ctx, question, filteredSchema, schemaText, evidence)
				if err != nil {
					resultCh <- candidateResult{idx: idx, err: err}
					return
				}
			}

			var execResult []map[string]any
			if p.cfg.Executor != nil {
				rows, execErr := p.cfg.Executor.Execute(ctx, sql)
				if execErr == nil {
					execResult = rows
				}
			}

			candidateEvidence := evidence
			if candidateEvidence == "" && len(filteredFewShot) > 0 && filteredFewShot[0].Evidence != "" {
				candidateEvidence = filteredFewShot[0].Evidence
			}

			resultCh <- candidateResult{
				idx: idx,
				cand: &Candidate{
					SQL:              sql,
					ConfigIndex:      idx,
					Format:           cfg.Format,
					FilterLevel:      cfg.Filtering,
					ExecResult:       execResult,
					Evidence:         candidateEvidence,
					TablesReferenced: ExtractTablesFromSQL(sql),
				},
			}
		}(i, c)
	}
	wg.Wait()
	close(resultCh)

	var candidates []Candidate
	var genErrs []error
	for cr := range resultCh {
		if cr.err != nil {
			genErrs = append(genErrs, cr.err)
			p.stage("candidate_error", logging.LevelWarn,
				"index", cr.idx,
				"error", cr.err.Error(),
			)
			continue
		}
		candidates = append(candidates, *cr.cand)
	}

	if len(candidates) == 0 && len(genErrs) > 0 {
		return nil, genErrs[0]
	}
	return candidates, nil
}

// applyLinkResult applies the link result for cfg to the schema, with a fallback
// when the linker produced an empty result.
func applyLinkResult(idx int, filteredSchema, fullSchema schema.Schema, cfg CandidateConfig, linkResults map[representation.Format]*linking.SchemaLinkResult) (schema.Schema, bool) {
	lr, ok := linkResults[cfg.Format]
	if !ok {
		return filteredSchema, false
	}
	filtered := cfg.Filtering.Apply(filteredSchema, *lr)
	if len(filtered.Tables) == 0 && len(fullSchema.Tables) > 0 {
		return fullSchema, false
	}
	return filtered, true
}

// DialectDB is implemented by database wrappers that expose the dialect.
type DialectDB interface {
	DB() *sql.DB
	Dialect() string
}

// TextToSQL is a convenience method that runs introspection then the full pipeline.
func (p *Pipeline) TextToSQL(ctx context.Context, question string, db DialectDB, opts schema.IntrospectOptions) (string, *SelectionResult, error) {
	return p.TextToSQLWithEvidence(ctx, question, db, opts, "")
}

// TextToSQLWithEvidence runs introspection then the full pipeline with an optional evidence string.
func (p *Pipeline) TextToSQLWithEvidence(ctx context.Context, question string, db DialectDB, opts schema.IntrospectOptions, evidence string) (string, *SelectionResult, error) {
	s, err := schema.Introspect(ctx, db.DB(), db.Dialect(), opts)
	if err != nil {
		return "", nil, fmt.Errorf("introspect: %w", err)
	}
	return p.GenerateWithEvidence(ctx, question, *s, evidence)
}

// countLinkedCols counts the total number of columns marked across all tables.
func countLinkedCols(m map[string]map[string]bool) int {
	n := 0
	for _, cols := range m {
		n += len(cols)
	}
	return n
}

// countAllCols sums the column counts across all tables.
func countAllCols(tables []schema.Table) int {
	n := 0
	for _, t := range tables {
		n += len(t.Columns)
	}
	return n
}
