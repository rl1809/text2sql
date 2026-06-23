package retrieval

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/rl1809/text2sql/internal/representation"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChromemStoreLoadAndQuery(t *testing.T) {
	path := testLocalIndexPath()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Skipf("skipping: local index not found at %s", path)
	}

	store, err := LoadChromemStoreFile(path)
	require.NoError(t, err, "LoadChromemStoreFile should not error")
	t.Cleanup(func() { store.Close() })

	embedder := newMockEmbedder()
	results, err := store.Query(context.Background(), embedder, "Liệt kê các đơn hàng", 3)
	require.NoError(t, err, "Query should not error")

	assert.Len(t, results, 3, "should return exactly 3 results")
	for _, ex := range results {
		assert.NotEmpty(t, ex.Question, "result should have a question")
		assert.NotEmpty(t, ex.SQL, "result should have SQL")
	}
}

func TestChromemStoreQueryTopK(t *testing.T) {
	path := testLocalIndexPath()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Skipf("skipping: local index not found at %s", path)
	}
	store, err := LoadChromemStoreFile(path)
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })

	embedder := newMockEmbedder()
	ctx := context.Background()

	for _, topK := range []int{1, 5, 10} {
		results, err := store.Query(ctx, embedder, "đơn hàng", topK)
		require.NoError(t, err)
		assert.Len(t, results, topK, "topK=%d: expected exactly %d results", topK, topK)
	}
}

func TestChromemStoreQueryDefaultTopK(t *testing.T) {
	path := testLocalIndexPath()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Skipf("skipping: local index not found at %s", path)
	}
	store, err := LoadChromemStoreFile(path)
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })

	embedder := newMockEmbedder()
	results, err := store.Query(context.Background(), embedder, "đơn hàng", 0)
	require.NoError(t, err)
	assert.Len(t, results, 3, "topK=0 should default to 3 results")
}

func TestChromemStoreQueryNonEmptyResults(t *testing.T) {
	path := testLocalIndexPath()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Skipf("skipping: local index not found at %s", path)
	}
	store, err := LoadChromemStoreFile(path)
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })

	embedder := newMockEmbedder()
	ctx := context.Background()

	// Queries covering different SQL classes
	queries := []struct {
		q    string
		topK int
	}{
		{"Liệt kê các đơn hàng", 3},
		{"Tổng hợp số lượng nhân viên theo phòng ban", 3},
		{"Đếm số khách hàng nam trong năm 2024", 3},
		{"Tìm tất cả các sản phẩm có giá trên 100000", 5},
	}

	for _, tc := range queries {
		results, err := store.Query(ctx, embedder, tc.q, tc.topK)
		require.NoError(t, err, "query %q should not error", tc.q)
		assert.Len(t, results, tc.topK, "query %q: expected %d results", tc.q, tc.topK)

		for _, ex := range results {
			assert.NotEmpty(t, ex.Question, "query %q: result should have a question", tc.q)
			assert.NotEmpty(t, ex.SQL, "query %q: result should have SQL", tc.q)
			assert.NotEmpty(t, ex.DBID, "query %q: result should have DBID", tc.q)
		}
	}
}

func TestChromemStoreAsRetriever(t *testing.T) {
	path := testLocalIndexPath()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Skipf("skipping: local index not found at %s", path)
	}
	store, err := LoadChromemStoreFile(path)
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })

	embedder := newMockEmbedder()
	adapter := store.AsRetriever(embedder)

	results, err := adapter.Query("đơn hàng", 3)
	require.NoError(t, err)
	assert.Len(t, results, 3)

	for _, ex := range results {
		assert.NotEmpty(t, ex.Question)
		assert.NotEmpty(t, ex.SQL)
	}
}

func TestChromemStoreMetadataPreserved(t *testing.T) {
	path := testLocalIndexPath()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Skipf("skipping: local index not found at %s", path)
	}
	store, err := LoadChromemStoreFile(path)
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })

	embedder := newMockEmbedder()
	results, err := store.Query(context.Background(), embedder, "phim", 5)
	require.NoError(t, err)

	for _, ex := range results {
		assert.NotEmpty(t, ex.Question, "Question should be preserved")
		assert.NotEmpty(t, ex.SQL, "SQL should be preserved")
		assert.NotEmpty(t, ex.DBID, "DBID should be preserved")
		// DBID for movie examples should be "movie_platform"
	}
}

// mockEmbedder returns deterministic vectors for testing.
type mockEmbedder struct{}

func (m *mockEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	vec := make([]float32, 384)
	vec[0] = 1 // non-zero so chromem normalizes it
	return [][]float32{vec}, nil
}
func (m *mockEmbedder) EmbeddingDim() int  { return 384 }
func (m *mockEmbedder) Close() error       { return nil }

var _ Embedder = (*mockEmbedder)(nil)

func newMockEmbedder() Embedder {
	return &mockEmbedder{}
}

func testDataDir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(file))), "fewshot_data")
}

func testLocalIndexPath() string {
	return filepath.Join(testDataDir(), "chromem_local.index")
}

// TestChromemStoreQueryWithLog queries the chromem index and logs results.
// This is an integration test that requires:
//   - TEXT2SQL_EMBEDDING_TYPE=local and TEXT2SQL_EMBEDDER_MODEL_PATH env var
//   - OR TEXT2SQL_EMBEDDING_TYPE=gemini (uses Gemini API)
//
// Run with: TEXT2SQL_EMBEDDING_TYPE=local TEXT2SQL_EMBEDDER_MODEL_PATH=models/multilingual-e5-small go test -v -run TestChromemStoreQueryWithLog ./internal/retrieval/...
func TestChromemStoreQueryWithLog(t *testing.T) {
	path := testLocalIndexPath()
	store, err := LoadChromemStoreFile(path)
	if err != nil {
		t.Skipf("skipping test: failed to load chromem store: %v", err)
	}
	t.Cleanup(func() { store.Close() })

	// Determine embedder type
	embeddingType := os.Getenv("TEXT2SQL_EMBEDDING_TYPE")
	var embedder Embedder

	if embeddingType == "local" {
		modelPath := os.Getenv("TEXT2SQL_EMBEDDER_MODEL_PATH")
		if modelPath == "" {
			t.Skip("skipping: TEXT2SQL_EMBEDDING_TYPE=local but TEXT2SQL_EMBEDDER_MODEL_PATH not set")
		}
		if !filepath.IsAbs(modelPath) {
			modelPath = filepath.Join(projectRoot(), modelPath)
		}
		embedder, err = NewLocalEmbedder(LocalEmbedderConfig{ModelPath: modelPath})
	} else {
		// Default to Gemini embedder
		embedder, err = NewGeminiEmbedder("")
	}
	if err != nil {
		t.Skipf("skipping: failed to create embedder: %v", err)
	}
	t.Cleanup(func() { embedder.Close() })

	ctx := context.Background()

	queries := []string{
		// Vietnamese queries
		"Liệt kê các đơn hàng",
		"Đếm số khách hàng",
		"Tìm sản phẩm",
		"Tổng hợp doanh thu",
		// English queries (cross-lingual test)
		"List all orders",
		"Count customers",
		"Find products",
		"How many employees",
		"Total revenue",
		"Average salary",
	}

	for _, q := range queries {
		results, err := store.Query(ctx, embedder, q, 3)
		if err != nil {
			t.Logf("query %q failed: %v", q, err)
			continue
		}
		t.Logf("Query: %s", q)
		for i, ex := range results {
			t.Logf("  [%d] Question: %s", i+1, ex.Question)
			t.Logf("      SQL: %s", ex.SQL)
			t.Logf("      DBID: %s", ex.DBID)
		}
	}
}

// projectRoot returns the project root directory (where go.mod is located).
func projectRoot() string {
	_, file, _, _ := runtime.Caller(0)
	// file: .../internal/retrieval/chromem_store_test.go
	// Walk up to find go.mod
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func TestLoadExamplesJSONPaperFormat(t *testing.T) {
	rows, err := LoadExamplesJSON(filepath.Join(testDataDir(), "fewshot_examples.json"))
	require.NoError(t, err, "loading paper-aligned JSON should not fail")
	require.NotEmpty(t, rows, "expected at least one row")

	for i, row := range rows {
		require.NotEmpty(t, row.Question, "row %d: question empty", i)
		require.NotEmpty(t, row.SQL, "row %d: SQL empty", i)
		require.NotEmpty(t, row.DBID, "row %d: db_id empty", i)
		require.NotEmpty(t, row.Schemas[SchemaKeySQLCreate], "row %d: sql_create empty", i)
		require.NotEmpty(t, row.Schemas[SchemaKeyMSchema], "row %d: m_schema empty", i)
		require.NotEmpty(t, row.Schemas[SchemaKeyMACSchema], "row %d: mac_schema empty", i)
		// SchemaKeyForFormat should always return a non-empty key for known formats.
		require.NotEmpty(t, SchemaKeyForFormat(representation.DDL))
		require.NotEmpty(t, SchemaKeyForFormat(representation.MSchema))
		require.NotEmpty(t, SchemaKeyForFormat(representation.MACSchema))
	}
}

func TestSchemaKeyForFormat(t *testing.T) {
	cases := map[representation.Format]string{
		representation.DDL:       SchemaKeySQLCreate,
		representation.MACSchema: SchemaKeyMACSchema,
		representation.MSchema:   SchemaKeyMSchema,
		representation.Basic:     SchemaKeyMSchema,
	}
	for fmt, want := range cases {
		require.Equal(t, want, SchemaKeyForFormat(fmt), "format %v", fmt)
	}
}

// TestPaperIndexRoundTrip loads the rebuilt chromem.index (paper-aligned
// few-shot data) and verifies that querying it yields examples whose
// Schemas map carries all three pre-rendered representation strings.
// Requires TEXT2SQL_EMBEDDING_TYPE=local and TEXT2SQL_EMBEDDER_MODEL_PATH,
// or TEXT2SQL_EMBEDDING_TYPE=gemini (uses Gemini API).
func TestPaperIndexRoundTrip(t *testing.T) {
	path := testLocalIndexPath()
	store, err := LoadChromemStoreFile(path)
	if err != nil {
		t.Skipf("skipping: failed to load chromem store: %v", err)
	}
	t.Cleanup(func() { store.Close() })

	// Determine embedder type
	embeddingType := os.Getenv("TEXT2SQL_EMBEDDING_TYPE")
	var embedder Embedder

	if embeddingType == "local" {
		modelPath := os.Getenv("TEXT2SQL_EMBEDDER_MODEL_PATH")
		if modelPath == "" {
			t.Skip("skipping: TEXT2SQL_EMBEDDING_TYPE=local but TEXT2SQL_EMBEDDER_MODEL_PATH not set")
		}
		if !filepath.IsAbs(modelPath) {
			modelPath = filepath.Join(projectRoot(), modelPath)
		}
		embedder, err = NewLocalEmbedder(LocalEmbedderConfig{ModelPath: modelPath})
	} else {
		// Default to Gemini embedder
		embedder, err = NewGeminiEmbedder("")
	}
	if err != nil {
		t.Skipf("skipping: failed to create embedder: %v", err)
	}
	t.Cleanup(func() { embedder.Close() })

	results, err := store.Query(context.Background(), embedder, "How many customers made a purchase last month?", 3)
	require.NoError(t, err)
	require.NotEmpty(t, results)

	for i, ex := range results {
		assert.NotEmpty(t, ex.Schemas[SchemaKeySQLCreate], "result %d: sql_create schema missing", i)
		assert.NotEmpty(t, ex.Schemas[SchemaKeyMSchema], "result %d: m_schema schema missing", i)
		assert.NotEmpty(t, ex.Schemas[SchemaKeyMACSchema], "result %d: mac_schema schema missing", i)
	}
}

func TestChromemStoreEmptyQuery(t *testing.T) {
	store := &ChromemStore{}
	embedder := newMockEmbedder()
	_, err := store.Query(context.Background(), embedder, "test", 3)
	assert.Error(t, err, "Query on empty store should return error")
	assert.Contains(t, err.Error(), "not initialized")
}

func TestChromemStoreNilCollectionQuery(t *testing.T) {
	store := &ChromemStore{}
	embedder := newMockEmbedder()
	_, err := store.Query(context.Background(), embedder, "test", 3)
	assert.Error(t, err, "Query on nil collection should return error")
}

func TestNewChromemStoreEmptyExamples(t *testing.T) {
	store, err := NewChromemStore(nil)
	require.NoError(t, err)
	assert.NotNil(t, store)
	assert.Nil(t, store.collection)

	embedder := newMockEmbedder()
	_, err = store.Query(context.Background(), embedder, "test", 3)
	assert.Error(t, err, "Query on empty store should return error")
}

func TestChromemStoreSaveLoadRoundTrip(t *testing.T) {
	examples := []ExampleRow{
		{
			ID:       "0",
			Question: "What is the total revenue?",
			SQL:      "SELECT SUM(amount) FROM orders",
			Schemas: map[string]string{
				SchemaKeySQLCreate: "CREATE TABLE orders (id INT, amount REAL);",
				SchemaKeyMSchema:   "orders(id, amount)",
				SchemaKeyMACSchema: "orders: id INT, amount REAL",
			},
			SQLClass: "AGGREGATE",
			DBID:     "test_db",
			Evidence: "revenue is sum of amount",
			Vector:   mustNormalizeVec(make([]float32, 384)),
		},
		{
			ID:       "1",
			Question: "List all customers",
			SQL:      "SELECT * FROM customers",
			Schemas: map[string]string{
				SchemaKeySQLCreate: "CREATE TABLE customers (id INT, name TEXT);",
				SchemaKeyMSchema:   "customers(id, name)",
				SchemaKeyMACSchema: "customers: id INT, name TEXT",
			},
			SQLClass: "SELECT",
			DBID:     "test_db",
			Evidence: "",
			Vector:   mustNormalizeVec(make([]float32, 384)),
		},
	}

	store, err := NewChromemStore(examples)
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })

	tmpDir := t.TempDir()
	indexPath := tmpDir + "/test.index"

	err = store.Save(indexPath)
	require.NoError(t, err, "Save should not error")

	loaded, err := LoadChromemStoreFile(indexPath)
	require.NoError(t, err, "Load should not error")
	t.Cleanup(func() { loaded.Close() })

	loadedExamples := loaded.examples
	require.Len(t, loadedExamples, 2)

	assert.Equal(t, "What is the total revenue?", loadedExamples[0].Question)
	assert.Equal(t, "SELECT SUM(amount) FROM orders", loadedExamples[0].SQL)
	assert.Equal(t, "test_db", loadedExamples[0].DBID)
	assert.Equal(t, "AGGREGATE", loadedExamples[0].SQLClass)
	assert.Equal(t, "revenue is sum of amount", loadedExamples[0].Evidence)
	assert.NotNil(t, loadedExamples[0].Vector)

	assert.Equal(t, "List all customers", loadedExamples[1].Question)
	assert.Equal(t, "SELECT * FROM customers", loadedExamples[1].SQL)
}

func mustNormalizeVec(v []float32) []float32 {
	var sum float32
	for _, x := range v {
		sum += x * x
	}
	if sum == 0 {
		v[0] = 1
		sum = 1
	}
	norm := 1 / float32(math.Sqrt(float64(sum)))
	for i := range v {
		v[i] *= norm
	}
	return v
}
