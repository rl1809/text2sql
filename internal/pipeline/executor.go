package pipeline

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/rl1809/text2sql/internal/validation"
)

// Executor executes SQL queries against a database with safety constraints.
type Executor struct {
	db       *sql.DB
	dialect  string
	rowLimit int
	timeout  time.Duration
}

// ExecutorConfig holds configuration for the SQL executor.
type ExecutorConfig struct {
	DB        *sql.DB
	Dialect   string // "sqlite", "mysql", "postgres"
	RowLimit  int
	Timeout   time.Duration
}

// NewExecutor creates a new SQL executor.
func NewExecutor(cfg ExecutorConfig) *Executor {
	if cfg.RowLimit == 0 {
		cfg.RowLimit = 1000
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 10 * time.Second
	}
	if cfg.Dialect == "" {
		cfg.Dialect = "sqlite"
	}
	return &Executor{
		db:       cfg.DB,
		dialect:  cfg.Dialect,
		rowLimit: cfg.RowLimit,
		timeout:  cfg.Timeout,
	}
}

// Result represents the result of executing a SQL query.
type Result struct {
	Columns []string
	Rows    [][]any
}

// Execute runs a SQL query and returns the results as a list of maps.
func (e *Executor) Execute(ctx context.Context, sql string) ([]map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, e.timeout)
	defer cancel()

	rows, err := e.db.QueryContext(ctx, sql)
	if err != nil {
		return nil, fmt.Errorf("execute query: %w", err)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("get columns: %w", err)
	}

	var results []map[string]any
	for rows.Next() {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		vals := make([]any, len(cols))
		vPtrs := make([]any, len(cols))
		for i := range vals {
			vPtrs[i] = &vals[i]
		}
		if err := rows.Scan(vPtrs...); err != nil {
			return nil, fmt.Errorf("scan row: %w", err)
		}

		row := make(map[string]any, len(cols))
		for i, col := range cols {
			val := vals[i]
			if f, ok := val.(float64); ok {
				if math.IsNaN(f) {
					row[col] = "NaN"
				} else {
					row[col] = math.Round(f*1e9) / 1e9
				}
			} else {
				row[col] = val
			}
		}
		results = append(results, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows error: %w", err)
	}

	return results, nil
}

// ExecuteWithLimit validates, adds LIMIT, and executes the query.
func (e *Executor) ExecuteWithLimit(ctx context.Context, sql string) (*Result, error) {
	// Validate before executing.
	safe, reason := ValidateSQL(sql, e.dialect)
	if safe == "" {
		return nil, fmt.Errorf("validation failed: %s", reason)
	}

	// Add LIMIT if not present.
	safeSQL := addLimit(safe, e.rowLimit)

	rows, err := e.Execute(ctx, safeSQL)
	if err != nil {
		return nil, err
	}

	if len(rows) == 0 {
		return &Result{Rows: nil}, nil
	}

	cols := make([]string, 0, len(rows[0]))
	for k := range rows[0] {
		cols = append(cols, k)
	}

	flatRows := make([][]any, len(rows))
	for i, r := range rows {
		row := make([]any, len(cols))
		for j, c := range cols {
			row[j] = r[c]
		}
		flatRows[i] = row
	}

	return &Result{Columns: cols, Rows: flatRows}, nil
}

// ValidateSQL performs SQL safety validation using GoSQLX AST parsing.
// It parses the SQL and checks that the top-level statement is SELECT or WITH.
func ValidateSQL(sql, dialect string) (string, string) {
	result, err := validation.ValidateWithDialect(sql, dialect)
	if err != nil {
		return "", result.Reason
	}
	if !result.Valid {
		return "", result.Reason
	}
	return result.Normalized, ""
}

// addLimit appends LIMIT if the SQL doesn't already have it.
func addLimit(sql string, limit int) string {
	if !containsLimit(sql) {
		return fmt.Sprintf("%s LIMIT %d", sql, limit)
	}
	return sql
}

func containsLimit(sql string) bool {
	upper := strings.ToUpper(sql)
	for _, prefix := range []string{" LIMIT ", "\nLIMIT ", ";\nLIMIT ", " LIMIT\n", ";\n LIMIT"} {
		if strings.Contains(upper, prefix) {
			return true
		}
	}
	return false
}
