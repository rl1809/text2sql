package linking

import (
	"testing"

	"github.com/rl1809/text2sql/internal/schema"
	"github.com/stretchr/testify/assert"
)

func TestFilterApply(t *testing.T) {
	s := schema.Schema{
		DBName: "test",
		Tables: []schema.Table{
			{
				Name: "users",
				Columns: []schema.Column{
					{Name: "id", Type: "INTEGER"},
					{Name: "name", Type: "TEXT"},
					{Name: "email", Type: "TEXT"},
				},
			},
			{
				Name: "orders",
				Columns: []schema.Column{
					{Name: "id", Type: "INTEGER"},
					{Name: "user_id", Type: "INTEGER"},
					{Name: "total", Type: "REAL"},
				},
			},
		},
	}

	linkResult := &SchemaLinkResult{
		LinkedTables: map[string]bool{"users": true},
		LinkedColumns: map[string]map[string]bool{
			"users": {"id": true, "name": true},
		},
	}

	t.Run("None", func(t *testing.T) {
		filtered := None.Apply(s, *linkResult)
		assert.Len(t, filtered.Tables, 2)
		assert.Len(t, filtered.Tables[0].Columns, 3)
	})

	t.Run("TableOnly", func(t *testing.T) {
		filtered := TableOnly.Apply(s, *linkResult)
		assert.Len(t, filtered.Tables, 1)
		assert.Equal(t, "users", filtered.Tables[0].Name)
		// TableOnly keeps all columns of the linked table.
		assert.Len(t, filtered.Tables[0].Columns, 3)
	})

	t.Run("Full", func(t *testing.T) {
		filtered := Full.Apply(s, *linkResult)
		assert.Len(t, filtered.Tables, 1)
		assert.Equal(t, "users", filtered.Tables[0].Name)
		// Full keeps only the linked columns.
		assert.Len(t, filtered.Tables[0].Columns, 2)
	})
}

func TestParseLinkResult(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantTables []string
		wantErr   bool
	}{
		{
			name:  "valid JSON with code fences",
			input: "```json\n{\"users\": [\"id\", \"name\"], \"orders\": []}\n```",
			wantTables: []string{"users", "orders"},
		},
		{
			name:  "bare JSON",
			input: `{"users": ["id"], "orders": []}`,
			wantTables: []string{"users", "orders"},
		},
		{
			name:  "single table, all columns",
			input: `{"users": []}`,
			wantTables: []string{"users"},
		},
		{
			name:    "invalid JSON",
			input:   "not json at all",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := ParseLinkResult(tt.input)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
			for _, tbl := range tt.wantTables {
				assert.True(t, result.LinkedTables[tbl], "expected table %q", tbl)
			}
		})
	}
}
