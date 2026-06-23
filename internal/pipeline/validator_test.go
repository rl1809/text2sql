package pipeline

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidateSQL(t *testing.T) {
	tests := []struct {
		name   string
		sql    string
		wantOK bool
	}{
		{"simple select", "SELECT * FROM users", true},
		{"select with where", "SELECT id, name FROM users WHERE active = 1", true},
		{"select with join", "SELECT u.name, o.total FROM users u JOIN orders o ON u.id = o.user_id", true},
		{"CTE select", "WITH recent AS (SELECT * FROM orders) SELECT * FROM recent", true},
		{"subquery", "SELECT * FROM (SELECT id FROM users) AS sub", true},
		{"empty string", "", false},
		{"INSERT", "INSERT INTO users VALUES (1, 'test')", false},
		{"UPDATE", "UPDATE users SET name = 'x'", false},
		{"DELETE", "DELETE FROM users WHERE id = 1", false},
		{"DROP", "DROP TABLE users", false},
		{"CREATE", "CREATE TABLE users (id INT)", false},
		{"ALTER", "ALTER TABLE users ADD COLUMN age INT", false},
		{"GRANT", "GRANT SELECT ON users TO PUBLIC", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, reason := ValidateSQL(tt.sql, "sqlite")
			if tt.wantOK {
				assert.Empty(t, reason, "expected valid SQL: %s", tt.sql)
			} else {
				assert.NotEmpty(t, reason, "expected invalid SQL: %s", tt.sql)
			}
		})
	}
}

func TestAddLimit(t *testing.T) {
	tests := []struct {
		input    string
		limit    int
		contains string
	}{
		{"SELECT * FROM users", 100, "LIMIT 100"},
		{"SELECT * FROM users LIMIT 50", 100, "LIMIT 50"},
		{"SELECT * FROM users\nLIMIT 50", 100, "LIMIT 50"},
	}

	for _, tt := range tests {
		result := addLimit(tt.input, tt.limit)
		assert.Contains(t, result, tt.contains)
	}
}

func TestContainsLimit(t *testing.T) {
	assert.False(t, containsLimit("SELECT * FROM users"))
	assert.True(t, containsLimit("SELECT * FROM users LIMIT 10"))
	assert.True(t, containsLimit("SELECT * FROM users\nLIMIT 10"))
	assert.True(t, containsLimit("SELECT * FROM users;\nLIMIT 10"))
}
