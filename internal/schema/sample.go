package schema

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

const (
	// maxSampleLenDiscard is the maximum length before a sample value is discarded entirely.
	maxSampleLenDiscard = 50
	// maxSampleLenReduce is the maximum length before a sample value is reduced to 1 example.
	maxSampleLenReduce = 20
)

// extractSampleValues populates SampleValues for text-like and number columns.
// It applies type-aware filtering matching the Python N-rep implementation:
//   - Date/time types: at most 1 example
//   - Strings > 50 chars: discarded entirely (no samples)
//   - Strings > 20 chars: at most 1 example
//   - Otherwise: up to `limit` examples (default 3)
func extractSampleValues(ctx context.Context, db *sql.DB, tbl string, cols []Column, limit int) {
	safeTbl := strings.ReplaceAll(tbl, `"`, `""`)

	for i := range cols {
		col := &cols[i]
		typ := strings.ToUpper(col.Type)

		// Only sample text-like and numeric columns
		if !strings.Contains(typ, "TEXT") && !strings.Contains(typ, "CHAR") &&
			!strings.Contains(typ, "INT") && !strings.Contains(typ, "REAL") &&
			!strings.Contains(typ, "FLOAT") && !strings.Contains(typ, "DOUBLE") &&
			!strings.Contains(typ, "DECIMAL") && !strings.Contains(typ, "NUMERIC") {
			continue
		}

		isDateTime := strings.ContainsAny(typ, "DATE") || strings.ContainsAny(typ, "TIME") || strings.Contains(typ, "TIMESTAMP")

		safeCol := strings.ReplaceAll(col.Name, `"`, `""`)
		query := fmt.Sprintf(`SELECT DISTINCT "%s" FROM "%s" WHERE "%s" IS NOT NULL AND "%s" != '' LIMIT %d`,
			safeCol, safeTbl, safeCol, safeCol, limit)

		rows, err := db.QueryContext(ctx, query)
		if err != nil {
			continue
		}

		// Collect all non-empty values first, then apply filters.
		var rawValues []string
		for rows.Next() {
			var val string
			if err := rows.Scan(&val); err != nil {
				break
			}
			if val != "" {
				rawValues = append(rawValues, val)
			}
		}
		rows.Close()

		if len(rawValues) == 0 {
			continue
		}

		if isDateTime {
			// Date/time: keep only the first example.
			col.SampleValues = rawValues[:1]
			continue
		}

		// Filter by string length.
		var filtered []string
		for _, val := range rawValues {
			if len(val) > maxSampleLenDiscard {
				// Too long: discard entirely.
				filtered = nil
				break
			}
			if len(val) > maxSampleLenReduce {
				// Long but acceptable: keep only the first.
				if len(filtered) == 0 {
					filtered = append(filtered, val)
				}
			} else {
				filtered = append(filtered, val)
				if len(filtered) >= limit {
					break
				}
			}
		}

		col.SampleValues = filtered
	}
}
