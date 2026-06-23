package representation

import (
	"fmt"
	"strings"

	"github.com/rl1809/text2sql/internal/schema"
)

// ddlRepresenter produces CREATE TABLE statements (SQL DDL format).
// Output matches the paper's DDL schema representation (Figure 9 in Appendix E):
//
//	financial CREATE messages:
//	CREATE TABLE account (
//	account_id INTEGER
//	district_id INTEGER
//	,
//	PRIMARY KEY (account_id)
//	FOREIGN KEY (district_id) REFERENCES district (district_id)
//	);
type ddlRepresenter struct{}

func (r *ddlRepresenter) Format() Format { return DDL }

// Represent returns a DDL CREATE TABLE representation matching the paper's format.
// Each table is a CREATE TABLE block with comma-separated columns, followed by
// comma-separated constraints (PRIMARY KEY, FOREIGN KEY), matching the paper's
// DDL schema format from XiYan-SQL.
func (r *ddlRepresenter) Represent(s schema.Schema) string {
	var sb strings.Builder

	// Header matching the paper: "db_name CREATE messages:"
	sb.WriteString(s.DBName)
	sb.WriteString(" CREATE messages:\n")

	for i, tbl := range s.Tables {
		if i > 0 {
			sb.WriteString("\n")
		}

		sb.WriteString("CREATE TABLE ")
		sb.WriteString(tbl.Name)
		sb.WriteString(" (")

		// Write columns (one per line, comma-separated).
		// The paper puts each column on its own line with no indentation.
		for j, col := range tbl.Columns {
			if j > 0 {
				sb.WriteString("\n")
			} else {
				sb.WriteString("\n")
			}
			sb.WriteString(col.Name)
			sb.WriteString(" ")
			sb.WriteString(strings.ToUpper(col.Type))
		}

		// Constraints: comma-separated, on separate lines.
		// If there are columns and constraints, start with a comma.
		if len(tbl.Columns) > 0 && (len(tbl.ForeignKeys) > 0 || hasPrimaryKeyColumn(tbl)) {
			sb.WriteString("\n,")
		}

		firstConstraint := len(tbl.Columns) == 0

		// Primary key constraint (only if not already embedded in column).
		if tbl.Columns != nil {
			for _, col := range tbl.Columns {
				if col.IsPrimaryKey {
					if !firstConstraint {
						sb.WriteString("\n,")
					}
					sb.WriteString("PRIMARY KEY (")
					sb.WriteString(col.Name)
					sb.WriteString(")")
					firstConstraint = false
					break // Only one PK constraint per table.
				}
			}
		}

		// Foreign key constraints.
		for _, fk := range tbl.ForeignKeys {
			if !firstConstraint {
				sb.WriteString("\n,")
			}
			sb.WriteString("FOREIGN KEY (")
			sb.WriteString(fk.Column)
			sb.WriteString(") REFERENCES ")
			sb.WriteString(fk.ReferencedTable)
			sb.WriteString(" (")
			sb.WriteString(fk.ReferencedColumn)
			sb.WriteString(")")
			firstConstraint = false
		}

		sb.WriteString("\n)")
		sb.WriteString(";")
	}

	return sb.String()
}

// hasPrimaryKeyColumn returns true if any column in the table has IsPrimaryKey set.
func hasPrimaryKeyColumn(tbl schema.Table) bool {
	for _, col := range tbl.Columns {
		if col.IsPrimaryKey {
			return true
		}
	}
	return false
}

var _ = fmt.Sprintf // suppress unused import
