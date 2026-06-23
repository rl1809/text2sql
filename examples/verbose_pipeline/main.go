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
	"github.com/rl1809/text2sql/internal/linking"
	"github.com/rl1809/text2sql/internal/llm"
	"github.com/rl1809/text2sql/internal/pipeline"
	"github.com/rl1809/text2sql/internal/representation"
	"github.com/rl1809/text2sql/internal/schema"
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

	// ── 4. Logger callback — đây là phần "in đầy đủ log" ─────────────────────
	logger := stageLogger()

	fmt.Printf("\n════════════════════════════════════════════════════════════════\n")
	fmt.Printf("Câu hỏi: %s\n", question)
	fmt.Printf("Model:   %s\n", model)
	fmt.Printf("Mode:    %s\n", modeLabel(fast))
	fmt.Printf("Bắt đầu...\n")
	fmt.Printf("════════════════════════════════════════════════════════════════\n\n")

	start := time.Now()
	var sqlStr string

	if fast {
		// Mode nhanh: 1 schema-link + 1 candidate, thuần Gemini, không đụng
		// tới OpenAI. Dùng để debug tiết kiệm quota.
		sqlStr, err = runFastGemini(db, apiKey, model, question, logger)
	} else {
		// Mode mặc định: dùng public API text2sql.New (3 schema-link + 5 candidate
		// = 8 LLM calls). Cần cả GOOGLE_API_KEY và OPENAI_API_KEY nếu muốn đủ.
		t2s, ierr := text2sql.New(db, "sqlite", "gemini", apiKey, model, text2sql.WithLogger(logger))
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

// runFastGemini builds a pipeline with a single Gemini schema-link + single
// Gemini candidate. Much faster than the default 8-LLM-call setup; works
// with only GOOGLE_API_KEY.
func runFastGemini(db *sql.DB, apiKey, model, question string, logger func(string, ...any)) (string, error) {
	inner, err := llm.NewClient("gemini", apiKey, model, "")
	if err != nil {
		return "", fmt.Errorf("tao LLM client: %w", err)
	}
	client := newTracedClient(inner, "gemini")

	fewShot, err := loadFewShotExamples("fewshot_data/fewshot_examples.json", 3)
	if err != nil {
		log.Printf("canh bao: khong load duoc few-shot (%v) — pipeline se chay khong co vi du", err)
	}

	pipe := pipeline.NewPipeline(pipeline.Config{
		SchemaLinkCandidates: []pipeline.SchemaLinkConfig{
			{Format: representation.MACSchema, Provider: "gemini", Model: model},
		},
		CandidateConfigs: []pipeline.CandidateConfig{
			{Format: representation.MACSchema, Filtering: linking.Full, Provider: "gemini", Model: model},
		},
		LLM:                 client,
		SelectorLLM:         client,
		Dialect:             "sqlite",
		SelectorModel:       model,
		DefaultFewShotCount: 3,
		RewriteMaxRetries:   0,
		Logger:              logger,
		FewShotExamples:     fewShot,
	})

	// DialectDB is re-exported from the public text2sql package.
	wrapper := &dbWrapper{db: db, dialect: "sqlite"}
	opts := schema.DefaultIntrospectOptions()

	sqlStr, _, err := pipe.TextToSQL(context.Background(), question, wrapper, opts)
	return sqlStr, err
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
		return "TEXT2SQL_FAST=1 (1 schema-link + 1 candidate, thuần Gemini)"
	}
	return "mặc định (3 schema-link + 5 candidate, mix Gemini + OpenAI)"
}

// stageLogger returns a logger function that pretty-prints each pipeline
// stage with elapsed timestamps.
func stageLogger() func(string, ...any) {
	start := time.Now()
	return func(format string, args ...any) {
		ts := time.Since(start).Round(10 * time.Millisecond)
		line := fmt.Sprintf(format, args...)
		fmt.Printf("  [%8s] %s\n", ts, line)
	}
}

// dbWrapper implements text2sql.DialectDB locally (re-exported from pipeline).
type dbWrapper struct {
	db      *sql.DB
	dialect string
}

func (w *dbWrapper) DB() *sql.DB    { return w.db }
func (w *dbWrapper) Dialect() string { return w.dialect }
