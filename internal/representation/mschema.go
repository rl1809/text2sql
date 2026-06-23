package representation

import (
	"fmt"
	"strings"

	"github.com/rl1809/text2sql/internal/schema"
)

// mSchemaRepresenter produces the M-Schema format from XiYan-SQL.
// Example:
//   【DB_ID】financial
//   【Schema】
//   # Table: account
//   [(account_id:INTEGER, Primary Key, Examples: [1, 2, 3]), ...]
//   【Foreign keys】
//   account.district_id=district.district_id
type mSchemaRepresenter struct{}

func (r *mSchemaRepresenter) Format() Format { return MSchema }

func (r *mSchemaRepresenter) Represent(s schema.Schema) string {
	var sb strings.Builder
	sb.WriteString("【DB_ID】 ")
	sb.WriteString(s.DBName)
	sb.WriteString("\n【Schema】\n")

	for _, tbl := range s.Tables {
		sb.WriteString("# Table: ")
		sb.WriteString(tbl.Name)
		sb.WriteString("\n[\n")
		for i, col := range tbl.Columns {
			if i > 0 {
				sb.WriteString(",\n")
			}
			sb.WriteString("(")
			sb.WriteString(col.Name)
			sb.WriteString(":")
			sb.WriteString(strings.ToUpper(col.Type))

			var tags []string
			if col.IsPrimaryKey {
				tags = append(tags, "Primary Key")
			}
			if len(col.SampleValues) > 0 {
				tags = append(tags, fmt.Sprintf("Examples: %v", col.SampleValues))
			}
			if len(tags) > 0 {
				sb.WriteString(", ")
				sb.WriteString(strings.Join(tags, ", "))
			}
			sb.WriteString(")")
		}
		sb.WriteString("\n]\n")
	}

	if len(s.Tables) > 0 {
		var fkLines []string
		for _, tbl := range s.Tables {
			for _, fk := range tbl.ForeignKeys {
				fkLines = append(fkLines, fmt.Sprintf("%s.%s=%s.%s",
					tbl.Name, fk.Column, fk.ReferencedTable, fk.ReferencedColumn))
			}
		}
		if len(fkLines) > 0 {
			sb.WriteString("【Foreign keys】\n")
			sb.WriteString(strings.Join(fkLines, "\n"))
		}
	}

	return sb.String()
}
