package representation

import (
	"github.com/rl1809/text2sql/internal/schema"
)

// Format specifies a schema text representation format.
type Format int

const (
	DDL Format = iota
	MSchema
	MACSchema
	Basic
	JSONFormat
	SQLAlchemy
)

// String returns a human-readable name for the format.
func (f Format) String() string {
	switch f {
	case DDL:
		return "DDL"
	case MSchema:
		return "M-Schema"
	case MACSchema:
		return "MAC-Schema"
	case Basic:
		return "Basic"
	case JSONFormat:
		return "JSON"
	case SQLAlchemy:
		return "SQLAlchemy"
	default:
		return "Unknown"
	}
}

// FormatFromString parses a format name (case-insensitive).
func FormatFromString(s string) (Format, bool) {
	switch s {
	case "ddl", "DDL":
		return DDL, true
	case "mschema", "m-schema", "M-Schema":
		return MSchema, true
	case "macschema", "mac-schema", "MAC-Schema":
		return MACSchema, true
	case "basic", "Basic", "din-sql":
		return Basic, true
	case "json", "JSON":
		return JSONFormat, true
	case "sqlalchemy", "SQLAlchemy", "sql-alchemy":
		return SQLAlchemy, true
	default:
		return DDL, false
	}
}

// SchemaRepresenter converts a schema into a text representation.
type SchemaRepresenter interface {
	// Format reports the format this representer produces.
	Format() Format
	// Represent returns the textual representation of the given schema.
	Represent(s schema.Schema) string
}

// New returns a SchemaRepresenter for the given format.
func New(f Format) SchemaRepresenter {
	switch f {
	case DDL:
		return &ddlRepresenter{}
	case MSchema:
		return &mSchemaRepresenter{}
	case MACSchema:
		return NewMACSchemaWithDescriptions(nil)
	case Basic:
		return &basicRepresenter{}
	case JSONFormat:
		return &jsonRepresenter{}
	case SQLAlchemy:
		return &sqlalchemyRepresenter{}
	default:
		return &ddlRepresenter{}
	}
}
