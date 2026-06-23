package validation

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidate(t *testing.T) {
	tests := []struct {
		name       string
		sql        string
		wantValid  bool
		wantReason string
		wantErr    error
	}{
		{
			name:      "simple select",
			sql:       "SELECT * FROM users",
			wantValid: true,
			wantErr:   nil,
		},
		{
			name:      "select with where",
			sql:       "SELECT name, email FROM users WHERE active = 1",
			wantValid: true,
			wantErr:   nil,
		},
		{
			name:      "select with join",
			sql:       "SELECT u.name, o.total FROM users u JOIN orders o ON u.id = o.user_id",
			wantValid: true,
			wantErr:   nil,
		},
		{
			name:      "with select CTE",
			sql:       "WITH active_users AS (SELECT * FROM users WHERE active=1) SELECT * FROM active_users",
			wantValid: true,
			wantErr:   nil,
		},
		{
			name:      "select case insensitive",
			sql:       "select * from users",
			wantValid: true,
			wantErr:   nil,
		},
		{
			name:      "with case insensitive",
			sql:       "with tmp as (select 1) select * from tmp",
			wantValid: true,
			wantErr:   nil,
		},
		{
			name:      "subquery in select",
			sql:       "SELECT (SELECT MAX(price) FROM products) AS max_price FROM users",
			wantValid: true,
			wantErr:   nil,
		},
		{
			name:      "column named delete is safe",
			sql:       "SELECT * FROM delete_table",
			wantValid: true,
			wantErr:   nil,
		},
		{
			name:       "empty string",
			sql:        "",
			wantValid:  false,
			wantReason: "empty SQL",
			wantErr:    ErrParseError,
		},
		{
			name:       "whitespace only",
			sql:        "   ",
			wantValid:  false,
			wantReason: "empty SQL",
			wantErr:    ErrParseError,
		},
		{
			name:       "insert statement rejected by AST",
			sql:        "INSERT INTO users (name) VALUES ('Alice')",
			wantValid:  false,
			wantReason: "statement type *ast.InsertStatement is not allowed",
			wantErr:    ErrNonSelectQuery,
		},
		{
			name:       "update statement rejected by AST",
			sql:        "UPDATE users SET name = 'Bob' WHERE id = 1",
			wantValid:  false,
			wantReason: "statement type *ast.UpdateStatement is not allowed",
			wantErr:    ErrNonSelectQuery,
		},
		{
			name:       "delete statement rejected by AST",
			sql:        "DELETE FROM users WHERE id = 1",
			wantValid:  false,
			wantReason: "statement type *ast.DeleteStatement is not allowed",
			wantErr:    ErrNonSelectQuery,
		},
		{
			name:       "drop table rejected by AST",
			sql:        "DROP TABLE users",
			wantValid:  false,
			wantReason: "statement type *ast.DropStatement is not allowed",
			wantErr:    ErrNonSelectQuery,
		},
		{
			name:       "create table rejected by AST",
			sql:        "CREATE TABLE users (id INTEGER PRIMARY KEY)",
			wantValid:  false,
			wantReason: "statement type *ast.CreateTableStatement is not allowed",
			wantErr:    ErrNonSelectQuery,
		},
		{
			name:       "alter table rejected by AST",
			sql:        "ALTER TABLE users ADD COLUMN email TEXT",
			wantValid:  false,
			wantReason: "statement type *ast.AlterStatement is not allowed",
			wantErr:    ErrNonSelectQuery,
		},
		{
			name:       "truncate rejected by AST",
			sql:        "TRUNCATE TABLE users",
			wantValid:  false,
			wantReason: "statement type *ast.TruncateStatement is not allowed",
			wantErr:    ErrNonSelectQuery,
		},
		{
			name:       "show tables rejected by AST",
			sql:        "SHOW TABLES",
			wantValid:  false,
			wantReason: "statement type *ast.ShowStatement is not allowed",
			wantErr:    ErrNonSelectQuery,
		},
		{
			name:       "parse error",
			sql:        "SELECT * FORM users",
			wantValid:  false,
			wantReason: "parse error:",
			wantErr:    ErrParseError,
		},
		{
			name:       "multiple statements rejected",
			sql:        "SELECT 1; SELECT 2",
			wantValid:  false,
			wantReason: "multiple statements not allowed",
			wantErr:    ErrNonSelectQuery,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := Validate(tt.sql)
			if tt.wantErr == nil {
				assert.NoError(t, err)
				assert.True(t, result.Valid, "expected valid SQL")
				assert.Equal(t, "ok", result.Reason)
			} else {
				assert.True(t, errors.Is(err, tt.wantErr), "expected %v, got %v", tt.wantErr, err)
				assert.False(t, result.Valid)
				if tt.wantReason != "" {
					assert.Contains(t, result.Reason, tt.wantReason)
				}
			}
		})
	}
}

func TestValidateWithDialect(t *testing.T) {
	tests := []struct {
		name       string
		sql        string
		dialect    string
		wantValid  bool
		wantReason string
		wantErr    error
	}{
		{
			name:      "simple select sqlite",
			sql:       "SELECT * FROM users",
			dialect:   "sqlite",
			wantValid: true,
			wantErr:   nil,
		},
		{
			name:      "simple select postgres",
			sql:       "SELECT * FROM users",
			dialect:   "postgres",
			wantValid: true,
			wantErr:   nil,
		},
		{
			name:      "simple select mysql",
			sql:       "SELECT * FROM users",
			dialect:   "mysql",
			wantValid: true,
			wantErr:   nil,
		},
		{
			name:       "insert rejected sqlite",
			sql:        "INSERT INTO users (name) VALUES ('Alice')",
			dialect:    "sqlite",
			wantValid:  false,
			wantReason: "statement type *ast.InsertStatement is not allowed",
			wantErr:    ErrNonSelectQuery,
		},
		{
			name:       "insert rejected mysql",
			sql:        "INSERT INTO users (name) VALUES ('Alice')",
			dialect:    "mysql",
			wantValid:  false,
			wantReason: "statement type *ast.InsertStatement is not allowed",
			wantErr:    ErrNonSelectQuery,
		},
		{
			name:       "insert rejected postgres",
			sql:        "INSERT INTO users (name) VALUES ('Alice')",
			dialect:    "postgres",
			wantValid:  false,
			wantReason: "statement type *ast.InsertStatement is not allowed",
			wantErr:    ErrNonSelectQuery,
		},
		{
			name:       "unknown dialect falls back to generic",
			sql:        "INSERT INTO users (name) VALUES ('Alice')",
			dialect:    "unknown",
			wantValid:  false,
			wantReason: "statement type *ast.InsertStatement is not allowed",
			wantErr:    ErrNonSelectQuery,
		},
		{
			name:       "empty with dialect",
			sql:        "",
			dialect:    "sqlite",
			wantValid:  false,
			wantReason: "empty SQL",
			wantErr:    ErrParseError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := ValidateWithDialect(tt.sql, tt.dialect)
			if tt.wantErr == nil {
				assert.NoError(t, err)
				assert.True(t, result.Valid)
				assert.Equal(t, "ok", result.Reason)
			} else {
				assert.True(t, errors.Is(err, tt.wantErr), "expected %v, got %v", tt.wantErr, err)
				assert.False(t, result.Valid)
				if tt.wantReason != "" {
					assert.Contains(t, result.Reason, tt.wantReason)
				}
			}
		})
	}
}

func TestValidateNormalized(t *testing.T) {
	result, err := Validate("  SELECT * FROM users  ")
	assert.NoError(t, err)
	assert.True(t, result.Valid)
	assert.Equal(t, "SELECT * FROM users", result.Normalized)
}
