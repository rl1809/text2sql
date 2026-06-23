package linking

import (
	"github.com/rl1809/text2sql/internal/schema"
)

// Level controls how aggressively the schema is filtered.
type Level int

const (
	// None keeps the full schema (no filtering).
	None Level = iota
	// TableOnly keeps only the linked tables, with all their columns.
	TableOnly
	// Full keeps only the linked tables and linked columns.
	Full
)

// String returns a human-readable name.
func (l Level) String() string {
	switch l {
	case None:
		return "none"
	case TableOnly:
		return "table"
	case Full:
		return "full"
	default:
		return "unknown"
	}
}

// Apply applies this filtering level to the schema.
func (l Level) Apply(s schema.Schema, result SchemaLinkResult) schema.Schema {
	// No filtering requested: return the full schema.
	if l == None {
		return s.Clone()
	}

	linkedTables := result.LinkedTables
	linkedCols := result.LinkedColumns

	switch l {
	case TableOnly:
		// Keep only linked tables, but include all columns of those tables.
		filtered := s.Clone()
		filtered.Tables = filterTables(filtered.Tables, linkedTables)
		return filtered

	case Full:
		// Keep only linked tables and linked columns.
		filtered := s.Clone()
		filtered.Tables = filterTablesAndColumns(filtered.Tables, linkedTables, linkedCols)
		return filtered

	default:
		return s.Clone()
	}
}

func filterTables(tables []schema.Table, keep map[string]bool) []schema.Table {
	out := make([]schema.Table, 0, len(tables))
	for _, t := range tables {
		if keep[t.Name] {
			out = append(out, t)
		}
	}
	return out
}

func filterTablesAndColumns(tables []schema.Table, keepTables map[string]bool, keepCols map[string]map[string]bool) []schema.Table {
	out := make([]schema.Table, 0, len(tables))
	for _, t := range tables {
		if !keepTables[t.Name] {
			continue
		}
		colSet := keepCols[t.Name]
		if colSet == nil {
			// If no column info for this table, keep all columns.
			out = append(out, t)
			continue
		}
		filteredCols := make([]schema.Column, 0, len(t.Columns))
		for _, c := range t.Columns {
			if colSet[c.Name] {
				filteredCols = append(filteredCols, c)
			}
		}
		if len(filteredCols) > 0 {
			out = append(out, schema.Table{
				Name:        t.Name,
				Columns:     filteredCols,
				ForeignKeys: t.ForeignKeys,
			})
		}
	}
	return out
}
