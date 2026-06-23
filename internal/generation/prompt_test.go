package generation

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSystemPromptFor(t *testing.T) {
	mysql := SystemPromptFor("mysql")
	assert.Contains(t, mysql, "MySQL")
	assert.Contains(t, mysql, "DATE_FORMAT")

	postgres := SystemPromptFor("postgres")
	assert.Contains(t, postgres, "PostgreSQL")
	assert.Contains(t, postgres, "TO_CHAR")

	sqlite := SystemPromptFor("sqlite")
	assert.Contains(t, sqlite, "SQLite")
	assert.Contains(t, sqlite, "STRFTIME")

	// Unknown dialect falls back to SQLite
	unknown := SystemPromptFor("unknown_dialect")
	assert.Equal(t, sqlite, unknown)

	// Case-insensitive
	assert.Equal(t, mysql, SystemPromptFor("MYSQL"))
	assert.Equal(t, postgres, SystemPromptFor("PostgreSQL"))
	assert.Equal(t, sqlite, SystemPromptFor("SQLite"))
}

func TestRewriteSystemPromptFor(t *testing.T) {
	mysql := RewriteSystemPromptFor("mysql")
	assert.Contains(t, mysql, "MySQL")

	postgres := RewriteSystemPromptFor("postgres")
	assert.Contains(t, postgres, "PostgreSQL")

	sqlite := RewriteSystemPromptFor("sqlite")
	assert.Contains(t, sqlite, "SQLite")

	unknown := RewriteSystemPromptFor("unknown")
	assert.Equal(t, sqlite, unknown)
}

func TestNormalizeDialect(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"mysql", DialectMySQL},
		{"MYSQL", DialectMySQL},
		{"MySQL", DialectMySQL},
		{"postgres", DialectPostgres},
		{"postgresql", DialectPostgres},
		{"POSTGRESQL", DialectPostgres},
		{"sqlite", DialectSQLite},
		{"sqlite3", DialectSQLite},
		{"SQLITE", DialectSQLite},
		{"", DialectSQLite},
		{"unknown", DialectSQLite},
		{"  mysql  ", DialectMySQL},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			assert.Equal(t, tt.expected, normalizeDialect(tt.input))
		})
	}
}

func TestDialect(t *testing.T) {
	assert.Equal(t, DialectMySQL, Dialect("mysql"))
	assert.Equal(t, DialectPostgres, Dialect("postgres"))
	assert.Equal(t, DialectSQLite, Dialect("sqlite"))
	assert.Equal(t, DialectSQLite, Dialect("unknown"))
}

func TestFormatGenerationPromptNoExamples(t *testing.T) {
	prompt := FormatGenerationPrompt(
		"What is the total?",
		"CREATE TABLE orders (total REAL)",
		nil,
		"sqlite",
	)
	assert.Contains(t, prompt, "What is the total?")
	assert.Contains(t, prompt, "CREATE TABLE orders")
	assert.NotContains(t, prompt, "## Examples")
}

func TestFormatGenerationPromptMultipleExamples(t *testing.T) {
	prompt := FormatGenerationPrompt(
		"Active users count",
		"CREATE TABLE users (id INTEGER, active INTEGER)",
		[]Example{
			{Question: "How many rows?", SQL: "SELECT COUNT(*) FROM t"},
			{Question: "Sum of values?", SQL: "SELECT SUM(x) FROM t"},
		},
		"sqlite",
	)
	assert.Contains(t, prompt, "## Examples")
	assert.Contains(t, prompt, "How many rows?")
	assert.Contains(t, prompt, "SELECT COUNT(*) FROM t")
	assert.Contains(t, prompt, "Sum of values?")
	assert.Contains(t, prompt, "SELECT SUM(x) FROM t")
}

func TestFormatGenerationPromptEvidence(t *testing.T) {
	prompt := FormatGenerationPrompt(
		"Get names",
		"CREATE TABLE users (name TEXT)",
		[]Example{
			{Question: "Get IDs", SQL: "SELECT id FROM users", Evidence: "id is the primary key"},
		},
		"sqlite",
	)
	assert.Contains(t, prompt, "Hint: id is the primary key")
}

func TestFormatGenerationPromptDialects(t *testing.T) {
	// Each dialect prompt includes dialect-specific syntax markers.
	dialectMarkers := map[string]string{
		"sqlite":   "STRFTIME()",
		"mysql":    "DATE_FORMAT",
		"postgres": "TO_CHAR",
	}
	for dialect, marker := range dialectMarkers {
		t.Run(dialect, func(t *testing.T) {
			prompt := FormatGenerationPrompt("test", "schema", nil, dialect)
			assert.NotEmpty(t, prompt)
			assert.Contains(t, prompt, marker)
		})
	}
}

func TestFormatRewritePromptAllCases(t *testing.T) {
	schema := "CREATE TABLE users (id INTEGER, name TEXT)"
	originalSQL := "SELECT * FROM users"

	t.Run("no error, not empty, not all null", func(t *testing.T) {
		prompt := FormatRewritePrompt("test", schema, originalSQL, "", false, false, "sqlite")
		assert.NotContains(t, prompt, "empty result set")
		assert.NotContains(t, prompt, "all NULL values")
		assert.NotContains(t, prompt, "produced the following error")
	})

	t.Run("execution error", func(t *testing.T) {
		prompt := FormatRewritePrompt("test", schema, originalSQL, "syntax error near 'foo'", false, false, "sqlite")
		assert.Contains(t, prompt, "produced the following error")
		assert.Contains(t, prompt, "syntax error near 'foo'")
	})

	t.Run("empty result", func(t *testing.T) {
		prompt := FormatRewritePrompt("test", schema, originalSQL, "", true, false, "sqlite")
		assert.Contains(t, prompt, "empty result set")
	})

	t.Run("all null result", func(t *testing.T) {
		prompt := FormatRewritePrompt("test", schema, originalSQL, "", false, true, "sqlite")
		assert.Contains(t, prompt, "all NULL values")
	})

	t.Run("includes original SQL", func(t *testing.T) {
		prompt := FormatRewritePrompt("test", schema, originalSQL, "", false, false, "sqlite")
		assert.Contains(t, prompt, originalSQL)
	})

	t.Run("includes schema", func(t *testing.T) {
		prompt := FormatRewritePrompt("test", schema, originalSQL, "", false, false, "sqlite")
		assert.Contains(t, prompt, schema)
	})

	t.Run("includes question", func(t *testing.T) {
		prompt := FormatRewritePrompt("test", schema, originalSQL, "", false, false, "sqlite")
		assert.Contains(t, prompt, "test")
	})

	t.Run("request for explanation", func(t *testing.T) {
		prompt := FormatRewritePrompt("test", schema, originalSQL, "", false, false, "sqlite")
		assert.Contains(t, prompt, "briefly explain")
	})
}

func TestSystemPromptConstant(t *testing.T) {
	// Deprecated constants should still be present and non-empty
	assert.NotEmpty(t, SystemPrompt)
	assert.NotEmpty(t, RewriteSystemPrompt)
}

func TestFormatGenerationPromptSQLite(t *testing.T) {
	prompt := FormatGenerationPromptSQLite("q", "schema", nil)
	assert.Contains(t, prompt, "q")
	assert.Contains(t, prompt, "schema")
}

func TestRewritePromptDialect(t *testing.T) {
	// Each dialect rewrite prompt should be non-empty and contain schema/SQL.
	mysqlPrompt := FormatRewritePrompt("q", "s", "SELECT 1", "", false, false, "mysql")
	assert.NotEmpty(t, mysqlPrompt)
	assert.Contains(t, mysqlPrompt, "SELECT 1")

	pgPrompt := FormatRewritePrompt("q", "s", "SELECT 1", "", false, false, "postgres")
	assert.NotEmpty(t, pgPrompt)

	sqlitePrompt := FormatRewritePrompt("q", "s", "SELECT 1", "", false, false, "sqlite")
	assert.NotEmpty(t, sqlitePrompt)
}

func TestAllSupportedDialects(t *testing.T) {
	for _, d := range supportedDialects {
		t.Run(d, func(t *testing.T) {
			assert.NotEmpty(t, systemPromptFor(d))
			assert.NotEmpty(t, rewriteSystemPromptFor(d))
		})
	}
}

func TestGenerationPromptStructure(t *testing.T) {
	prompt := FormatGenerationPrompt(
		"What is the count?",
		"CREATE TABLE t (id INTEGER)",
		[]Example{
			{Question: "Count rows", SQL: "SELECT COUNT(*) FROM t", Evidence: "use aggregate"},
		},
		"sqlite",
	)

	assert.Contains(t, prompt, "## Schema")
	assert.Contains(t, prompt, "CREATE TABLE t")
	assert.Contains(t, prompt, "## Examples")
	assert.Contains(t, prompt, "Question:")
	assert.Contains(t, prompt, "## Question")
	assert.Contains(t, prompt, "What is the count?")
	assert.Contains(t, prompt, "\nSQL:")
}
