package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/rl1809/text2sql/internal/linking"
	"github.com/rl1809/text2sql/internal/llm"
	"github.com/rl1809/text2sql/internal/representation"
	"github.com/rl1809/text2sql/internal/schema"
)

const pairwiseSystemPrompt = `You are an expert in SQLite query analysis.
You will be given a database schema, a question, and two SQL query candidates (A and B) along with their execution results (first 10 rows).
Your task is to compare these candidates and determine which one produces the most correct and reasonable result based on the given schema, question, and hint.
Return only one letter either "A" or "B".`

type CandidateSelector struct {
	selectorLLM llm.Client
	selectorModel string
	executor    *Executor
	cfg        SelectorConfig
}

func NewCandidateSelector(selectorLLM llm.Client, selectorModel string, executor *Executor, cfg SelectorConfig) *CandidateSelector {
	if selectorModel == "" {
		// Paper used Gemini 1.5 Flash for LLM-based selection (Appendix B.1).
		// Updated to gemini-3.5-flash (June 2026).
		selectorModel = "gemini-3.5-flash"
	}
	return &CandidateSelector{
		selectorLLM:   selectorLLM,
		selectorModel: selectorModel,
		executor:     executor,
		cfg:          cfg,
	}
}

type Candidate struct {
	SQL              string
	ConfigIndex     int
	Format          representation.Format
	FilterLevel     linking.Level
	ExecResult      []map[string]any // pre-executed result for pairwise voting
	Evidence        string            // optional hint/evidence from the BIRD dataset for pairwise prompts
	TablesReferenced []string         // table names referenced in the SQL, used for filtered schema in pairwise prompts
}

type SelectionResult struct {
	SelectedSQL   string
	WinnerIdx    int
	VoteCounts   map[int]int
	UsedLLMSelect bool
}

// Select runs two-stage candidate selection: execution voting then optional LLM pairwise voting.
// The fullSchema is used to generate a filtered M-Schema for each pairwise comparison,
// keeping only the tables referenced by the two candidates being compared.
func (s *CandidateSelector) Select(ctx context.Context, question string, candidates []Candidate, fullSchema schema.Schema) (*SelectionResult, error) {
	if len(candidates) == 0 {
		return nil, fmt.Errorf("no candidates provided")
	}
	if len(candidates) == 1 {
		return &SelectionResult{SelectedSQL: candidates[0].SQL, WinnerIdx: 0, VoteCounts: map[int]int{0: 1}}, nil
	}

	// Pre-execute all candidates so pairwise voting can use results.
	for i := range candidates {
		if s.executor != nil && candidates[i].ExecResult == nil {
			res, err := s.executor.Execute(ctx, candidates[i].SQL)
			if err == nil {
				candidates[i].ExecResult = res
			}
		}
	}

	winnerIdx, votes, err := s.voteByExecution(ctx, candidates)
	if err != nil {
		return nil, fmt.Errorf("execution voting: %w", err)
	}

	maxVotes := 0
	for _, v := range votes {
		if v > maxVotes {
			maxVotes = v
		}
	}

	if !s.needsLLMSelection(len(candidates), maxVotes, votes) {
		return &SelectionResult{SelectedSQL: candidates[winnerIdx].SQL, WinnerIdx: winnerIdx, VoteCounts: votes}, nil
	}

	llmWinner, err := s.llmPairwiseVoting(ctx, question, candidates, fullSchema)
	if err != nil {
		return &SelectionResult{SelectedSQL: candidates[winnerIdx].SQL, WinnerIdx: winnerIdx, VoteCounts: votes}, nil
	}

	return &SelectionResult{SelectedSQL: candidates[llmWinner].SQL, WinnerIdx: llmWinner, VoteCounts: votes, UsedLLMSelect: true}, nil
}

func (s *CandidateSelector) voteByExecution(ctx context.Context, candidates []Candidate) (int, map[int]int, error) {
	if len(candidates) == 0 {
		return -1, nil, fmt.Errorf("no candidates")
	}
	if len(candidates) == 1 {
		return 0, map[int]int{0: 1}, nil
	}

	// Use pre-executed results if available; otherwise execute now.
	type candResult struct {
		idx   int
		result []map[string]any
	}
	var results []candResult
	for i, cand := range candidates {
		if cand.ExecResult != nil && len(cand.ExecResult) > 0 {
			results = append(results, candResult{idx: i, result: cand.ExecResult})
		} else if s.executor != nil {
			res, err := s.executor.Execute(ctx, cand.SQL)
			if err == nil {
				results = append(results, candResult{idx: i, result: res})
			}
		}
	}

	if len(results) == 0 {
		// No executor and no pre-executed results: equal votes.
		votes := make(map[int]int)
		for i := range candidates {
			votes[i] = 1
		}
		return 0, votes, nil
	}

	type resultGroup struct {
		result  []map[string]any
		indices []int
	}
	var groups []resultGroup

	for _, r := range results {
		found := false
		for j := range groups {
			if executionMatch(groups[j].result, r.result) {
				groups[j].indices = append(groups[j].indices, r.idx)
				found = true
				break
			}
		}
		if !found {
			groups = append(groups, resultGroup{result: r.result, indices: []int{r.idx}})
		}
	}

	best := 0
	for i := 1; i < len(groups); i++ {
		if len(groups[i].indices) > len(groups[best].indices) {
			best = i
		}
	}

	votes := make(map[int]int)
	for _, idx := range groups[best].indices {
		votes[idx]++
	}
	return groups[best].indices[0], votes, nil
}

func (s *CandidateSelector) needsLLMSelection(nCandidates, maxVotes int, votes map[int]int) bool {
	if s.cfg.ForceLLMSelectWhenVotes > 0 {
		return maxVotes < s.cfg.ForceLLMSelectWhenVotes
	}
	// Paper's built-in thresholds.
	switch maxVotes {
	case 1:
		return true
	case 2:
		count2 := 0
		for _, v := range votes {
			if v == 2 {
				count2++
			}
		}
		return count2 > 1
	case 3:
		for _, v := range votes {
			if v == 2 {
				return true
			}
		}
		return false
	default:
		return false
	}
}

// llmPairwiseVoting performs bidirectional pairwise comparison.
// For each pair, it builds a filtered M-Schema containing only the tables referenced
// by the two candidates being compared, mirroring the Python selection.py behavior.
// If two candidates have identical execution results, no LLM call is made for that pair.
func (s *CandidateSelector) llmPairwiseVoting(ctx context.Context, question string, candidates []Candidate, fullSchema schema.Schema) (int, error) {
	if len(candidates) < 2 {
		return 0, nil
	}

	// Merge referenced tables for each pair and build a filtered schema.
	type pairSchema struct {
		i      int
		j      int
		schema string
	}
	pairSchemaCh := make(chan pairSchema, len(candidates)*(len(candidates)-1)/2)
	var mergeWg sync.WaitGroup

	for i := 0; i < len(candidates); i++ {
		for j := i + 1; j < len(candidates); j++ {
			mergeWg.Add(1)
			go func(a, b int) {
				defer mergeWg.Done()

				// Merge referenced tables from both candidates.
				tables := make(map[string]bool)
				for _, t := range candidates[a].TablesReferenced {
					tables[t] = true
				}
				for _, t := range candidates[b].TablesReferenced {
					tables[t] = true
				}

				var tableList []string
				for t := range tables {
					tableList = append(tableList, t)
				}

				// Build filtered M-Schema for this pair.
				var schemaText string
				if len(tableList) > 0 {
					filtered := FilterTables(fullSchema, tableList)
					repr := representation.New(representation.MSchema)
					schemaText = repr.Represent(filtered)
				}

				pairSchemaCh <- pairSchema{i: a, j: b, schema: schemaText}
			}(i, j)
		}
	}

	go func() {
		mergeWg.Wait()
		close(pairSchemaCh)
	}()

	pairSchemas := make(map[int]map[int]string)
	for ps := range pairSchemaCh {
		if pairSchemas[ps.i] == nil {
			pairSchemas[ps.i] = make(map[int]string)
		}
		pairSchemas[ps.i][ps.j] = ps.schema
		if pairSchemas[ps.j] == nil {
			pairSchemas[ps.j] = make(map[int]string)
		}
		pairSchemas[ps.j][ps.i] = ps.schema
	}

	// Phase 2: Run all pairwise LLM comparisons in parallel.
	type pairResult struct {
		i     int
		j     int
		winI  bool // true if candidate i wins over j
		winJ  bool // true if candidate j wins over i
	}

	pairResultsCh := make(chan pairResult, len(candidates)*(len(candidates)-1))
	var pairWg sync.WaitGroup

	for i := 0; i < len(candidates); i++ {
		for j := i + 1; j < len(candidates); j++ {
			pairWg.Add(1)
			go func(a, b int) {
				defer pairWg.Done()

				// Skip LLM call if execution results are identical — treat as a draw.
				if executionMatch(candidates[a].ExecResult, candidates[b].ExecResult) {
					return
				}

				pairSchemaText := pairSchemas[a][b]

				// Bidirectional comparison: A vs B and B vs A
				var winI, winJ bool
				w1, err := s.comparePairFiltered(ctx, question, candidates[a], candidates[b], "A", "B", pairSchemaText)
				if err == nil && w1 == "A" {
					winI = true
				}
				w2, err := s.comparePairFiltered(ctx, question, candidates[b], candidates[a], "A", "B", pairSchemaText)
				if err == nil && w2 == "A" {
					winJ = true
				}

				pairResultsCh <- pairResult{i: a, j: b, winI: winI, winJ: winJ}
			}(i, j)
		}
	}

	go func() {
		pairWg.Wait()
		close(pairResultsCh)
	}()

	// Aggregate scores from all pairwise results.
	scores := make([]int, len(candidates))
	resultCount := 0
	for pr := range pairResultsCh {
		resultCount++
		if pr.winI {
			scores[pr.i]++
		}
		if pr.winJ {
			scores[pr.j]++
		}
	}

	// Edge case: if all pairs had identical execution results, no LLM calls were made.
	// All scores remain 0, so we fall back to picking candidate 0.
	if resultCount == 0 {
		return 0, nil
	}

	best := 0
	for i := 1; i < len(scores); i++ {
		if scores[i] > scores[best] {
			best = i
		}
	}
	return best, nil
}

// comparePairFiltered sends one bidirectional comparison to the LLM using a per-pair filtered schema.
func (s *CandidateSelector) comparePairFiltered(ctx context.Context, question string, candA, candB Candidate, labelA, labelB, schemaText string) (string, error) {
	prompt := s.buildPairwisePrompt(question, candA.Evidence, schemaText, candA, candB, labelA, labelB)

	resp, err := s.selectorLLM.Chat(ctx, llm.ChatRequest{
		Model: s.selectorModel,
		Messages: []llm.Message{
			llm.NewSystemMessage(pairwiseSystemPrompt),
			llm.NewUserMessage(prompt),
		},
		Temp: 0,
	})
	if err != nil {
		return "", err
	}
	answer := strings.TrimSpace(resp.Content)
	if strings.HasPrefix(strings.ToUpper(answer), "A") {
		return labelA, nil
	}
	return labelB, nil
}

func (s *CandidateSelector) maxPairwiseResultRows() int {
	if s.cfg.MaxPairwiseResultRows > 0 {
		return s.cfg.MaxPairwiseResultRows
	}
	return 10
}

func (s *CandidateSelector) maxPairwiseResultChars() int {
	if s.cfg.MaxPairwiseResultChars > 0 {
		return s.cfg.MaxPairwiseResultChars
	}
	return 5000
}


// buildPairwisePrompt assembles the user prompt for pairwise LLM comparison,
// mirroring the original N-rep selection.py USER_PROMPT_TEMPLATE.
func (s *CandidateSelector) buildPairwisePrompt(question, evidence, schemaText string, candA, candB Candidate, labelA, labelB string) string {
	maxRows := s.maxPairwiseResultRows()
	maxChars := s.maxPairwiseResultChars()

	var sb strings.Builder

	sb.WriteString("### Database Schema\n")
	if schemaText != "" {
		sb.WriteString(schemaText)
	} else {
		sb.WriteString("(no schema available)")
	}
	sb.WriteString("\n\n### Question\n")
	sb.WriteString(question)
	// Always emit the `### Hint` block, matching the Python reference's
	// USER_PROMPT_TEMPLATE. When no evidence is provided the body is empty,
	// preserving a stable prompt structure for the LLM.
	sb.WriteString("\n\n### Hint\n")
	sb.WriteString(evidence)
	sb.WriteString("\n\n### Candidate ")
	sb.WriteString(labelA)
	sb.WriteString("\n#### SQL:\n```sql\n")
	sb.WriteString(candA.SQL)
	sb.WriteString("\n```\n#### Execution Result (first ")
	sb.WriteString(fmt.Sprintf("%d", maxRows))
	sb.WriteString(" rows):\n")
	sb.WriteString(formatPairwiseResult(candA.ExecResult, maxRows, maxChars))

	sb.WriteString("\n\n### Candidate ")
	sb.WriteString(labelB)
	sb.WriteString("\n#### SQL:\n```sql\n")
	sb.WriteString(candB.SQL)
	sb.WriteString("\n```\n#### Execution Result (first ")
	sb.WriteString(fmt.Sprintf("%d", maxRows))
	sb.WriteString(" rows):\n")
	sb.WriteString(formatPairwiseResult(candB.ExecResult, maxRows, maxChars))

	sb.WriteString("\n\nWhich candidate produces the most correct and reasonable result, ")
	sb.WriteString(labelA)
	sb.WriteString(" or ")
	sb.WriteString(labelB)
	sb.WriteString("? Return only the letter ")
	sb.WriteString(labelA)
	sb.WriteString(" or ")
	sb.WriteString(labelB)
	sb.WriteString(", do not output any other text.")

	return sb.String()
}

// formatPairwiseResult converts execution results into a readable string for the pairwise prompt.
// It limits output to maxRows rows and maxChars total characters,
// mirroring the Python selection.py MAX_RESULT_LENGTH = 5000.
func formatPairwiseResult(rows []map[string]any, maxRows int, maxChars int) string {
	if len(rows) == 0 {
		return "(empty result set)"
	}
	limit := maxRows
	if len(rows) < limit {
		limit = len(rows)
	}
	subset := rows[:limit]

	var sb strings.Builder
	truncated := false
	for i, row := range subset {
		if i > 0 {
			sb.WriteString("\n")
		}
		first := true
		for k, v := range row {
			if !first {
				sb.WriteString(", ")
			}
			sb.WriteString(k)
			sb.WriteString("=")
			if v == nil {
				sb.WriteString("NULL")
			} else {
				sb.WriteString(fmt.Sprintf("%v", v))
			}
			first = false
		}
		if sb.Len() > maxChars {
			truncated = true
			break
		}
	}
	result := sb.String()
	if truncated || len(rows) > maxRows {
		if truncated {
			// Estimate: already over limit, just truncate the string.
			if len(result) > maxChars {
				result = result[:maxChars] + "..."
			}
		} else if len(rows) > maxRows {
			result += fmt.Sprintf("\n... (%d more rows)", len(rows)-maxRows)
		}
	}
	return result
}

// rowKey produces a deterministic string key for a result row,
// using float-tolerant comparison matching the BIRD benchmark's execution_match metric.
func rowKey(row map[string]any) string {
	if len(row) == 0 {
		return "()"
	}
	// Sort keys for deterministic ordering.
	keys := make([]string, 0, len(row))
	for k := range row {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var sb strings.Builder
	sb.WriteString("(")
	for i, k := range keys {
		if i > 0 {
			sb.WriteString(",")
		}
		sb.WriteString(k)
		sb.WriteString("=")
		v := row[k]
		sb.WriteString(valueKey(v))
	}
	sb.WriteString(")")
	return sb.String()
}

// valueKey returns a deterministic string for a value with float tolerance.
// Floats are rounded to 9 significant figures, matching the BIRD benchmark's rel_tol=1e-9.
func valueKey(v any) string {
	if v == nil {
		return "N"
	}
	switch x := v.(type) {
	case float64:
		// Round to 9 significant figures: fmt.Sprintf with %g uses shortest representation
		// with enough precision. Using %.9g ensures 9 significant figures.
		return fmt.Sprintf("%.9g", math.Round(x*1e9)/1e9)
	case float32:
		return fmt.Sprintf("%.9g", math.Round(float64(x)*1e9)/1e9)
	case int:
		return fmt.Sprintf("i:%d", x)
	case int64:
		return fmt.Sprintf("i:%d", x)
	case string:
		return fmt.Sprintf("s:%s", x)
	case bool:
		if x {
			return "b:1"
		}
		return "b:0"
	default:
		data, _ := json.Marshal(x)
		return string(data)
	}
}

// executionMatch returns true if two result sets are equal according to the
// BIRD benchmark's execution match metric: row-wise equality with float
// tolerance (rel_tol=1e-9) for floating-point values.
func executionMatch(a, b []map[string]any) bool {
	if len(a) != len(b) {
		return false
	}
	keysA := normalizeRows(a)
	keysB := normalizeRows(b)
	if len(keysA) != len(keysB) {
		return false
	}
	used := make([]bool, len(keysB))
	for _, ka := range keysA {
		found := false
		for j, kb := range keysB {
			if !used[j] && ka == kb {
				used[j] = true
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// normalizeRows produces a sorted slice of normalized row keys.
func normalizeRows(rows []map[string]any) []string {
	keys := make([]string, len(rows))
	for i, row := range rows {
		keys[i] = rowKey(row)
	}
	sort.Strings(keys)
	return keys
}

func hashResults(rows []map[string]any) string {
	data, _ := json.Marshal(rows)
	return string(data)
}

// ExtractTablesFromSQL returns the set of table names referenced in a SQL query.
// It uses a simple regex approach matching table aliases and identifiers.
func ExtractTablesFromSQL(sql string) []string {
	seen := make(map[string]bool)
	var tables []string

	// Match FROM and JOIN clauses: "FROM table_name" and "JOIN table_name"
	// Also matches "FROM table_name AS alias" and "JOIN table_name AS alias"
	for _, match := range fromPat.FindAllString(sql, -1) {
		parts := strings.Fields(match)
		if len(parts) >= 2 {
			name := normalizeTableName(parts[len(parts)-1])
			if name != "" && !seen[name] {
				seen[name] = true
				tables = append(tables, name)
			}
		}
	}

	// Match subqueries in FROM clause: "(SELECT ... FROM table_name ...)"
	for _, match := range subqPat.FindAllString(sql, -1) {
		for _, name := range extractIdentifiersAfterKeyword(match, "FROM") {
			if name != "" && !seen[name] {
				seen[name] = true
				tables = append(tables, name)
			}
		}
	}

	return tables
}

// Package-level compiled regex for ExtractTablesFromSQL.
var (
	fromPat = regexp.MustCompile(`(?i)\b(?:FROM|JOIN)\s+(?:` + identifierPat + `(?:\s+(?:AS\s+)?` + identifierPat + `)?)`)
	subqPat = regexp.MustCompile(`(?i)\(SELECT\b.*?\bFROM\s+(` + identifierPat + `)`)
)

var identifierPat = `[a-zA-Z_][a-zA-Z0-9_]*|"[^"]+"|'[^']+'`

func normalizeTableName(name string) string {
	name = strings.TrimSpace(name)
	// Remove backtick, single-quote, double-quote wrappers
	name = strings.Trim(name, `"'`)
	// Remove "AS alias" suffix if present (already stripped by Fields above, but be safe)
	name = strings.TrimPrefix(name, "AS ")
	name = strings.TrimSpace(name)
	// Skip common SQL keywords and subquery placeholders
	upper := strings.ToUpper(name)
	if upper == "SELECT" || upper == "" || strings.HasPrefix(upper, "(") {
		return ""
	}
	return name
}

// extractIdentifiersAfterKeyword finds table names appearing after a keyword in a string.
func extractIdentifiersAfterKeyword(s, keyword string) []string {
	upper := strings.ToUpper(s)
	idx := strings.Index(upper, keyword)
	if idx == -1 {
		return nil
	}
	rest := s[idx+len(keyword):]
	parts := strings.Fields(rest)
	var result []string
	for i, p := range parts {
		name := normalizeTableName(p)
		if name == "" {
			continue
		}
		// Stop at comma, ON, WHERE, GROUP, ORDER, LIMIT, etc.
		upper2 := strings.ToUpper(p)
		if upper2 == "ON" || upper2 == "WHERE" || upper2 == "GROUP" || upper2 == "ORDER" || upper2 == "LIMIT" || upper2 == "HAVING" || upper2 == "UNION" || p == "," || upper2 == "INNER" || upper2 == "LEFT" || upper2 == "RIGHT" || upper2 == "CROSS" || upper2 == "NATURAL" {
			break
		}
		result = append(result, name)
		// Only take the first identifier after keyword
		if i == 0 {
			break
		}
	}
	return result
}

// FilterTables returns a new Schema containing only the specified tables.
func FilterTables(s schema.Schema, tables []string) schema.Schema {
	keep := make(map[string]bool)
	for _, t := range tables {
		keep[t] = true
	}
	filtered := make([]schema.Table, 0, len(tables))
	for _, t := range s.Tables {
		if keep[t.Name] {
			filtered = append(filtered, t)
		}
	}
	return schema.Schema{DBName: s.DBName, Tables: filtered}
}
