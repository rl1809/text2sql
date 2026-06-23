// Package main provides the text2sql command-line tool.
package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"

	_ "github.com/mattn/go-sqlite3"
	"github.com/spf13/cobra"

	"github.com/rl1809/text2sql"
	"github.com/rl1809/text2sql/internal/schema"
)

var (
	flagDBURI    string
	flagDialect  string
	flagProvider string
	flagModel    string
	flagAPIKey   string
	flagExec     bool
)

func main() {
	root := &cobra.Command{
		Use:   "github.com/rl1809/text2sql",
		Short: "text-to-SQL using N-Rep pipeline",
	}

	root.PersistentFlags().StringVar(&flagDBURI, "db-uri", "", "Database URI (e.g., sqlite:///path/to/db.sqlite)")
	root.PersistentFlags().StringVar(&flagDialect, "dialect", "sqlite", "SQL dialect: sqlite, mysql, postgres")
	root.PersistentFlags().StringVar(&flagProvider, "provider", "openai", "LLM provider: openai, anthropic, gemini, azure, openrouter")
	root.PersistentFlags().StringVar(&flagModel, "model", "", "LLM model name (auto-selected if empty)")
	root.PersistentFlags().StringVar(&flagAPIKey, "api-key", "", "API key (or set OPENAI_API_KEY, ANTHROPIC_API_KEY, GOOGLE_API_KEY)")
	root.PersistentFlags().BoolVar(&flagExec, "execute", true, "Execute the generated SQL against the database")

	root.AddCommand(generateCmd())
	root.AddCommand(introspectCmd())

	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func resolveAPIKey() string {
	if flagAPIKey != "" {
		return flagAPIKey
	}
	switch flagProvider {
	case "openai", "openrouter", "azure":
		return os.Getenv("OPENAI_API_KEY")
	case "anthropic":
		return os.Getenv("ANTHROPIC_API_KEY")
	case "gemini":
		return os.Getenv("GOOGLE_API_KEY")
	default:
		return os.Getenv("OPENAI_API_KEY")
	}
}

func openDB() (*sql.DB, string) {
	if flagDBURI == "" {
		return nil, ""
	}
	driver := "sqlite3"
	dsn := flagDBURI
	if len(dsn) > 8 && dsn[:8] == "sqlite://" {
		dsn = dsn[8:]
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	return db, driver
}

func newClient(db *sql.DB) *text2sql.Text2SQL {
	apiKey := resolveAPIKey()
	if apiKey == "" {
		fmt.Fprintln(os.Stderr, "Error: no API key found. Set --api-key or set an env var (OPENAI_API_KEY, ANTHROPIC_API_KEY, GOOGLE_API_KEY)")
		os.Exit(1)
	}

	client, err := text2sql.New(db, flagDialect, flagProvider, apiKey, flagModel)
	if err != nil {
		log.Fatalf("create text2sql: %v", err)
	}
	return client
}

func generateCmd() *cobra.Command {
	var question string

	cmd := &cobra.Command{
		Use:   "generate [question]",
		Short: "Generate SQL from a natural language question",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := context.Background()
			db, _ := openDB()
			if db != nil {
				defer db.Close()
			}

			client := newClient(db)

			s, err := schema.Introspect(ctx, db, flagDialect, schema.DefaultIntrospectOptions())
			if err != nil {
				return fmt.Errorf("introspect schema: %w", err)
			}
			fmt.Printf("Schema: %d table(s) found\n\n", len(s.Tables))

			sqlStr, err := client.GenerateSQL(ctx, args[0], *s)
			if err != nil {
				return fmt.Errorf("generate SQL: %w", err)
			}

			fmt.Println("Generated SQL:")
			fmt.Println(sqlStr)
			fmt.Println()

			if flagExec && db != nil {
				fmt.Println("Executing...")
				rows, err := db.QueryContext(ctx, sqlStr)
				if err != nil {
					fmt.Printf("  Execution error: %v\n", err)
				} else {
					defer rows.Close()
					cols, _ := rows.Columns()
					fmt.Printf("  Columns: %v\n", cols)
					count := 0
					for rows.Next() {
						count++
					}
					fmt.Printf("  Rows returned: %d\n", count)
				}
			}

			return nil
		},
	}

	cmd.Flags().StringVarP(&question, "question", "q", "", "Natural language question (or pass as positional arg)")
	cmd.MarkFlagCustom("question", "question")
	return cmd
}

func introspectCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "introspect",
		Short: "Introspect the database schema and print it",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := context.Background()
			db, _ := openDB()
			if db == nil {
				fmt.Fprintln(os.Stderr, "Error: --db-uri is required for introspect")
				os.Exit(1)
			}
			defer db.Close()

			s, err := schema.Introspect(ctx, db, flagDialect, schema.DefaultIntrospectOptions())
			if err != nil {
				return fmt.Errorf("introspect: %w", err)
			}

			fmt.Printf("Database: %s (%d tables)\n\n", s.DBName, len(s.Tables))
			for _, tbl := range s.Tables {
				fmt.Printf("# Table: %s\n", tbl.Name)
				for _, col := range tbl.Columns {
					pk := ""
					if col.IsPrimaryKey {
						pk = " [PK]"
					}
					fk := ""
					if col.IsForeignKey {
						fk = " [FK]"
					}
					fmt.Printf("  - %s %s%s%s\n", col.Name, col.Type, pk, fk)
				}
				for _, fk := range tbl.ForeignKeys {
					fmt.Printf("  FK: %s.%s -> %s.%s\n", tbl.Name, fk.Column, fk.ReferencedTable, fk.ReferencedColumn)
				}
				fmt.Println()
			}

			return nil
		},
	}
	return cmd
}
