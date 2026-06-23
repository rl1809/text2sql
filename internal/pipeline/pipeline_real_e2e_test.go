package pipeline

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/mattn/go-sqlite3"

	"github.com/rl1809/text2sql/internal/llm"
	"github.com/rl1809/text2sql/internal/linking"
	"github.com/rl1809/text2sql/internal/representation"
	"github.com/rl1809/text2sql/internal/retrieval"
	"github.com/rl1809/text2sql/internal/schema"
)

const realLLMSkipReason = "GOOGLE_API_KEY not set — skipping real LLM tests (use mock tests instead)"

// testSchema returns a hard-coded schema.Schema matching the test DB.
func realE2ESchema() schema.Schema {
	return schema.Schema{
		DBName: "testdb",
		Tables: []schema.Table{
			{
				Name: "users",
				Columns: []schema.Column{
					{Name: "user_id", Type: "INTEGER", IsPrimaryKey: true},
					{Name: "name", Type: "TEXT"},
					{Name: "country", Type: "TEXT"},
					{Name: "created_at", Type: "DATE"},
				},
				ForeignKeys: []schema.ForeignKey{},
			},
			{
				Name: "orders",
				Columns: []schema.Column{
					{Name: "order_id", Type: "INTEGER", IsPrimaryKey: true},
					{Name: "user_id", Type: "INTEGER"},
					{Name: "total", Type: "DECIMAL"},
					{Name: "status", Type: "TEXT"},
				},
				ForeignKeys: []schema.ForeignKey{
					{Column: "user_id", ReferencedTable: "users", ReferencedColumn: "user_id"},
				},
			},
		},
	}
}

// openRealE2EDB creates an in-memory SQLite database populated with test data.
func openRealE2EDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", ":memory:")
	require.NoError(t, err)

	_, err = db.Exec(`
		CREATE TABLE users (
			user_id INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			country TEXT,
			created_at DATE
		)
	`)
	require.NoError(t, err)

	_, err = db.Exec(`
		CREATE TABLE orders (
			order_id INTEGER PRIMARY KEY,
			user_id INTEGER,
			total DECIMAL(10,2),
			status TEXT,
			FOREIGN KEY (user_id) REFERENCES users(user_id)
		)
	`)
	require.NoError(t, err)

	users := []struct {
		id        int
		name      string
		country   string
		createdAt string
	}{
		{1, "Alice", "USA", "2024-01-15"},
		{2, "Bob", "Canada", "2024-02-20"},
		{3, "Charlie", "USA", "2024-03-10"},
		{4, "Diana", "UK", "2024-01-05"},
		{5, "Eve", "USA", "2024-04-01"},
	}
	for _, u := range users {
		_, err = db.Exec("INSERT INTO users VALUES (?, ?, ?, ?)", u.id, u.name, u.country, u.createdAt)
		require.NoError(t, err)
	}

	orders := []struct {
		id     int
		userID int
		total  float64
		status string
	}{
		{1, 1, 100.00, "completed"},
		{2, 1, 250.50, "completed"},
		{3, 2, 75.00, "pending"},
		{4, 3, 300.00, "completed"},
		{5, 3, 50.00, "cancelled"},
		{6, 4, 150.00, "completed"},
		{7, 5, 500.00, "completed"},
	}
	for _, o := range orders {
		_, err = db.Exec("INSERT INTO orders VALUES (?, ?, ?, ?)", o.id, o.userID, o.total, o.status)
		require.NoError(t, err)
	}

	return db
}

// newRealLLMOrSkip tries to create a Gemini Flash client from GOOGLE_API_KEY.
// If the key is absent, it calls t.Skip.
func newRealLLMOrSkip(t *testing.T) llm.Client {
	t.Helper()
	apiKey := os.Getenv("GOOGLE_API_KEY")
	if apiKey == "" {
		t.Skip(realLLMSkipReason)
	}

	// Try gemini-3.5-flash (current stable Google flash model as of June 2026).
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

// fewshotDataDir returns the absolute path to the fewshot_data directory,
// computed relative to this test file.
func fewshotDataDir() string {
	_, file, _, _ := runtime.Caller(0)
	// file: .../internal/pipeline/nrep_real_e2e_test.go
	// Dir(file):   .../internal/pipeline
	// Dir(Dir):    .../internal
	// Dir(Dir(Dir)): .../  (project root)
	return filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(file))), "fewshot_data")
}

func TestPipeline_RealE2E_BasicQuery(t *testing.T) {
	// End-to-end test with real Gemini Flash: a simple question with no schema linking.

	llmClient := newRealLLMOrSkip(t)
	db := openRealE2EDB(t)
	defer db.Close()

	cfg := Config{
		// Disable schema linking for this simple test.
		SchemaLinkCandidates: []SchemaLinkConfig{},
		CandidateConfigs: []CandidateConfig{
			{Format: representation.Basic, Filtering: linking.None, Model: "gemini", Provider: "gemini"},
		},
		LLM:      llmClient,
		Executor: NewExecutor(ExecutorConfig{DB: db, Dialect: "sqlite"}),
		Dialect:  "sqlite",
	}

	pipeline := NewPipeline(cfg)
	sql, result, err := pipeline.Generate(context.Background(), "How many users are in the USA?", realE2ESchema())

	require.NoError(t, err, "pipeline should not error with real LLM")
	assert.NotEmpty(t, sql, "generated SQL should not be empty")
	assert.Contains(t, sql, "users", "SQL should reference the users table")
	assert.NotNil(t, result, "selection result should be populated")

	// Verify the SQL is actually executable.
	rows, err := db.Query(sql)
	require.NoError(t, err, "generated SQL should be executable")
	defer rows.Close()

	var count int
	require.True(t, rows.Next(), "result set should have at least one row")
	require.NoError(t, rows.Scan(&count))
	assert.Equal(t, 3, count, "USA should have 3 users (Alice, Charlie, Eve)")
}

func TestPipeline_RealE2E_AggregationQuery(t *testing.T) {
	// End-to-end test: aggregation query with real Gemini Flash.

	llmClient := newRealLLMOrSkip(t)
	db := openRealE2EDB(t)
	defer db.Close()

	cfg := Config{
		SchemaLinkCandidates: []SchemaLinkConfig{},
		CandidateConfigs: []CandidateConfig{
			{Format: representation.Basic, Filtering: linking.None, Model: "gemini", Provider: "gemini"},
		},
		LLM:      llmClient,
		Executor: NewExecutor(ExecutorConfig{DB: db, Dialect: "sqlite"}),
		Dialect:  "sqlite",
	}

	pipeline := NewPipeline(cfg)
	sql, _, err := pipeline.Generate(
		context.Background(),
		"What is the total revenue from completed orders?",
		realE2ESchema(),
	)

	require.NoError(t, err, "pipeline should not error with real LLM")
	assert.NotEmpty(t, sql, "generated SQL should not be empty")
	assert.Contains(t, sql, "orders", "SQL should reference the orders table")

	// Verify the SQL is executable.
	rows, err := db.Query(sql)
	require.NoError(t, err, "generated SQL should be executable: %s", sql)
	defer rows.Close()

	var total float64
	require.True(t, rows.Next(), "result set should have at least one row")
	require.NoError(t, rows.Scan(&total))
	// Completed orders: 100 + 250.5 + 300 + 150 + 500 = 1300.5
	assert.InDelta(t, 1300.5, total, 0.01, "total completed revenue should be ~1300.5")
}

func TestPipeline_RealE2E_JoinQuery(t *testing.T) {
	// End-to-end test: JOIN query with real Gemini Flash.

	llmClient := newRealLLMOrSkip(t)
	db := openRealE2EDB(t)
	defer db.Close()

	cfg := Config{
		SchemaLinkCandidates: []SchemaLinkConfig{},
		CandidateConfigs: []CandidateConfig{
			{Format: representation.Basic, Filtering: linking.None, Model: "gemini", Provider: "gemini"},
		},
		LLM:      llmClient,
		Executor: NewExecutor(ExecutorConfig{DB: db, Dialect: "sqlite"}),
		Dialect:  "sqlite",
	}

	pipeline := NewPipeline(cfg)
	sql, _, err := pipeline.Generate(
		context.Background(),
		"List each user's name alongside their total order amount.",
		realE2ESchema(),
	)

	require.NoError(t, err, "pipeline should not error with real LLM")
	assert.NotEmpty(t, sql, "generated SQL should not be empty")
	assert.Contains(t, sql, "users", "SQL should reference users table")
	assert.Contains(t, sql, "orders", "SQL should reference orders table")

	// Verify the SQL is executable and produces results.
	rows, err := db.Query(sql)
	require.NoError(t, err, "generated SQL should be executable: %s", sql)
	defer rows.Close()

	// Count rows: Alice has 2 orders, Bob 1, Charlie 2, Diana 1, Eve 1 = 5 rows
	var rowCount int
	for rows.Next() {
		rowCount++
	}
	assert.Equal(t, 5, rowCount, "should return one row per user with orders")
}

func TestPipeline_RealE2E_SchemaLinkingEnabled(t *testing.T) {
	// End-to-end test: schema linking + generation with real Gemini Flash.

	llmClient := newRealLLMOrSkip(t)
	db := openRealE2EDB(t)
	defer db.Close()

	cfg := Config{
		SchemaLinkCandidates: []SchemaLinkConfig{
			{Format: representation.DDL, Model: "gemini", Provider: "gemini"},
		},
		CandidateConfigs: []CandidateConfig{
			{Format: representation.DDL, Filtering: linking.None, Model: "gemini", Provider: "gemini"},
		},
		LLM:      llmClient,
		Executor: NewExecutor(ExecutorConfig{DB: db, Dialect: "sqlite"}),
		Dialect:  "sqlite",
	}

	pipeline := NewPipeline(cfg)
	sql, result, err := pipeline.Generate(
		context.Background(),
		"What are the names of all users?",
		realE2ESchema(),
	)

	require.NoError(t, err, "pipeline with schema linking should not error")
	assert.NotEmpty(t, sql, "generated SQL should not be empty")
	assert.NotNil(t, result, "selection result should be populated")

	// Verify the SQL is executable.
	rows, err := db.Query(sql)
	require.NoError(t, err, "generated SQL should be executable: %s", sql)
	defer rows.Close()

	var count int
	for rows.Next() {
		count++
	}
	assert.Equal(t, 5, count, "should return all 5 users")
}

func TestPipeline_RealE2E_TextToSQL_Introspection(t *testing.T) {
	// End-to-end test: TextToSQL with real DB introspection using Gemini Flash.

	llmClient := newRealLLMOrSkip(t)
	db := openRealE2EDB(t)
	defer db.Close()

	cfg := Config{
		SchemaLinkCandidates: []SchemaLinkConfig{},
		CandidateConfigs: []CandidateConfig{
			{Format: representation.Basic, Filtering: linking.None, Model: "gemini", Provider: "gemini"},
		},
		LLM:      llmClient,
		Executor: NewExecutor(ExecutorConfig{DB: db, Dialect: "sqlite"}),
		Dialect:  "sqlite",
	}

	pipeline := NewPipeline(cfg)

	sql, _, err := pipeline.TextToSQL(
		context.Background(),
		"How many orders are there?",
		dialectDB{db},
		schema.DefaultIntrospectOptions(),
	)

	require.NoError(t, err, "TextToSQL with introspection should not error")
	assert.NotEmpty(t, sql, "generated SQL should not be empty")
	assert.Contains(t, sql, "orders", "SQL should reference the orders table")

	// Verify executable.
	rows, err := db.Query(sql)
	require.NoError(t, err, "generated SQL should be executable: %s", sql)
	defer rows.Close()

	var count int
	require.True(t, rows.Next())
	require.NoError(t, rows.Scan(&count))
	assert.Equal(t, 7, count, "should return 7 orders")
}

func TestPipeline_RealE2E_WithRetrieval(t *testing.T) {
	// End-to-end test: verify that the retriever loads and returns few-shot examples.
	// This requires TEXT2SQL_EMBEDDING_TYPE=local and TEXT2SQL_EMBEDDER_MODEL_PATH
	// OR TEXT2SQL_EMBEDDING_TYPE=gemini (uses Gemini API by default).

	embeddingType := os.Getenv("TEXT2SQL_EMBEDDING_TYPE")
	var embedder retrieval.Embedder
	var err error

	if embeddingType == "local" {
		modelPath := os.Getenv("TEXT2SQL_EMBEDDER_MODEL_PATH")
		if modelPath == "" {
			t.Skip("TEXT2SQL_EMBEDDING_TYPE=local but TEXT2SQL_EMBEDDER_MODEL_PATH not set — skipping retrieval test")
		}
		embedder, err = retrieval.NewLocalEmbedder(retrieval.LocalEmbedderConfig{
			ModelPath: modelPath,
		})
	} else {
		// Default to Gemini embedder
		embedder, err = retrieval.NewGeminiEmbedder("")
	}
	if err != nil {
		t.Skipf("failed to create embedder: %v", err)
	}
	t.Cleanup(func() { embedder.Close() })

	store, err := retrieval.LoadChromemStore(fewshotDataDir())
	if err != nil {
		t.Skipf("fewshot_data/chromem.index not found or invalid (run scripts/build_fewshot_index.go first): %v", err)
	}
	t.Cleanup(func() { store.Close() })

	adapter := store.AsRetriever(embedder)

	llmClient := newRealLLMOrSkip(t)
	db := openRealE2EDB(t)
	defer db.Close()

	cfg := Config{
		SchemaLinkCandidates: []SchemaLinkConfig{},
		CandidateConfigs: []CandidateConfig{
			{Format: representation.DDL, Filtering: linking.None, Model: "gemini", Provider: "gemini"},
		},
		Retriever:           adapter,
		DefaultFewShotCount:  3,
		LLM:                 llmClient,
		Executor:            NewExecutor(ExecutorConfig{DB: db, Dialect: "sqlite"}),
		Dialect:             "sqlite",
	}

	pipeline := NewPipeline(cfg)

	// Test that retrieval works: query a question that should match similar SQL patterns.
	sql, result, err := pipeline.Generate(context.Background(), "How many users are in the USA?", realE2ESchema())

	require.NoError(t, err, "pipeline with retrieval should not error")
	assert.NotEmpty(t, sql, "generated SQL should not be empty")
	assert.NotNil(t, result, "selection result should be populated")

	// Verify the SQL is executable against our test DB.
	rows, err := db.Query(sql)
	require.NoError(t, err, "generated SQL should be executable: %s", sql)
	defer rows.Close()

	var count int
	require.True(t, rows.Next(), "result set should have at least one row")
	require.NoError(t, rows.Scan(&count))
	assert.Equal(t, 3, count, "USA should have 3 users (Alice, Charlie, Eve)")
}

func TestPipeline_RealE2E_WithRetrieval_Aggregation(t *testing.T) {
	embeddingType := os.Getenv("TEXT2SQL_EMBEDDING_TYPE")
	var embedder retrieval.Embedder
	var err error

	if embeddingType == "local" {
		modelPath := os.Getenv("TEXT2SQL_EMBEDDER_MODEL_PATH")
		if modelPath == "" {
			t.Skip("TEXT2SQL_EMBEDDING_TYPE=local but TEXT2SQL_EMBEDDER_MODEL_PATH not set — skipping retrieval test")
		}
		embedder, err = retrieval.NewLocalEmbedder(retrieval.LocalEmbedderConfig{
			ModelPath: modelPath,
		})
	} else {
		// Default to Gemini embedder
		embedder, err = retrieval.NewGeminiEmbedder("")
	}
	if err != nil {
		t.Skipf("failed to create embedder: %v", err)
	}
	t.Cleanup(func() { embedder.Close() })

	store, err := retrieval.LoadChromemStore(fewshotDataDir())
	if err != nil {
		t.Skipf("fewshot_data/chromem.index not found: %v", err)
	}
	t.Cleanup(func() { store.Close() })

	llmClient := newRealLLMOrSkip(t)
	db := openRealE2EDB(t)
	defer db.Close()

	cfg := Config{
		SchemaLinkCandidates: []SchemaLinkConfig{},
		CandidateConfigs: []CandidateConfig{
			{Format: representation.DDL, Filtering: linking.None, Model: "gemini", Provider: "gemini"},
		},
		Retriever:         store.AsRetriever(embedder),
		DefaultFewShotCount: 5,
		LLM:              llmClient,
		Executor:         NewExecutor(ExecutorConfig{DB: db, Dialect: "sqlite"}),
		Dialect:          "sqlite",
	}

	pipeline := NewPipeline(cfg)
	sql, _, err := pipeline.Generate(
		context.Background(),
		"What is the total revenue from completed orders?",
		realE2ESchema(),
	)

	require.NoError(t, err)
	assert.NotEmpty(t, sql)

	rows, err := db.Query(sql)
	require.NoError(t, err, "generated SQL should be executable: %s", sql)
	defer rows.Close()

	var total float64
	require.True(t, rows.Next())
	require.NoError(t, rows.Scan(&total))
	assert.InDelta(t, 1300.5, total, 0.01)
}
