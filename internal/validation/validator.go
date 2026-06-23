// Package validation provides SQL safety validation for the text2sql pipeline.
// It uses GoSQLX to parse SQL into an AST and walks the tree to determine
// whether a query is safe to execute. This replaces regex-based keyword
// matching with a proper SQL parser, providing reliable detection of
// non-SELECT statements regardless of SQL formatting or content.
package validation

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ajitpratap0/GoSQLX/pkg/gosqlx"
	"github.com/ajitpratap0/GoSQLX/pkg/sql/ast"
	"github.com/ajitpratap0/GoSQLX/pkg/sql/keywords"
)

// Sentinel errors returned by Validate.
var (
	// ErrParseError is returned when the SQL cannot be parsed.
	ErrParseError = errors.New("validation: failed to parse SQL")
	// ErrNonSelectQuery is returned when the SQL is not a read-only SELECT statement.
	ErrNonSelectQuery = errors.New("validation: SQL must be a read-only SELECT statement")
)

// Result holds the result of SQL validation.
type Result struct {
	Valid      bool
	Reason     string
	Normalized string
}

// Validate checks that the SQL is a safe, read-only SELECT query using
// GoSQLX to walk the AST. It supports SQLite, MySQL, and PostgreSQL dialects.
func Validate(sql string) (*Result, error) {
	sql = strings.TrimSpace(sql)
	if sql == "" {
		return &Result{Valid: false, Reason: "empty SQL"}, ErrParseError
	}

	dialect := sqlDialect("")
	tree, err := gosqlx.ParseWithDialect(sql, dialect)
	if err != nil {
		return &Result{Valid: false, Reason: fmt.Sprintf("parse error: %v", err), Normalized: sql}, ErrParseError
	}

	if len(tree.Statements) == 0 {
		return &Result{Valid: false, Reason: "no statements in query", Normalized: sql}, ErrParseError
	}

	// Only the first statement is relevant; reject multi-statement queries.
	if len(tree.Statements) > 1 {
		return &Result{Valid: false, Reason: "multiple statements not allowed", Normalized: sql}, ErrNonSelectQuery
	}

	stmt := tree.Statements[0]
	if !isReadOnly(stmt) {
		return &Result{Valid: false, Reason: fmt.Sprintf("statement type %T is not allowed", stmt), Normalized: sql}, ErrNonSelectQuery
	}

	return &Result{Valid: true, Reason: "ok", Normalized: sql}, nil
}

// ValidateWithDialect is like Validate but uses the specified dialect for parsing.
func ValidateWithDialect(sql, dialect string) (*Result, error) {
	sql = strings.TrimSpace(sql)
	if sql == "" {
		return &Result{Valid: false, Reason: "empty SQL"}, ErrParseError
	}

	tree, err := gosqlx.ParseWithDialect(sql, sqlDialect(dialect))
	if err != nil {
		return &Result{Valid: false, Reason: fmt.Sprintf("parse error: %v", err), Normalized: sql}, ErrParseError
	}

	if len(tree.Statements) == 0 {
		return &Result{Valid: false, Reason: "no statements in query", Normalized: sql}, ErrParseError
	}
	if len(tree.Statements) > 1 {
		return &Result{Valid: false, Reason: "multiple statements not allowed", Normalized: sql}, ErrNonSelectQuery
	}

	stmt := tree.Statements[0]
	if !isReadOnly(stmt) {
		return &Result{Valid: false, Reason: fmt.Sprintf("statement type %T is not allowed", stmt), Normalized: sql}, ErrNonSelectQuery
	}

	return &Result{Valid: true, Reason: "ok", Normalized: sql}, nil
}

// isReadOnly returns true if stmt is a safe, read-only SELECT-like query.
// All DML (INSERT, UPDATE, DELETE, MERGE) and DDL statements are rejected.
func isReadOnly(stmt ast.Statement) bool {
	switch stmt.(type) {
	case *ast.SelectStatement:
		return true
	default:
		return false
	}
}

// sqlDialect maps our dialect names to GoSQLX's keywords.SQLDialect.
func sqlDialect(dialect string) keywords.SQLDialect {
	switch strings.ToLower(dialect) {
	case "sqlite", "sqlite3":
		return keywords.DialectSQLite
	case "mysql", "mariadb":
		return keywords.DialectMySQL
	case "postgres", "postgresql":
		return keywords.DialectPostgreSQL
	default:
		return keywords.DialectGeneric
	}
}
