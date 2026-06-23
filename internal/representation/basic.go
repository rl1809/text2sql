package representation

import (
	"fmt"
	"strings"

	"github.com/rl1809/text2sql/internal/schema"
)

// basicRepresenter produces a simple DIN-SQL-style format.
// Example:
//   table 'users' with columns: user_id (INTEGER), name (TEXT)
//   Relations:
//   orders.user_id -> users.user_id
type basicRepresenter struct{}

func (r *basicRepresenter) Format() Format { return Basic }

func (r *basicRepresenter) Represent(s schema.Schema) string {
	var sb strings.Builder
	for i, tbl := range s.Tables {
		if i > 0 {
			sb.WriteString("\n")
		}
		sb.WriteString("table '")
		sb.WriteString(tbl.Name)
		sb.WriteString("' with columns: ")
		for j, col := range tbl.Columns {
			if j > 0 {
				sb.WriteString(", ")
			}
			sb.WriteString(col.Name)
			sb.WriteString(" (")
			sb.WriteString(strings.ToUpper(col.Type))
			sb.WriteString(")")
		}
	}
	if len(s.Tables) > 0 {
		var rels []string
		for _, tbl := range s.Tables {
			for _, fk := range tbl.ForeignKeys {
				rels = append(rels, fmt.Sprintf("%s.%s -> %s.%s",
					tbl.Name, fk.Column, fk.ReferencedTable, fk.ReferencedColumn))
			}
		}
		if len(rels) > 0 {
			sb.WriteString("\nRelations:\n")
			sb.WriteString(strings.Join(rels, "\n"))
		}
	}
	return sb.String()
}
