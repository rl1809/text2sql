package linking

import (
	"encoding/json"
	"fmt"
	"strings"
)

func ParseLinkResult(content string) (*SchemaLinkResult, error) {
	text := extractJSON(content)
	if text == "" {
		text = content
	}
	text = strings.TrimSpace(text)

	// Unmarshal into map[string]any to handle both []string and "keep_all" values.
	var raw map[string]any
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		fixed := fixJSON(text)
		if err2 := json.Unmarshal([]byte(fixed), &raw); err2 != nil {
			return nil, fmt.Errorf("parse schema link result: %w", err2)
		}
	}

	result := &SchemaLinkResult{
		LinkedTables:  make(map[string]bool),
		LinkedColumns: make(map[string]map[string]bool),
	}
	knownSchemaKeys := map[string]bool{
		"sql": true, "query": true, "answer": true, "reasoning": true,
		"reasoning_steps": true, "analysis": true, "thought": true,
		"explanation": true, "result": true,
	}
	for tbl, cols := range raw {
		// Skip non-schema keys that LLMs sometimes return instead of a table map
		// (e.g., {"sql": "SELECT ..."}). This mirrors the Python reference's
		// defensive behaviour: when the JSON doesn't look like a table map, the
		// caller should fall back to the full schema rather than hallucinating
		// from an empty filter.
		if knownSchemaKeys[strings.ToLower(tbl)] {
			continue
		}
		_, isArr := cols.([]any)
		_, isStr := cols.(string)
		if !isArr && !isStr && cols != nil {
			continue
		}
		result.LinkedTables[tbl] = true

		switch v := cols.(type) {
		case []any:
			// Explicit column list: ["col1", "col2"]
			colSet := make(map[string]bool, len(v))
			for _, c := range v {
				if s, ok := c.(string); ok {
					colSet[s] = true
				}
			}
			result.LinkedColumns[tbl] = colSet
		case string:
			// "keep_all" or other sentinel: include all columns (handled downstream).
			// Mark with an empty column set so the caller knows to keep all columns.
			// Use nil to signal "keep all"; populate with empty map so table is kept.
			result.LinkedColumns[tbl] = nil
		// If cols is nil, numeric, or some other type, skip column-level filtering.
		}
	}
	return result, nil
}

func extractJSON(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.Contains(trimmed, "```json") {
			var sb strings.Builder
			for j := i + 1; j < len(lines); j++ {
				if strings.Contains(lines[j], "```") {
					break
				}
				sb.WriteString(lines[j])
				sb.WriteString("\n")
			}
			return strings.TrimSpace(sb.String())
		}
	}
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			var sb strings.Builder
			for j := i + 1; j < len(lines); j++ {
				if strings.Contains(lines[j], "```") {
					break
				}
				sb.WriteString(lines[j])
				sb.WriteString("\n")
			}
			return strings.TrimSpace(sb.String())
		}
	}
	return s
}

func fixJSON(s string) string {
	s = strings.ReplaceAll(s, "'", `"`)
	s = strings.ReplaceAll(s, ",}", "}")
	s = strings.ReplaceAll(s, ",]", "]")
	s = strings.ReplaceAll(s, "\\n", "")
	s = strings.TrimSpace(s)
	if idx := strings.Index(s, "{"); idx > 0 {
		s = s[idx:]
	}
	if idx := strings.LastIndex(s, "}"); idx >= 0 && idx < len(s)-1 {
		s = s[:idx+1]
	}
	return s
}
