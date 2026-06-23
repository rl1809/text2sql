package schema

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// IntrospectOptions controls how introspection behaves.
type IntrospectOptions struct {
	// SampleValuesPerColumn limits how many sample values to extract per column.
	// Set to 0 to disable sample value extraction.
	SampleValuesPerColumn int
	// MaxColumnsPerTable limits sample extraction to tables with at most this many columns.
	MaxColumnsPerTable int
}

// DefaultIntrospectOptions returns sensible defaults.
func DefaultIntrospectOptions() IntrospectOptions {
	return IntrospectOptions{
		SampleValuesPerColumn: 5,
		MaxColumnsPerTable:    50,
	}
}

// Introspect reads the schema from a connected database.
// It supports SQLite, MySQL, and PostgreSQL dialects.
func Introspect(ctx context.Context, db *sql.DB, dialect string, opts IntrospectOptions) (*Schema, error) {
	switch dialect {
	case "sqlite":
		return introspectSQLite(ctx, db, opts)
	case "mysql":
		return introspectMySQL(ctx, db, opts)
	case "postgres", "postgresql":
		return introspectPostgres(ctx, db, opts)
	default:
		return introspectSQLite(ctx, db, opts)
	}
}

func introspectSQLite(ctx context.Context, db *sql.DB, opts IntrospectOptions) (*Schema, error) {
	// Get all tables
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("introspect sqlite tables: %w", err)
	}
	defer rows.Close()

	var tableNames []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("scan table name: %w", err)
		}
		tableNames = append(tableNames, name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	tables := make([]Table, 0, len(tableNames))
	for _, tbl := range tableNames {
		t, err := introspectSQLiteTable(ctx, db, tbl, opts)
		if err != nil {
			return nil, fmt.Errorf("introspect table %q: %w", tbl, err)
		}
		tables = append(tables, *t)
	}

	return &Schema{DBName: "sqlite", Tables: tables}, nil
}

func introspectSQLiteTable(ctx context.Context, db *sql.DB, tbl string, opts IntrospectOptions) (*Table, error) {
	// Get column info via PRAGMA
	rows, err := db.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%s)", tbl))
	if err != nil {
		return nil, fmt.Errorf("PRAGMA table_info: %w", err)
	}
	defer rows.Close()

	var cols []Column
	pkCols := make(map[int]string) // cid -> name

	for rows.Next() {
		var cid int
		var col Column
		var pk int
		// PRAGMA table_info returns 6 columns in older SQLite versions
		// and 7 columns (with hidden column) in SQLite 3.37+.
		// Detect the count and scan accordingly.
		colNames, err := rows.Columns()
		if err != nil {
			return nil, fmt.Errorf("get columns: %w", err)
		}
		numCols := len(colNames)

		// Scan into a dynamic slice based on detected column count.
		vals := make([]any, numCols)
		valPtrs := make([]any, numCols)
		for i := range vals {
			valPtrs[i] = &vals[i]
		}
		if err := rows.Scan(valPtrs...); err != nil {
			return nil, fmt.Errorf("scan column: %w", err)
		}

		// Map values: cid=0, name=1, type=2, notnull=3, dflt=4, pk=5, [hidden=6]
		if numCols >= 1 {
			if v, ok := vals[0].(int64); ok {
				cid = int(v)
			}
		}
		if numCols >= 2 {
			if v, ok := vals[1].(string); ok {
				col.Name = v
			}
		}
		if numCols >= 3 {
			if v, ok := vals[2].(string); ok {
				col.Type = strings.ToUpper(v)
			}
		}
		if numCols >= 6 {
			if v, ok := vals[5].(int64); ok {
				pk = int(v)
			}
		}
		col.IsPrimaryKey = pk > 0
		if pk > 0 {
			pkCols[cid] = col.Name
		}
		cols = append(cols, col)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Get foreign keys
	fkRows, err := db.QueryContext(ctx, fmt.Sprintf("PRAGMA foreign_key_list(%s)", tbl))
	if err != nil {
		return nil, fmt.Errorf("PRAGMA foreign_key_list: %w", err)
	}
	defer fkRows.Close()

	var fks []ForeignKey
	for fkRows.Next() {
		var fk ForeignKey
		// PRAGMA foreign_key_list returns 4 columns in older SQLite and 8 in newer (with ON DELETE/UPDATE/RULE/KEY).
		// Use dynamic detection like table_info above.
		fkColNames, err := fkRows.Columns()
		if err != nil {
			return nil, fmt.Errorf("get FK columns: %w", err)
		}
		numCols := len(fkColNames)

		vals := make([]any, numCols)
		valPtrs := make([]any, numCols)
		for i := range vals {
			valPtrs[i] = &vals[i]
		}
		if err := fkRows.Scan(valPtrs...); err != nil {
			return nil, fmt.Errorf("scan FK: %w", err)
		}

		// Map: seq=0, table=1, from=2, to=3, [on_delete=4, on_update=5, match=6, id=7]
		if numCols >= 2 {
			if v, ok := vals[1].(string); ok {
				fk.ReferencedTable = v
			}
		}
		if numCols >= 3 {
			if v, ok := vals[2].(string); ok {
				fk.Column = v
			}
		}
		if numCols >= 4 {
			if v, ok := vals[3].(string); ok {
				fk.ReferencedColumn = v
			}
		}
		fks = append(fks, fk)
	}
	if err := fkRows.Err(); err != nil {
		return nil, err
	}

	// Mark FK columns
	for i := range cols {
		for _, fk := range fks {
			if fk.Column == cols[i].Name {
				cols[i].IsForeignKey = true
			}
		}
	}

	// Extract sample values if requested
	if opts.SampleValuesPerColumn > 0 && len(cols) <= opts.MaxColumnsPerTable {
		extractSampleValues(ctx, db, tbl, cols, opts.SampleValuesPerColumn)
	}

	return &Table{Name: tbl, Columns: cols, ForeignKeys: fks}, nil
}

func introspectMySQL(ctx context.Context, db *sql.DB, opts IntrospectOptions) (*Schema, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT TABLE_NAME
		FROM INFORMATION_SCHEMA.TABLES
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_TYPE = 'BASE TABLE'
		ORDER BY TABLE_NAME`)
	if err != nil {
		return nil, fmt.Errorf("introspect mysql tables: %w", err)
	}
	defer rows.Close()

	var tables []Table
	for rows.Next() {
		var tblName string
		if err := rows.Scan(&tblName); err != nil {
			return nil, err
		}
		t, err := introspectMySQLTable(ctx, db, tblName, opts)
		if err != nil {
			return nil, fmt.Errorf("table %q: %w", tblName, err)
		}
		tables = append(tables, *t)
	}
	return &Schema{DBName: "mysql", Tables: tables}, rows.Err()
}

func introspectMySQLTable(ctx context.Context, db *sql.DB, tbl string, opts IntrospectOptions) (*Table, error) {
	colRows, err := db.QueryContext(ctx, `
		SELECT COLUMN_NAME, COLUMN_TYPE, COLUMN_KEY, COLUMN_COMMENT,
		       IF(COLUMN_DEFAULT IS NULL, '', COLUMN_DEFAULT)
		FROM INFORMATION_SCHEMA.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?
		ORDER BY ORDINAL_POSITION`, tbl)
	if err != nil {
		return nil, err
	}
	defer colRows.Close()

	var cols []Column
	for colRows.Next() {
		var c Column
		var key, comment, dflt sql.NullString
		if err := colRows.Scan(&c.Name, &c.Type, &key, &comment, &dflt); err != nil {
			return nil, err
		}
		c.IsPrimaryKey = key.String == "PRI"
		c.IsForeignKey = key.String == "MUL"
		c.Description = comment.String
		cols = append(cols, c)
	}
	if err := colRows.Err(); err != nil {
		return nil, err
	}

	// Foreign keys
	fkRows, err := db.QueryContext(ctx, `
		SELECT COLUMN_NAME, REFERENCED_TABLE_NAME, REFERENCED_COLUMN_NAME
		FROM INFORMATION_SCHEMA.KEY_COLUMN_USAGE
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?
		  AND REFERENCED_TABLE_NAME IS NOT NULL`, tbl)
	if err != nil {
		return nil, err
	}
	defer fkRows.Close()

	var fks []ForeignKey
	for fkRows.Next() {
		var fk ForeignKey
		if err := fkRows.Scan(&fk.Column, &fk.ReferencedTable, &fk.ReferencedColumn); err != nil {
			return nil, err
		}
		fks = append(fks, fk)
	}

	if opts.SampleValuesPerColumn > 0 && len(cols) <= opts.MaxColumnsPerTable {
		extractSampleValues(ctx, db, tbl, cols, opts.SampleValuesPerColumn)
	}

	return &Table{Name: tbl, Columns: cols, ForeignKeys: fks}, nil
}

func introspectPostgres(ctx context.Context, db *sql.DB, opts IntrospectOptions) (*Schema, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT table_name
		FROM information_schema.tables
		WHERE table_schema = 'public'
		ORDER BY table_name`)
	if err != nil {
		return nil, fmt.Errorf("introspect pg tables: %w", err)
	}
	defer rows.Close()

	var tables []Table
	for rows.Next() {
		var tblName string
		if err := rows.Scan(&tblName); err != nil {
			return nil, err
		}
		t, err := introspectPostgresTable(ctx, db, tblName, opts)
		if err != nil {
			return nil, fmt.Errorf("table %q: %w", tblName, err)
		}
		tables = append(tables, *t)
	}
	return &Schema{DBName: "postgres", Tables: tables}, rows.Err()
}

func introspectPostgresTable(ctx context.Context, db *sql.DB, tbl string, opts IntrospectOptions) (*Table, error) {
	colRows, err := db.QueryContext(ctx, `
		SELECT c.column_name, c.data_type, c.column_key, c.column_comment,
		       (SELECT COUNT(*) > 0 FROM information_schema.table_constraints tc
		        JOIN information_schema.key_column_usage kcu
		          ON tc.constraint_name = kcu.constraint_name
		        WHERE tc.table_name = c.table_name
		          AND tc.table_schema = c.table_schema
		          AND tc.constraint_type = 'PRIMARY KEY'
		          AND kcu.column_name = c.column_name) AS is_pk,
		       (SELECT tc2.table_name FROM information_schema.table_constraints tc2
		        JOIN information_schema.key_column_usage kcu2
		          ON tc2.constraint_name = kcu2.constraint_name
		        WHERE tc2.table_schema = c.table_schema
		          AND tc2.constraint_type = 'FOREIGN KEY'
		          AND kcu2.table_name = c.table_name
		          AND kcu2.column_name = c.column_name) AS fk_ref
		FROM (
			SELECT column_name, data_type, 'base' AS column_key, '' AS column_comment,
			       table_name, table_schema
			FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = $1
		) c
		LEFT JOIN (
			SELECT column_name, obj_description((table_schema || '.' || table_name)::regclass, 'pg_class') AS column_comment
			FROM information_schema.columns WHERE table_schema = 'public' AND table_name = $1
		) cm ON c.column_name = cm.column_name
		ORDER BY c.column_name`, tbl)
	if err != nil {
		return nil, err
	}
	defer colRows.Close()

	var cols []Column
	for colRows.Next() {
		var c Column
		var fkRef sql.NullString
		var isPK bool
		var colComment sql.NullString
		if err := colRows.Scan(&c.Name, &c.Type, &c.Description, &colComment, &isPK, &fkRef); err != nil {
			return nil, err
		}
		if colComment.Valid && colComment.String != "" {
			c.Description = colComment.String
		}
		c.IsPrimaryKey = isPK
		c.IsForeignKey = fkRef.Valid
		cols = append(cols, c)
	}
	if err := colRows.Err(); err != nil {
		return nil, err
	}

	// Get foreign keys properly
	fkRows, err := db.QueryContext(ctx, `
		SELECT kcu.column_name, ccu.table_name AS foreign_table_name, ccu.column_name AS foreign_column_name
		FROM information_schema.table_constraints AS tc
		JOIN information_schema.key_column_usage AS kcu
		  ON tc.constraint_name = kcu.constraint_name
		JOIN information_schema.constraint_column_usage AS ccu
		  ON ccu.constraint_name = tc.constraint_name
		WHERE tc.constraint_type = 'FOREIGN KEY'
		  AND tc.table_name = $1 AND tc.table_schema = 'public'`, tbl)
	if err != nil {
		return nil, err
	}
	defer fkRows.Close()

	var fks []ForeignKey
	for fkRows.Next() {
		var fk ForeignKey
		if err := fkRows.Scan(&fk.Column, &fk.ReferencedTable, &fk.ReferencedColumn); err != nil {
			return nil, err
		}
		fks = append(fks, fk)
	}

	if opts.SampleValuesPerColumn > 0 && len(cols) <= opts.MaxColumnsPerTable {
		extractSampleValues(ctx, db, tbl, cols, opts.SampleValuesPerColumn)
	}

	return &Table{Name: tbl, Columns: cols, ForeignKeys: fks}, nil
}

// DialectFromDriverName returns a guess of the SQL dialect from the driver name.
func DialectFromDriverName(driver string) string {
	switch driver {
	case "sqlite3":
		return "sqlite"
	case "mysql":
		return "mysql"
	case "pgx", "postgres":
		return "postgres"
	default:
		return "sqlite"
	}
}
