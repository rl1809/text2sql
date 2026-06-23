package schema

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSchema_TableNames(t *testing.T) {
	s := Schema{
		DBName: "test",
		Tables: []Table{
			{Name: "users"},
			{Name: "orders"},
		},
	}
	assert.Equal(t, []string{"users", "orders"}, s.TableNames())
}

func TestSchema_Table(t *testing.T) {
	s := Schema{
		DBName: "test",
		Tables: []Table{
			{Name: "users", Columns: []Column{{Name: "id"}, {Name: "email"}}},
			{Name: "orders", Columns: []Column{{Name: "id"}}},
		},
	}

	tbl := s.Table("users")
	assert.NotNil(t, tbl)
	assert.Equal(t, "users", tbl.Name)
	assert.Len(t, tbl.Columns, 2)

	assert.Nil(t, s.Table("nonexistent"))
}

func TestSchema_GetColumn(t *testing.T) {
	s := Schema{
		DBName: "test",
		Tables: []Table{
			{
				Name: "users",
				Columns: []Column{
					{Name: "id", Type: "INTEGER", IsPrimaryKey: true},
					{Name: "email", Type: "TEXT"},
				},
			},
		},
	}

	col, err := s.GetColumn("users", "email")
	assert.NoError(t, err)
	assert.Equal(t, "email", col.Name)
	assert.Equal(t, "TEXT", col.Type)

	_, err = s.GetColumn("nonexistent", "id")
	assert.ErrorIs(t, err, ErrTableNotFound)

	_, err = s.GetColumn("users", "nonexistent")
	assert.ErrorIs(t, err, ErrColumnNotFound)
}

func TestSchema_Clone(t *testing.T) {
	s := Schema{
		DBName: "test",
		Tables: []Table{
			{
				Name: "users",
				Columns: []Column{
					{Name: "id", SampleValues: []string{"1", "2"}},
				},
			},
		},
	}

	clone := s.Clone()
	assert.Equal(t, s.DBName, clone.DBName)
	assert.Equal(t, s.Tables[0].Name, clone.Tables[0].Name)
	assert.Equal(t, s.Tables[0].Columns[0].Name, clone.Tables[0].Columns[0].Name)

	// Verify deep copies — modifying clone doesn't affect original.
	clone.Tables[0].Columns[0].Name = "renamed"
	clone.Tables[0].Columns[0].SampleValues[0] = "changed"
	assert.NotEqual(t, s.Tables[0].Columns[0].Name, clone.Tables[0].Columns[0].Name)
	assert.NotEqual(t, s.Tables[0].Columns[0].SampleValues[0], clone.Tables[0].Columns[0].SampleValues[0])
}
