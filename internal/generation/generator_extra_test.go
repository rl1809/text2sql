package generation

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAllValuesEmpty(t *testing.T) {
	tests := []struct {
		name  string
		rows  []map[string]any
		want  bool
	}{
		{
			name:  "empty rows triggers rewrite",
			rows:  []map[string]any{},
			want:  true,
		},
		{
			name: "all null triggers rewrite",
			rows: []map[string]any{
				{"a": nil, "b": nil},
				{"a": nil, "b": nil},
			},
			want: true,
		},
		{
			name: "all zero int triggers rewrite",
			rows: []map[string]any{
				{"a": 0, "b": 0},
			},
			want: true,
		},
		{
			name: "all zero float64 triggers rewrite",
			rows: []map[string]any{
				{"a": float64(0), "b": float64(0.0)},
			},
			want: true,
		},
		{
			name: "all empty string triggers rewrite",
			rows: []map[string]any{
				{"a": "", "b": ""},
			},
			want: true,
		},
		{
			name: "all empty array triggers rewrite",
			rows: []map[string]any{
				{"a": []any{}, "b": []any{}},
			},
			want: true,
		},
		{
			name: "mixed empty values triggers rewrite",
			rows: []map[string]any{
				{"a": nil, "b": 0, "c": ""},
			},
			want: true,
		},
		{
			name: "some null some not keeps result",
			rows: []map[string]any{
				{"a": nil, "b": "value"},
			},
			want: false,
		},
		{
			name: "non-zero values keep result",
			rows: []map[string]any{
				{"a": 1, "b": "hello"},
				{"a": 2, "b": "world"},
			},
			want: false,
		},
		{
			name: "positive float keeps result",
			rows: []map[string]any{
				{"a": 99.5, "b": "test"},
			},
			want: false,
		},
		{
			name: "non-empty array keeps result",
			rows: []map[string]any{
				{"a": []any{1, 2, 3}},
			},
			want: false,
		},
		{
			name: "zero with non-empty cell keeps result",
			rows: []map[string]any{
				{"a": 0, "b": "valid"},
			},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := allValuesEmpty(tt.rows)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestExtractCodeBlock(t *testing.T) {
	tests := []struct {
		name string
		s    string
		lang string
		want string
	}{
		{
			name: "sql block",
			s:    "```sql\nSELECT * FROM users\n```",
			lang: "sql",
			want: "SELECT * FROM users",
		},
		{
			name: "empty lang block",
			s:    "```\nSELECT 1\n```",
			lang: "",
			want: "SELECT 1",
		},
		{
			name: "no block",
			s:    "SELECT * FROM users",
			lang: "sql",
			want: "",
		},
		{
			name: "multiline",
			s:    "```sql\nSELECT a,\n  b,\n  c\nFROM t\n```",
			lang: "sql",
			want: "SELECT a,\n  b,\n  c\nFROM t",
		},
		{
			name: "lang with extra text",
			s:    "```sql\nSELECT 1\n```",
			lang: "sql",
			want: "SELECT 1",
		},
		{
			name: "fence with whitespace",
			s:    "```sql  \nSELECT 1\n  ```",
			lang: "sql",
			want: "SELECT 1",
		},
		{
			name: "closing fence without opening",
			s:    "nothing here",
			lang: "sql",
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractCodeBlock(tt.s, tt.lang)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestExtractBareSQL(t *testing.T) {
	tests := []struct {
		name string
		s    string
		want string
	}{
		{
			name: "plain select",
			s:    "SELECT * FROM users",
			want: "SELECT * FROM users",
		},
		{
			name: "with leading text",
			s:    "Here is the query: SELECT * FROM users",
			want: "SELECT * FROM users",
		},
		{
			name: "mixed case",
			s:    "The query: select * from users",
			want: "select * from users",
		},
		{
			name: "no select keyword",
			s:    "No SQL here",
			want: "",
		},
		{
			name: "SELECT in middle",
			s:    "Query: SELECT * FROM t; Others: SELECT * FROM u",
			want: "SELECT * FROM t; Others: SELECT * FROM u",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractBareSQL(tt.s)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestRewriteConfigDefault(t *testing.T) {
	exec := &mockExecutor{}
	cfg := DefaultRewriteConfig(exec)
	assert.Equal(t, 3, cfg.MaxRetries)
	assert.Same(t, exec, cfg.Executor)
}

func TestCandidateGeneratorSetDialect(t *testing.T) {
	g := &CandidateGenerator{dialect: "sqlite"}
	g.SetDialect("mysql")
	assert.Equal(t, DialectMySQL, g.dialect)
	g.SetDialect("unknown")
	assert.Equal(t, DialectSQLite, g.dialect)
}

type mockExecutor struct{}

func (m *mockExecutor) Execute(ctx context.Context, sql string) ([]map[string]any, error) {
	return nil, nil
}
