package representation

import (
	"strings"

	"github.com/rl1809/text2sql/internal/schema"
)

// sqlalchemyRepresenter produces Python SQLAlchemy model code (paper Figure 12).
type sqlalchemyRepresenter struct{}

func (r *sqlalchemyRepresenter) Format() Format { return SQLAlchemy }

func (r *sqlalchemyRepresenter) Represent(s schema.Schema) string {
	var sb strings.Builder
	sb.WriteString("from sqlalchemy import Column, ForeignKey, Integer, MetaData, Table, Text, text\n")
	sb.WriteString("metadata = MetaData()\n")

	for _, tbl := range s.Tables {
		tblVar := "t_" + tbl.Name
		sb.WriteString(tblVar)
		sb.WriteString(" = Table(\n")
		sb.WriteString("    '")
		sb.WriteString(tbl.Name)
		sb.WriteString("', metadata,\n")

		for i, col := range tbl.Columns {
			if i > 0 {
				sb.WriteString(",\n")
			}
			sb.WriteString("    Column('")
			sb.WriteString(col.Name)
			sb.WriteString("', ")
			sb.WriteString(sqlType(col.Type))
			if col.IsPrimaryKey {
				sb.WriteString(", primary_key=True")
				sb.WriteString(", server_default=text('0')")
			} else {
				if isNullableType(col.Type) {
					sb.WriteString(", nullable=True")
				} else {
					sb.WriteString(", nullable=False")
					sb.WriteString(", server_default=text('0')")
				}
			}
			sb.WriteString(")")
		}

		for _, fk := range tbl.ForeignKeys {
			sb.WriteString(",\n")
			sb.WriteString("    Column('")
			sb.WriteString(fk.Column)
			sb.WriteString("', ForeignKey('")
			sb.WriteString(fk.ReferencedTable)
			sb.WriteString(".")
			sb.WriteString(fk.ReferencedColumn)
			sb.WriteString("')")
			if !colIsPK(tbl, fk.Column) {
				sb.WriteString(", nullable=False, server_default=text('0')")
			}
		}

		sb.WriteString("\n)\n")
	}

	return sb.String()
}

func sqlType(colType string) string {
	switch strings.ToUpper(colType) {
	case "INTEGER", "INT", "BIGINT", "SMALLINT", "TINYINT":
		return "Integer"
	case "VARCHAR", "TEXT", "CHAR", "NVARCHAR":
		return "Text"
	case "REAL", "FLOAT", "DOUBLE", "DECIMAL", "NUMERIC":
		return "Float"
	case "BOOLEAN", "BOOL":
		return "Boolean"
	case "BLOB", "BINARY", "VARBINARY":
		return "LargeBinary"
	case "DATE":
		return "Date"
	case "DATETIME", "TIMESTAMP":
		return "DateTime"
	default:
		return "Text"
	}
}

func isNullableType(colType string) bool {
	switch strings.ToUpper(colType) {
	case "TEXT", "BLOB", "VARCHAR", "NVARCHAR":
		return true
	default:
		return false
	}
}

func colIsPK(tbl schema.Table, colName string) bool {
	for _, col := range tbl.Columns {
		if col.Name == colName && col.IsPrimaryKey {
			return true
		}
	}
	return false
}
