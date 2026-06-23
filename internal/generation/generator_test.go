package generation

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExtractSQL(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantSQL string
		wantErr bool
	}{
		{
			name:    "sql code block",
			input:   "Here is the SQL query:\n\n```sql\nSELECT * FROM users WHERE id = 1\n```",
			wantSQL: "SELECT * FROM users WHERE id = 1",
		},
		{
			name:    "sql with language tag and explanation",
			input:   "Based on the schema, here is the query:\n\n```sql\nSELECT name, email FROM users WHERE active = 1\n```\n\nThis query retrieves all active users.",
			wantSQL: "SELECT name, email FROM users WHERE active = 1",
		},
		{
			name:    "no code fences",
			input:   "SELECT COUNT(*) FROM orders WHERE status = 'pending'",
			wantSQL: "SELECT COUNT(*) FROM orders WHERE status = 'pending'",
		},
		{
			name:    "no sql at all",
			input:   "I could not generate a SQL query.",
			wantErr: true,
		},
		{
			name:    "plain code block no lang",
			input:   "Query:\n```\nSELECT u.name, o.total FROM users u JOIN orders o ON u.id = o.user_id\n```",
			wantSQL: "SELECT u.name, o.total FROM users u JOIN orders o ON u.id = o.user_id",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ExtractSQL(tt.input)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, tt.wantSQL, got)
			}
		})
	}
}

func TestNormalizeSQL(t *testing.T) {
	// Collapse multiple spaces and newlines.
	sqls := []string{
		"SELECT  *  FROM  users",
		"SELECT\n*\nFROM\nusers",
		"SELECT\n\n  *\n\n  FROM\n\nusers",
	}
	normalized := NormalizeSQL(sqls[0])
	for _, sql := range sqls {
		assert.Equal(t, normalized, NormalizeSQL(sql))
	}
	assert.False(t, strings.Contains(normalized, "  "))
}

func TestFormatGenerationPrompt(t *testing.T) {
	prompt := FormatGenerationPrompt(
		"How many users?",
		"table 'users' with columns: id (INTEGER), name (TEXT)",
		[]Example{
			{Question: "Count users", SQL: "SELECT COUNT(*) FROM users"},
		},
		DialectSQLite,
	)
	assert.Contains(t, prompt, "How many users?")
	assert.Contains(t, prompt, "table 'users'")
	assert.Contains(t, prompt, "SELECT COUNT(*) FROM users")
}

func TestFormatGenerationPromptWithEvidence(t *testing.T) {
	prompt := FormatGenerationPrompt(
		"How many active users?",
		"table 'users' with columns: id (INTEGER), status (TEXT)",
		[]Example{
			{Question: "Count admins", SQL: "SELECT COUNT(*) FROM users WHERE status = 'admin'", Evidence: "status column contains user roles"},
		},
		DialectSQLite,
	)
	assert.Contains(t, prompt, "Hint: status column contains user roles")
	assert.Contains(t, prompt, "status column contains user roles")
}

func TestFormatRewritePrompt(t *testing.T) {
	t.Run("empty result", func(t *testing.T) {
		prompt := FormatRewritePrompt(
			"How many users registered in January?",
			"CREATE TABLE users (...)",
			"SELECT COUNT(*) FROM users",
			"",
			true,
			false,
			DialectSQLite,
		)
		assert.Contains(t, prompt, "empty result set")
		assert.Contains(t, prompt, "SELECT COUNT(*) FROM users")
		assert.Contains(t, prompt, "briefly explain")
	})

	t.Run("all null result", func(t *testing.T) {
		prompt := FormatRewritePrompt(
			"Get user emails",
			"CREATE TABLE users (...)",
			"SELECT email FROM users",
			"",
			false,
			true,
			DialectSQLite,
		)
		assert.Contains(t, prompt, "all NULL values")
	})

	t.Run("execution error", func(t *testing.T) {
		prompt := FormatRewritePrompt(
			"Total order amount",
			"CREATE TABLE orders (...)",
			"SELECT SUM(todal) FROM orders",
			"no such column: todal",
			false,
			false,
			DialectSQLite,
		)
		assert.Contains(t, prompt, "no such column: todal")
		assert.NotContains(t, prompt, "empty result set")
		assert.NotContains(t, prompt, "all NULL values")
	})
}
