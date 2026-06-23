package schema

import (
	"errors"
	"fmt"
)

var (
	ErrColumnNotFound  = errors.New("schema: column not found")
	ErrTableNotFound   = errors.New("schema: table not found")
	ErrInvalidSchema   = errors.New("schema: invalid schema")
	ErrNoTables       = errors.New("schema: no tables in schema")
)

// Column represents a database column.
type Column struct {
	Name          string
	Type         string
	Description  string
	IsPrimaryKey bool
	IsForeignKey bool
	// SampleValues holds representative values for grounding the LLM.
	SampleValues []string
}

// ForeignKey represents a foreign key relationship between two columns.
type ForeignKey struct {
	Column           string
	ReferencedTable  string
	ReferencedColumn string
}

// Table represents a database table.
type Table struct {
	Name        string
	Columns     []Column
	ForeignKeys []ForeignKey
}

// Schema represents a full database schema.
type Schema struct {
	DBName string
	Tables []Table
}

// TableNames returns the names of all tables.
func (s Schema) TableNames() []string {
	names := make([]string, len(s.Tables))
	for i, t := range s.Tables {
		names[i] = t.Name
	}
	return names
}

// Table returns the table with the given name, or nil if not found.
func (s Schema) Table(name string) *Table {
	for _, t := range s.Tables {
		if t.Name == name {
			return &t
		}
	}
	return nil
}

// GetColumn returns a pointer to the column within this schema, or ErrColumnNotFound.
func (s Schema) GetColumn(tableName, colName string) (*Column, error) {
	t := s.Table(tableName)
	if t == nil {
		return nil, fmt.Errorf("%w: table %q", ErrTableNotFound, tableName)
	}
	for i := range t.Columns {
		if t.Columns[i].Name == colName {
			return &t.Columns[i], nil
		}
	}
	return nil, fmt.Errorf("%w: column %q in table %q", ErrColumnNotFound, colName, tableName)
}

// FilteredSchema holds the result of schema linking with filtering applied.
type FilteredSchema struct {
	Tables     []Table
	LinkedCols map[string][]string // tableName -> list of linked column names (empty = all)
}

// Clone returns a deep copy of the schema.
func (s Schema) Clone() Schema {
	clone := Schema{DBName: s.DBName, Tables: make([]Table, len(s.Tables))}
	for i, t := range s.Tables {
		cols := make([]Column, len(t.Columns))
		copy(cols, t.Columns)
		fks := make([]ForeignKey, len(t.ForeignKeys))
		copy(fks, t.ForeignKeys)
		for j := range cols {
			if cols[j].SampleValues != nil {
				vals := make([]string, len(cols[j].SampleValues))
				copy(vals, cols[j].SampleValues)
				cols[j].SampleValues = vals
			}
		}
		clone.Tables[i] = Table{Name: t.Name, Columns: cols, ForeignKeys: fks}
	}
	return clone
}

// LookupDescription returns the column description if available.
func (s Schema) LookupDescription(tableName, colName string) string {
	t := s.Table(tableName)
	if t == nil {
		return ""
	}
	for _, c := range t.Columns {
		if c.Name == colName {
			return c.Description
		}
	}
	return ""
}
