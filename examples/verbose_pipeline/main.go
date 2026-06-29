// Verbose pipeline example — runs ONE Vietnamese question through the full
// N-rep pipeline and prints every stage in human-readable form.
//
//   export GOOGLE_API_KEY=...
//   go run examples/verbose_pipeline/main.go
//
// Use this to debug: see exactly which schema-linking format selected which
// tables, what each candidate generated, what each candidate returned when
// executed, and how the two-stage selector picked the final SQL.
//
// The default config in text2sql.New mixes Gemini + OpenAI candidates; for
// Google-only keys you can override by setting TEXT2SQL_FAST=1 which switches
// the pipeline to a single Gemini schema-link + single Gemini candidate.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/rl1809/text2sql"
	"github.com/rl1809/text2sql/examples/internal/testschema"
	"github.com/rl1809/text2sql/internal/generation"
	"github.com/rl1809/text2sql/internal/logging"
)

func main() {
	// ── 1. Đọc API key + model ──────────────────────────────────────────────
	apiKey := os.Getenv("GOOGLE_API_KEY")
	if apiKey == "" {
		log.Fatalf("GOOGLE_API_KEY chưa được set — cần API key cho Gemini")
	}
	model := os.Getenv("TEXT2SQL_MODEL")
	if model == "" {
		model = "gemini-3.5-flash"
	}
	fast := os.Getenv("TEXT2SQL_FAST") == "1"

	// ── 2. Mở DB + tạo schema mẫu (tiếng Việt không dấu) ─────────────────────
	db, err := sql.Open("sqlite3", "verbose.db")
	if err != nil {
		log.Fatalf("mo db: %v", err)
	}
	defer db.Close()
	defer os.Remove("verbose.db")
	if err := testschema.InitSchema(db); err != nil {
		log.Fatalf("khoi tao schema: %v", err)
	}

	// ── 3. Câu hỏi tiếng Việt — chỉ MỘT câu ─────────────────────────────────
	question := "Liệt kê tên người dùng và tổng tiền đơn hàng, sắp xếp theo tổng tiền giảm dần."

	fmt.Printf("\n════════════════════════════════════════════════════════════════\n")
	fmt.Printf("Câu hỏi: %s\n", question)
	fmt.Printf("Model:   %s\n", model)
	fmt.Printf("Mode:    %s\n", modeLabel(fast))
	fmt.Printf("Bắt đầu...\n")
	fmt.Printf("════════════════════════════════════════════════════════════════\n\n")

	start := time.Now()
	var sqlStr string

	if fast {
		// Mode nhanh: dùng PresetFast thay vì raw config
		t2s, ierr := text2sql.New(db, "sqlite", "gemini", apiKey, model,
			text2sql.WithPreset(text2sql.PresetFast),
			text2sql.WithRewriteRetries(0),
		)
		if ierr != nil {
			log.Fatalf("tao text2sql: %v", ierr)
		}
		sqlStr, err = t2s.TextToSQL(context.Background(), question)
	} else {
		// Mode mặc định: dùng PresetQuality (3 schema-link + 5 candidate)
		t2s, ierr := text2sql.New(db, "sqlite", "gemini", apiKey, model,
			text2sql.WithStructuredLogger(createStructuredLogger()),
		)
		if ierr != nil {
			log.Fatalf("tao text2sql: %v", ierr)
		}
		sqlStr, err = t2s.TextToSQL(context.Background(), question)
	}
	if err != nil {
		log.Fatalf("LOI: %v", err)
	}

	fmt.Printf("\n════════════════════════════════════════════════════════════════\n")
	fmt.Printf("KẾT QUẢ (sau %s):\n", time.Since(start).Round(time.Millisecond))
	fmt.Printf("────────────────────────────────────────────────────────────────\n")
	fmt.Printf("SQL sinh ra:\n  %s\n", sqlStr)

	rows, err := db.Query(sqlStr)
	if err != nil {
		fmt.Printf("(Lỗi khi chạy SQL: %v)\n", err)
		return
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	fmt.Printf("Cột kết quả: %v\n", cols)
	for rows.Next() {
		ptrs := make([]any, len(cols))
		for i := range ptrs {
			v := new([]byte)
			ptrs[i] = v
		}
		if err := rows.Scan(ptrs...); err != nil {
			fmt.Printf("Lỗi scan: %v\n", err)
			break
		}
		fmt.Print("  ")
		for i, p := range ptrs {
			if i > 0 {
				fmt.Print(" | ")
			}
			if b, ok := p.(*[]byte); ok {
				fmt.Print(string(*b))
			} else {
				fmt.Printf("%v", p)
			}
		}
		fmt.Println()
	}
	fmt.Printf("════════════════════════════════════════════════════════════════\n")
}

// createStructuredLogger returns a structured logger that prints pipeline stages.
func createStructuredLogger() *logging.Logger {
	return logging.New(logging.LevelInfo)
}

// loadFewShotExamples reads the first n examples from the paper-aligned few-shot
// JSON file and converts them into generation.Example.
func loadFewShotExamples(path string, n int) ([]generation.Example, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve path: %w", err)
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", abs, err)
	}

	var rows []struct {
		DBID      string `json:"db_id"`
		Question  string `json:"question"`
		Evidence  string `json:"evidence"`
		SQL       string `json:"SQL"`
		MACSchema string `json:"mac_schema"`
		MSchema   string `json:"m_schema"`
		SQLCreate string `json:"sql_create"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("parse JSON: %w", err)
	}

	if n > len(rows) {
		n = len(rows)
	}
	out := make([]generation.Example, 0, n)
	for i := 0; i < n; i++ {
		r := rows[i]
		out = append(out, generation.Example{
			Question: r.Question,
			SQL:      r.SQL,
			Evidence: r.Evidence,
			DBID:     r.DBID,
			Schemas: map[string]string{
				"mac_schema": r.MACSchema,
				"m_schema":   r.MSchema,
				"sql_create": r.SQLCreate,
			},
		})
	}
	return out, nil
}

func modeLabel(fast bool) string {
	if fast {
		return "PresetFast (1 schema-link + 1 candidate, thuần Gemini)"
	}
	return "PresetQuality (mặc định: 3 schema-link + 5 candidate)"
}

// dbWrapper implements text2sql.DialectDB locally (re-exported from pipeline).
type dbWrapper struct {
	db      *sql.DB
	dialect string
}

func (w *dbWrapper) DB() *sql.DB    { return w.db }
func (w *dbWrapper) Dialect() string { return w.dialect }
