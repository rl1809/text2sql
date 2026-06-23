package generation

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/rl1809/text2sql/internal/llm"
	"github.com/rl1809/text2sql/internal/schema"
)

// GeneratorOption configures a CandidateGenerator after construction.
type GeneratorOption func(*CandidateGenerator)

// WithTemperature sets the sampling temperature for generation calls.
// The default (0.0) produces deterministic output suitable for SQL generation.
func WithTemperature(t float32) GeneratorOption {
	return func(g *CandidateGenerator) { g.temperature = t }
}

// WithMaxTokens sets the maximum number of tokens to generate.
// A value of 0 means no limit (provider default).
func WithMaxTokens(m int) GeneratorOption {
	return func(g *CandidateGenerator) { g.maxTokens = m }
}

// WithTimeout sets a per-call deadline for generation calls.
// A value of 0 means no deadline (use context cancellation instead).
func WithTimeout(d time.Duration) GeneratorOption {
	return func(g *CandidateGenerator) { g.timeout = d }
}

// RewriteConfig controls the SQL rewrite/retry behavior.
type RewriteConfig struct {
	// Executor is used to validate generated SQL before returning.
	// If nil, rewrite retry is skipped.
	Executor SQLExecutor
	// MaxRetries is the maximum number of rewrite attempts for empty/NULL results.
	MaxRetries int
}

// SQLExecutor is the interface needed for rewrite validation.
type SQLExecutor interface {
	Execute(ctx context.Context, sql string) ([]map[string]any, error)
}

// DefaultRewriteConfig returns a sensible default (3 retries, matching the paper).
func DefaultRewriteConfig(executor SQLExecutor) RewriteConfig {
	return RewriteConfig{
		Executor:   executor,
		MaxRetries: 3,
	}
}

// CandidateGenerator generates SQL candidates from a schema representation.
type CandidateGenerator struct {
	client      llm.Client
	model       string
	examples    []Example
	dialect     string
	rewrite     RewriteConfig
	useMultiTurn bool
	useCoT      bool
	temperature  float32
	maxTokens    int
	timeout      time.Duration
}

// NewCandidateGenerator creates a new SQL candidate generator using the given dialect.
// dialect must be one of: "sqlite", "mysql", "postgres". Defaults to "sqlite".
func NewCandidateGenerator(client llm.Client, model string, examples []Example, dialect string) *CandidateGenerator {
	return &CandidateGenerator{
		client:   client,
		model:    model,
		examples: examples,
		dialect:  normalizeDialect(dialect),
	}
}

// NewCandidateGeneratorWithRewrite creates a generator with rewrite/retry support.
func NewCandidateGeneratorWithRewrite(client llm.Client, model string, examples []Example, cfg RewriteConfig, dialect string) *CandidateGenerator {
	return &CandidateGenerator{
		client:   client,
		model:    model,
		examples: examples,
		dialect:  normalizeDialect(dialect),
		rewrite:  cfg,
	}
}

// Apply applies functional options to the generator.
func (g *CandidateGenerator) Apply(opts ...GeneratorOption) {
	for _, opt := range opts {
		opt(g)
	}
}

// SetDialect changes the SQL dialect after construction.
func (g *CandidateGenerator) SetDialect(dialect string) {
	g.dialect = normalizeDialect(dialect)
}

// SetMultiTurn enables multi-turn conversation format for few-shot prompting.
// When enabled, examples are provided as user→assistant message pairs rather than
// inline in a single user message. This matches the Python N-rep implementation
// and is generally more effective for LLM few-shot learning.
func (g *CandidateGenerator) SetMultiTurn(enabled bool) {
	g.useMultiTurn = enabled
}

// SetCoT enables or disables chain-of-thought prompting for SQL generation.
// When enabled (default), the CoT system prompt is used, requiring the model to
// explain its reasoning before outputting the SQL. When disabled, the paper-accurate
// prompt (no CoT) is used, producing only the SQL code block.
func (g *CandidateGenerator) SetCoT(enabled bool) {
	g.useCoT = enabled
}

// Generate produces a SQL candidate for the given question using the provided schema.
// evidence is passed to multi-turn prompting for the actual question's hint.
func (g *CandidateGenerator) Generate(ctx context.Context, question string, s schema.Schema, schemaText, evidence string) (string, error) {
	var msgs []llm.Message

	switch {
	case g.useMultiTurn && len(g.examples) > 0:
		// Multi-turn: user→assistant pairs with few-shot examples.
		msgs = FormatGenerationPromptMultiTurn(question, schemaText, g.examples, evidence, g.dialect)
	case g.useCoT:
		// Single-turn with CoT system prompt.
		systemPrompt := systemPromptFor(g.dialect)
		userPrompt := FormatGenerationUserPrompt(question, schemaText, g.examples, g.dialect)
		msgs = []llm.Message{
			llm.NewSystemMessage(systemPrompt),
			llm.NewUserMessage(userPrompt),
		}
	default:
		// Single-turn without CoT: paper-accurate prompt (no chain-of-thought).
		systemPrompt := paperSystemPromptFor(g.dialect)
		userPrompt := FormatGenerationUserPrompt(question, schemaText, g.examples, g.dialect)
		msgs = []llm.Message{
			llm.NewSystemMessage(systemPrompt),
			llm.NewUserMessage(userPrompt),
		}
	}

	temp := g.temperature
	if temp == 0 {
		temp = 0 // preserve explicit zero
	}
	resp, err := g.client.Chat(ctx, llm.ChatRequest{
		Model:    g.model,
		Messages: msgs,
		Temp:     temp,
		MaxTokens: g.maxTokens,
		Timeout:  g.timeout,
	})
	if err != nil {
		return "", fmt.Errorf("generate SQL: %w", err)
	}

	sql, err := ExtractSQL(resp.Content)
	if err != nil {
		return "", fmt.Errorf("parse SQL from response: %w", err)
	}
	return sql, nil
}

// GenerateWithRewrite generates a SQL candidate and retries with rewrite prompts
// when execution returns an empty result set or all-NULL values.
// evidence is passed to multi-turn prompting for the actual question's hint.
func (g *CandidateGenerator) GenerateWithRewrite(ctx context.Context, question string, s schema.Schema, schemaText, evidence string) (RewriteResult, error) {
	if g.rewrite.Executor == nil || g.rewrite.MaxRetries <= 0 {
		sql, err := g.Generate(ctx, question, s, schemaText, evidence)
		return RewriteResult{SQL: sql, Rewritten: false, Attempts: 1}, err
	}

	var lastSQL string
	var lastExecErr string

	temp := g.temperature
	if temp == 0 {
		temp = 0
	}
	for attempt := 0; attempt <= g.rewrite.MaxRetries; attempt++ {
		var msgs []llm.Message

		if attempt == 0 {
			if g.useMultiTurn && len(g.examples) > 0 {
				// Multi-turn: user→assistant pairs with few-shot examples.
				msgs = FormatGenerationPromptMultiTurn(question, schemaText, g.examples, evidence, g.dialect)
			} else {
				// Single-turn: pick system prompt based on useCoT flag.
				systemPrompt := systemPromptFor(g.dialect)
				if !g.useCoT {
					systemPrompt = paperSystemPromptFor(g.dialect)
				}
				userPrompt := FormatGenerationUserPrompt(question, schemaText, g.examples, g.dialect)
				msgs = []llm.Message{
					llm.NewSystemMessage(systemPrompt),
					llm.NewUserMessage(userPrompt),
				}
			}
		} else {
			prompt := FormatRewritePrompt(question, schemaText, lastSQL, lastExecErr, lastExecErr == "", false, g.dialect)
			systemMsg := rewriteSystemPromptFor(g.dialect)
			msgs = []llm.Message{
				llm.NewSystemMessage(systemMsg),
				llm.NewUserMessage(prompt),
			}
		}

		resp, err := g.client.Chat(ctx, llm.ChatRequest{
			Model: g.model,
			Messages: msgs,
			Temp:     temp,
			MaxTokens: g.maxTokens,
			Timeout:  g.timeout,
		})
		if err != nil {
			return RewriteResult{SQL: lastSQL, Rewritten: attempt > 0, Attempts: attempt + 1}, err
		}

		sql, err := ExtractSQL(resp.Content)
		if err != nil {
			return RewriteResult{SQL: lastSQL, Rewritten: attempt > 0, Attempts: attempt + 1}, fmt.Errorf("parse SQL from response: %w", err)
		}

		// Validate by execution.
		rows, execErr := g.rewrite.Executor.Execute(ctx, sql)
		if execErr != nil {
			// Execution error (syntax/constraint): include the error message in the next rewrite prompt.
			lastSQL = sql
			lastExecErr = execErr.Error()
			continue
		}

		// Check for empty or all-"empty" results (nil, 0, 0.0, "", []).
		resultEmpty := len(rows) == 0
		resultAllEmpty := allValuesEmpty(rows)

		if resultEmpty || resultAllEmpty {
			// Empty/all-NULL: retry with rewrite prompt (no exec error message).
			lastSQL = sql
			lastExecErr = ""
			continue
		}

		// Good result.
		return RewriteResult{SQL: sql, Rewritten: attempt > 0, Attempts: attempt + 1}, nil
	}

	return RewriteResult{SQL: lastSQL, Rewritten: true, Attempts: g.rewrite.MaxRetries + 1}, nil
}

// allValuesEmpty returns true if every row contains only "empty" values.
// This matches the Python reference's check_need_rewrite: the result is considered
// bad (triggers rewrite) if it is empty, or if all values are nil, "", [], 0, or 0.0.
func allValuesEmpty(rows []map[string]any) bool {
	if len(rows) == 0 {
		return true
	}
	for _, row := range rows {
		for _, v := range row {
			if !isEmptyValue(v) {
				return false
			}
		}
	}
	return true
}

// isEmptyValue returns true if v is considered an "empty" result value.
// Matches the Python: nil, "", [], 0, 0.0 are all treated as empty/non-informative.
func isEmptyValue(v any) bool {
	if v == nil {
		return true
	}
	switch x := v.(type) {
	case float64:
		return x == 0
	case float32:
		return x == 0
	case int:
		return x == 0
	case int64:
		return x == 0
	case string:
		return x == ""
	case []any:
		return len(x) == 0
	default:
		return false
	}
}

// ErrNoSQLFound is returned when no SQL could be extracted from the LLM response.
var ErrNoSQLFound = errors.New("generation: no SQL code block found in response")

// ExtractSQL extracts the SQL query from an LLM response that contains markdown code fences.
func ExtractSQL(content string) (string, error) {
	content = strings.TrimSpace(content)

	// Pattern 1: ```sql ... ```
	sqlBlock := extractCodeBlock(content, "sql")
	if sqlBlock != "" {
		return strings.TrimSpace(sqlBlock), nil
	}

	// Pattern 2: ``` ... ``` (no language tag)
	sqlBlock = extractCodeBlock(content, "")
	if sqlBlock != "" {
		return strings.TrimSpace(sqlBlock), nil
	}

	// Pattern 3: plain SQL (no code fences) — try to find SELECT statement
	sqlBlock = extractBareSQL(content)
	if sqlBlock != "" {
		return strings.TrimSpace(sqlBlock), nil
	}

	return "", fmt.Errorf("%w: response did not contain a SQL code block", ErrNoSQLFound)
}

// extractCodeBlock finds a fenced code block with the given language and returns its content.
func extractCodeBlock(s, lang string) string {
	openPat := "```"
	if lang != "" {
		openPat = "```" + lang
	}
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, openPat) {
			var sb strings.Builder
			for j := i + 1; j < len(lines); j++ {
				if strings.HasPrefix(strings.TrimSpace(lines[j]), "```") {
					break
				}
				sb.WriteString(lines[j])
				sb.WriteString("\n")
			}
			return strings.TrimSpace(sb.String())
		}
	}
	return ""
}

// extractBareSQL tries to extract SQL from text without code fences.
func extractBareSQL(s string) string {
	// Look for SELECT (case-insensitive)
	upper := strings.ToUpper(s)
	idx := strings.Index(upper, "SELECT")
	if idx == -1 {
		return ""
	}
	return strings.TrimSpace(s[idx:])
}

// NormalizeSQL removes extra whitespace and normalizes a SQL string for comparison.
func NormalizeSQL(sql string) string {
	// Collapse multiple spaces/newlines
	re := regexp.MustCompile(`[\t ]+`)
	s := re.ReplaceAllString(sql, " ")
	s = strings.ReplaceAll(s, "\t", " ")
	// Remove leading/trailing whitespace per line
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	// Remove empty lines
	var cleaned []string
	for _, l := range lines {
		if l != "" {
			cleaned = append(cleaned, l)
		}
	}
	s = strings.Join(cleaned, " ")
	return strings.TrimSpace(s)
}
