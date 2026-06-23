package representation

import (
	"fmt"
	"strings"

	"github.com/rl1809/text2sql/internal/schema"
)

// macSchemaRepresenter produces the MAC-Schema format from MAC-SQL.
// Example:
//   # Table: account
//   [(account_id, account id.),
//    (district_id, location of branch.)]
// The representer optionally accepts column descriptions loaded from
// an external source (e.g., the BIRD test_tables.json) for richer semantic context.
type macSchemaRepresenter struct {
	ColumnDescriptions map[string]map[string]string
	// UseMACSamples enables MAC-Schema-specific sample value filtering:
	// skips primary keys, foreign keys, columns ending with "id"/"email"/"url",
	// skips numeric columns with >10 distinct values, and limits to 6 samples.
	UseMACSamples bool
}

func (r *macSchemaRepresenter) Format() Format { return MACSchema }

func (r *macSchemaRepresenter) Represent(s schema.Schema) string {
	var sb strings.Builder
	for _, tbl := range s.Tables {
		sb.WriteString("# Table: ")
		sb.WriteString(tbl.Name)
		sb.WriteString("\n[")
		for i, col := range tbl.Columns {
			if i > 0 {
				sb.WriteString(",\n ")
			}
			sb.WriteString("(")
			sb.WriteString(col.Name)
			sb.WriteString(", ")
			sb.WriteString(r.columnDescription(tbl.Name, col.Name, col.Description))

			samples := r.filteredSamples(tbl, col)
			if len(samples) > 0 {
				sb.WriteString(fmt.Sprintf(" Value examples: %v.", samples))
			}
			sb.WriteString(")")
		}
		sb.WriteString("]\n\n")
	}
	return sb.String()
}

// filteredSamples returns sample values for a column following the Python reference's
// get_mac_schema_column_samples logic:
// - Skips primary keys, foreign keys, columns ending with "id", "email", "url".
// - For numeric columns: only includes if column has ≤10 distinct values.
// - Limits to 6 samples, sorted by frequency (most frequent first).
// - Filters out URLs, emails, strings > 50 chars.
// - Date columns: only the first example.
func (r *macSchemaRepresenter) filteredSamples(tbl schema.Table, col schema.Column) []string {
	if len(col.SampleValues) == 0 {
		return nil
	}

	// Skip primary keys, foreign keys, and columns ending with "id", "email", "url".
	colLower := strings.ToLower(col.Name)
	if col.IsPrimaryKey || col.IsForeignKey ||
		strings.HasSuffix(colLower, "_id") || strings.HasSuffix(colLower, "id") ||
		strings.HasSuffix(colLower, "_email") || strings.HasSuffix(colLower, "email") ||
		strings.HasSuffix(colLower, "_url") || strings.HasSuffix(colLower, "url") {
		return nil
	}

	// For numeric columns, only include if the column has low cardinality (≤10 distinct values).
	// This matches the Python reference which counts distinct values, not total sample count.
	typLower := strings.ToLower(col.Type)
	isNumeric := strings.Contains(typLower, "int") ||
		strings.Contains(typLower, "float") ||
		strings.Contains(typLower, "decimal") ||
		strings.Contains(typLower, "numeric") ||
		strings.Contains(typLower, "real")

	if isNumeric {
		distinct := make(map[string]struct{}, len(col.SampleValues))
		for _, v := range col.SampleValues {
			distinct[v] = struct{}{}
		}
		if len(distinct) > 10 {
			return nil
		}
	}

	// Apply per-value filters.
	isDateTime := strings.ContainsAny(typLower, "date") ||
		strings.ContainsAny(typLower, "time")
	maxSamples := 6
	var result []string
	for i, val := range col.SampleValues {
		// Date/time: only first example.
		if isDateTime && i > 0 {
			break
		}
		// Skip URLs and emails.
		if strings.Contains(strings.ToLower(val), "http") ||
			strings.Contains(strings.ToLower(val), "www.") ||
			strings.Contains(strings.ToLower(val), "@") {
			continue
		}
		// Skip strings > 50 chars.
		if len(val) > 50 {
			continue
		}
		result = append(result, val)
		if len(result) >= maxSamples {
			break
		}
	}
	return result
}

func (r *macSchemaRepresenter) columnDescription(tableName, colName, colDescription string) string {
	if r != nil && r.ColumnDescriptions != nil {
		if tableDescs, ok := r.ColumnDescriptions[tableName]; ok {
			if desc, ok := tableDescs[colName]; ok && desc != "" {
				return desc
			}
		}
	}
	if colDescription != "" {
		return colDescription
	}
	return strings.ReplaceAll(strings.ToLower(colName), "_", " ") + "."
}

// NewMACSchemaWithDescriptions creates a MAC-Schema representer with external column descriptions.
// This provides richer semantic context by using human-written descriptions (e.g., from BIRD's test_tables.json).
// Pass nil for descriptions to use the default auto-generation behavior.
func NewMACSchemaWithDescriptions(columnDescriptions map[string]map[string]string) SchemaRepresenter {
	return &macSchemaRepresenter{ColumnDescriptions: columnDescriptions, UseMACSamples: true}
}

// NewMACSchema creates a MAC-Schema representer using the default column description behavior
// with MAC-Schema-specific sample value filtering enabled.
func NewMACSchema() SchemaRepresenter {
	return &macSchemaRepresenter{UseMACSamples: true}
}
