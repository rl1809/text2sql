package pipeline

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/rl1809/text2sql/internal/linking"
	"github.com/rl1809/text2sql/internal/llm"
	"github.com/rl1809/text2sql/internal/representation"
	"github.com/rl1809/text2sql/internal/retrieval"
	"github.com/rl1809/text2sql/internal/schema"

	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testEmbeddingDB returns an in-memory SQLite DB populated with the test schema.
// It creates the nguoi_dung and don_hang tables with sample data.
func testEmbeddingDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", ":memory:")
	require.NoError(t, err)

	_, err = db.Exec(`
		CREATE TABLE nguoi_dung (
			id INTEGER PRIMARY KEY,
			ten TEXT NOT NULL,
			email TEXT,
			quoc_gia TEXT,
			ngay_tao TEXT
		);
		CREATE TABLE don_hang (
			id INTEGER PRIMARY KEY,
			nguoi_dung_id INTEGER,
			san_pham TEXT,
			so_tien REAL,
			trang_thai TEXT,
			FOREIGN KEY (nguoi_dung_id) REFERENCES nguoi_dung(id)
		);
	`)
	require.NoError(t, err)

	users := [][4]any{
		{1, "Nguyen Van A", "a@example.com", "Viet Nam"},
		{2, "Tran Thi B", "b@example.com", "My"},
		{3, "Le Van C", "c@example.com", "Viet Nam"},
		{4, "Pham Thi D", "d@example.com", "Anh"},
		{5, "Hoang Van E", "e@example.com", "Viet Nam"},
	}
	for _, u := range users {
		_, err = db.Exec("INSERT INTO nguoi_dung VALUES (?, ?, ?, ?, '2024-01-01')", u[0], u[1], u[2], u[3])
		require.NoError(t, err)
	}

	orders := [][5]any{
		{1, 1, "Laptop", 1200000.0, "hoan_thanh"},
		{2, 2, "Chuot", 25000.0, "hoan_thanh"},
		{3, 3, "Ban phim", 75000.0, "cho_xu_ly"},
		{4, 1, "Man hinh", 300000.0, "hoan_thanh"},
		{5, 4, "Tai nghe", 150000.0, "huy"},
		{6, 5, "Webcam", 80000.0, "hoan_thanh"},
		{7, 2, "Cap USB", 10000.0, "hoan_thanh"},
		{8, 3, "Ke laptop", 45000.0, "cho_xu_ly"},
	}
	for _, o := range orders {
		_, err = db.Exec("INSERT INTO don_hang VALUES (?, ?, ?, ?, ?)", o[0], o[1], o[2], o[3], o[4])
		require.NoError(t, err)
	}

	return db
}

// testEmbeddingSchema returns a hard-coded schema matching the test DB (testEmbeddingDB).
func testEmbeddingSchema() schema.Schema {
	return schema.Schema{
		DBName: "testdb",
		Tables: []schema.Table{
			{
				Name: "nguoi_dung",
				Columns: []schema.Column{
					{Name: "id", Type: "INTEGER", IsPrimaryKey: true},
					{Name: "ten", Type: "TEXT"},
					{Name: "email", Type: "TEXT"},
					{Name: "quoc_gia", Type: "TEXT"},
					{Name: "ngay_tao", Type: "TEXT"},
				},
				ForeignKeys: []schema.ForeignKey{},
			},
			{
				Name: "don_hang",
				Columns: []schema.Column{
					{Name: "id", Type: "INTEGER", IsPrimaryKey: true},
					{Name: "nguoi_dung_id", Type: "INTEGER"},
					{Name: "san_pham", Type: "TEXT"},
					{Name: "so_tien", Type: "REAL"},
					{Name: "trang_thai", Type: "TEXT"},
				},
				ForeignKeys: []schema.ForeignKey{
					{Column: "nguoi_dung_id", ReferencedTable: "nguoi_dung", ReferencedColumn: "id"},
				},
			},
		},
	}
}

// embeddingTestDataDir returns the absolute path to the fewshot_data directory.
func embeddingTestDataDir() string {
	_, file, _, _ := runtime.Caller(0)
	// file: .../internal/pipeline/embedding_test.go
	// Dir:  .../internal/pipeline
	// Dir:  .../internal
	// Dir:  .../  (project root)
	return filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(file))), "fewshot_data")
}

// newRealLLMOrSkipEmbedding creates a Gemini Flash LLM client or skips the test.
func newRealLLMOrSkipEmbedding(t *testing.T) llm.Client {
	t.Helper()
	apiKey := os.Getenv("GOOGLE_API_KEY")
	if apiKey == "" {
		t.Skip("GOOGLE_API_KEY not set — skipping real LLM test")
	}
	model := os.Getenv("TEXT2SQL_MODEL")
	if model == "" {
		model = "gemini-3.5-flash"
	}
	client, err := llm.NewGeminiClient(apiKey, model)
	if err != nil {
		t.Skipf("failed to create Gemini client: %v", err)
	}
	return client
}

// embeddingTestConfig returns a pipeline config for embedding tests.
func embeddingTestConfig(llmClient llm.Client, retriever RetrievalRetriever) Config {
	return Config{
		SchemaLinkCandidates: []SchemaLinkConfig{
			{Format: representation.DDL, Provider: "gemini", Model: "gemini-3.5-flash"},
			{Format: representation.MACSchema, Provider: "gemini", Model: "gemini-3.5-flash"},
			{Format: representation.MSchema, Provider: "gemini", Model: "gemini-3.5-flash"},
		},
		CandidateConfigs: []CandidateConfig{
			{Format: representation.MACSchema, Filtering: linking.None, Provider: "gemini", Model: "gemini-3.5-flash"},
			{Format: representation.MACSchema, Filtering: linking.Full, Provider: "gemini", Model: "gemini-3.5-flash"},
			{Format: representation.MSchema, Filtering: linking.TableOnly, Provider: "gemini", Model: "gemini-3.5-flash"},
			{Format: representation.MSchema, Filtering: linking.Full, Provider: "gemini", Model: "gemini-3.5-flash"},
			{Format: representation.DDL, Filtering: linking.Full, Provider: "gemini", Model: "gemini-3.5-flash"},
		},
		Retriever:           retriever,
		DefaultFewShotCount: 3,
		LLM:                 llmClient,
		SelectorLLM:         llmClient,
		Dialect:             "sqlite",
		RewriteMaxRetries:   0,
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Tests — Local Embedding
// ─────────────────────────────────────────────────────────────────────────────

// TestLocalEmbedding_Query tests the local ONNX embedder against the chromem_local.index.
func TestLocalEmbedding_Query(t *testing.T) {
	if os.Getenv("TEXT2SQL_EMBEDDING_TYPE") != "local" {
		t.Skip("TEXT2SQL_EMBEDDING_TYPE=local not set — skipping local embedding test")
	}

	indexPath := filepath.Join(embeddingTestDataDir(), "chromem_local.index")
	if _, err := os.Stat(indexPath); os.IsNotExist(err) {
		t.Skipf("chromem_local.index not found at %s — run scripts/build_fewshot_index.go first", indexPath)
	}

	embedder, err := retrieval.NewLocalEmbedder(retrieval.LocalEmbedderConfig{})
	require.NoError(t, err, "NewLocalEmbedder should not error")
	t.Cleanup(func() { embedder.Close() })

	store, err := retrieval.LoadChromemStoreFile(indexPath)
	require.NoError(t, err, "LoadChromemStoreFile should not error")
	t.Cleanup(func() { store.Close() })

	ctx := context.Background()
	queries := []struct {
		q    string
		topK int
	}{
		{"Liệt kê các đơn hàng", 3},
		{"Count customers", 3},
		{"Tổng hợp doanh thu", 2},
		{"List all products", 3},
	}

	for _, tc := range queries {
		t.Run(tc.q, func(t *testing.T) {
			results, err := store.Query(ctx, embedder, tc.q, tc.topK)
			require.NoError(t, err, "Query should not error")
			assert.Len(t, results, tc.topK, "should return exactly %d results", tc.topK)

			for _, ex := range results {
				assert.NotEmpty(t, ex.Question, "result should have a question")
				assert.NotEmpty(t, ex.SQL, "result should have SQL")
				assert.NotEmpty(t, ex.DBID, "result should have DBID")
				assert.NotEmpty(t, ex.Schemas[retrieval.SchemaKeySQLCreate], "result should have sql_create schema")
				assert.NotEmpty(t, ex.Schemas[retrieval.SchemaKeyMSchema], "result should have m_schema")
				assert.NotEmpty(t, ex.Schemas[retrieval.SchemaKeyMACSchema], "result should have mac_schema")
			}
		})
	}
}

// TestLocalEmbedding_PipelineE2E tests the full pipeline with local embedding retrieval.
func TestLocalEmbedding_PipelineE2E(t *testing.T) {
	if os.Getenv("TEXT2SQL_EMBEDDING_TYPE") != "local" {
		t.Skip("TEXT2SQL_EMBEDDING_TYPE=local not set — skipping local embedding test")
	}

	indexPath := filepath.Join(embeddingTestDataDir(), "chromem_local.index")
	if _, err := os.Stat(indexPath); os.IsNotExist(err) {
		t.Skipf("chromem_local.index not found at %s", indexPath)
	}

	embedder, err := retrieval.NewLocalEmbedder(retrieval.LocalEmbedderConfig{})
	require.NoError(t, err)
	t.Cleanup(func() { embedder.Close() })

	store, err := retrieval.LoadChromemStoreFile(indexPath)
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })

	llmClient := newRealLLMOrSkipEmbedding(t)
	db := testEmbeddingDB(t)
	defer db.Close()

	cfg := embeddingTestConfig(llmClient, store.AsRetriever(embedder))
	cfg.Executor = NewExecutor(ExecutorConfig{DB: db, Dialect: "sqlite"})
	pipeline := NewPipeline(cfg)

	questions := []struct {
		q        string
		contains string
	}{
		{"Có bao nhiêu người đến từ Việt Nam?", "nguoi_dung"},
		{"Liệt kê tên và email của tất cả người dùng", "nguoi_dung"},
	}

	for _, tc := range questions {
		t.Run(tc.q, func(t *testing.T) {
			sqlStr, _, err := pipeline.Generate(context.Background(), tc.q, testEmbeddingSchema())
			require.NoError(t, err, "pipeline should not error")
			assert.NotEmpty(t, sqlStr, "generated SQL should not be empty")
			assert.Contains(t, sqlStr, tc.contains, "SQL should reference the expected table")

			rows, err := db.Query(sqlStr)
			require.NoError(t, err, "generated SQL should be executable: %s", sqlStr)
			rows.Close()
		})
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Tests — Gemini Embedding
// ─────────────────────────────────────────────────────────────────────────────

// TestGeminiEmbedding_Query tests the Gemini embedder against the chromem_gemini.index.
func TestGeminiEmbedding_Query(t *testing.T) {
	apiKey := os.Getenv("GOOGLE_API_KEY")
	if apiKey == "" {
		t.Skip("GOOGLE_API_KEY not set — skipping Gemini embedding test")
	}

	indexPath := filepath.Join(embeddingTestDataDir(), "chromem_gemini.index")
	if _, err := os.Stat(indexPath); os.IsNotExist(err) {
		t.Skipf("chromem_gemini.index not found at %s — run scripts/build_fewshot_index.go first", indexPath)
	}

	embedder, err := retrieval.NewGeminiEmbedder(apiKey)
	require.NoError(t, err, "NewGeminiEmbedder should not error")
	t.Cleanup(func() { embedder.Close() })

	store, err := retrieval.LoadChromemStoreFile(indexPath)
	require.NoError(t, err, "LoadChromemStoreFile should not error")
	t.Cleanup(func() { store.Close() })

	ctx := context.Background()
	queries := []struct {
		q    string
		topK int
	}{
		{"Liệt kê các đơn hàng", 3},
		{"Count customers", 3},
		{"Tổng hợp doanh thu", 2},
		{"List all products", 3},
	}

	for _, tc := range queries {
		t.Run(tc.q, func(t *testing.T) {
			results, err := store.Query(ctx, embedder, tc.q, tc.topK)
			require.NoError(t, err, "Query should not error")
			assert.Len(t, results, tc.topK, "should return exactly %d results", tc.topK)

			for _, ex := range results {
				assert.NotEmpty(t, ex.Question, "result should have a question")
				assert.NotEmpty(t, ex.SQL, "result should have SQL")
				assert.NotEmpty(t, ex.DBID, "result should have DBID")
			}
		})
	}
}

// TestGeminiEmbedding_PipelineE2E tests the full pipeline with Gemini embedding retrieval.
func TestGeminiEmbedding_PipelineE2E(t *testing.T) {
	apiKey := os.Getenv("GOOGLE_API_KEY")
	if apiKey == "" {
		t.Skip("GOOGLE_API_KEY not set — skipping Gemini embedding test")
	}

	indexPath := filepath.Join(embeddingTestDataDir(), "chromem_gemini.index")
	if _, err := os.Stat(indexPath); os.IsNotExist(err) {
		t.Skipf("chromem_gemini.index not found at %s", indexPath)
	}

	embedder, err := retrieval.NewGeminiEmbedder(apiKey)
	require.NoError(t, err)
	t.Cleanup(func() { embedder.Close() })

	store, err := retrieval.LoadChromemStoreFile(indexPath)
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })

	llmClient := newRealLLMOrSkipEmbedding(t)
	db := testEmbeddingDB(t)
	defer db.Close()

	cfg := embeddingTestConfig(llmClient, store.AsRetriever(embedder))
	cfg.Executor = NewExecutor(ExecutorConfig{DB: db, Dialect: "sqlite"})
	pipeline := NewPipeline(cfg)

	questions := []struct {
		q        string
		contains string
	}{
		{"Có bao nhiêu người đến từ Việt Nam?", "nguoi_dung"},
		{"Liệt kê tên và email của tất cả người dùng", "nguoi_dung"},
	}

	for _, tc := range questions {
		t.Run(tc.q, func(t *testing.T) {
			sqlStr, _, err := pipeline.Generate(context.Background(), tc.q, testEmbeddingSchema())
			require.NoError(t, err, "pipeline should not error")
			assert.NotEmpty(t, sqlStr, "generated SQL should not be empty")
			assert.Contains(t, sqlStr, tc.contains, "SQL should reference the expected table")

			rows, err := db.Query(sqlStr)
			require.NoError(t, err, "generated SQL should be executable: %s", sqlStr)
			rows.Close()
		})
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Tests — Cross-comparison
// ─────────────────────────────────────────────────────────────────────────────

// TestEmbeddingComparison_LocalVsGemini queries the same question against both
// local and Gemini indexes and verifies both return valid results.
func TestEmbeddingComparison_LocalVsGemini(t *testing.T) {
	if os.Getenv("TEXT2SQL_EMBEDDING_TYPE") != "local" {
		t.Skip("TEXT2SQL_EMBEDDING_TYPE=local not set — skipping comparison test")
	}

	apiKey := os.Getenv("GOOGLE_API_KEY")
	if apiKey == "" {
		t.Skip("GOOGLE_API_KEY not set — skipping comparison test")
	}

	localIndex := filepath.Join(embeddingTestDataDir(), "chromem_local.index")
	geminiIndex := filepath.Join(embeddingTestDataDir(), "chromem_gemini.index")

	if _, err := os.Stat(localIndex); os.IsNotExist(err) {
		t.Skipf("chromem_local.index not found at %s", localIndex)
	}
	if _, err := os.Stat(geminiIndex); os.IsNotExist(err) {
		t.Skipf("chromem_gemini.index not found at %s", geminiIndex)
	}

	localEmbedder, err := retrieval.NewLocalEmbedder(retrieval.LocalEmbedderConfig{})
	require.NoError(t, err)
	t.Cleanup(func() { localEmbedder.Close() })

	geminiEmbedder, err := retrieval.NewGeminiEmbedder(apiKey)
	require.NoError(t, err)
	t.Cleanup(func() { geminiEmbedder.Close() })

	localStore, err := retrieval.LoadChromemStoreFile(localIndex)
	require.NoError(t, err)
	t.Cleanup(func() { localStore.Close() })

	geminiStore, err := retrieval.LoadChromemStoreFile(geminiIndex)
	require.NoError(t, err)
	t.Cleanup(func() { geminiStore.Close() })

	ctx := context.Background()
	queries := []struct {
		q    string
		topK int
	}{
		{"Liệt kê các đơn hàng", 5},
		{"Count customers", 5},
		{"Tổng hợp doanh thu theo tháng", 5},
	}

	for _, tc := range queries {
		t.Run(tc.q, func(t *testing.T) {
			localResults, err := localStore.Query(ctx, localEmbedder, tc.q, tc.topK)
			require.NoError(t, err)
			assert.Len(t, localResults, tc.topK)

			geminiResults, err := geminiStore.Query(ctx, geminiEmbedder, tc.q, tc.topK)
			require.NoError(t, err)
			assert.Len(t, geminiResults, tc.topK)

			for i, ex := range localResults {
				t.Logf("Local [%d]: Q=%s, SQL=%s, DBID=%s", i, ex.Question, ex.SQL, ex.DBID)
				assert.NotEmpty(t, ex.Schemas[retrieval.SchemaKeyMSchema])
			}
			for i, ex := range geminiResults {
				t.Logf("Gemini [%d]: Q=%s, SQL=%s, DBID=%s", i, ex.Question, ex.SQL, ex.DBID)
				assert.NotEmpty(t, ex.Schemas[retrieval.SchemaKeyMSchema])
			}

			localIDs := make(map[string]bool)
			for _, r := range localResults {
				localIDs[r.DBID+"::"+r.Question] = true
			}
			common := 0
			for _, r := range geminiResults {
				if localIDs[r.DBID+"::"+r.Question] {
					common++
				}
			}
			t.Logf("Common results: %d/%d", common, tc.topK)
		})
	}
}
