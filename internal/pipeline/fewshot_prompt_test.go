package pipeline

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rl1809/text2sql/internal/generation"
	"github.com/rl1809/text2sql/internal/representation"
	"github.com/rl1809/text2sql/internal/retrieval"
)

// TestFewShotPromptUsesCorrectSchemaFormat verifies that when a retriever
// returns examples with the per-format Schemas map, the candidate prompt
// builder receives the schema text matching the candidate's representation
// format (DDL/M-Schema/MAC-Schema).
func TestFewShotPromptUsesCorrectSchemaFormat(t *testing.T) {
	dir := chromemDir(t)
	if dir == "" {
		t.Skip("skipping: chromem index not found")
	}

	// Determine embedder type
	embeddingType := os.Getenv("TEXT2SQL_EMBEDDING_TYPE")
	var embedder retrieval.Embedder
	var err error

	if embeddingType == "local" {
		modelPath := os.Getenv("TEXT2SQL_EMBEDDER_MODEL_PATH")
		if modelPath == "" {
			t.Skip("skipping: TEXT2SQL_EMBEDDING_TYPE=local but TEXT2SQL_EMBEDDER_MODEL_PATH not set")
		}
		if !filepath.IsAbs(modelPath) {
			modelPath = filepath.Join(projectRoot(t), modelPath)
		}
		embedder, err = retrieval.NewLocalEmbedder(retrieval.LocalEmbedderConfig{ModelPath: modelPath})
	} else {
		// Default to Gemini embedder
		embedder, err = retrieval.NewGeminiEmbedder("")
	}
	if err != nil {
		t.Skipf("skipping: failed to create embedder: %v", err)
	}
	t.Cleanup(func() { embedder.Close() })

	store, err := retrieval.LoadChromemStore(dir)
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })

	results, err := store.Query(context.Background(), embedder, "How many customers?", 1)
	require.NoError(t, err)
	require.NotEmpty(t, results)

	ex := results[0]
	// Confirm the index carries all three pre-rendered schemas.
	require.NotEmpty(t, ex.Schemas[retrieval.SchemaKeySQLCreate])
	require.NotEmpty(t, ex.Schemas[retrieval.SchemaKeyMSchema])
	require.NotEmpty(t, ex.Schemas[retrieval.SchemaKeyMACSchema])

	// applyExampleSchema must copy the right variant into ex.Schema per format.
	for _, fmt := range []representation.Format{
		representation.DDL, representation.MACSchema, representation.MSchema,
	} {
		out := applyExampleSchema([]generation.Example{ex}, fmt)
		require.Len(t, out, 1)
		expected := ex.Schemas[retrieval.SchemaKeyForFormat(fmt)]
		assert.Equal(t, expected, out[0].Schema, "format %v", fmt)
	}
}

func chromemDir(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	// file: .../internal/pipeline/fewshot_prompt_test.go
	// project root is 3 directories up.
	root := filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(file))), "fewshot_data")
	if _, err := os.Stat(filepath.Join(root, "chromem.index")); err != nil {
		return ""
	}
	return root
}

func projectRoot(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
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

// Reference to silence unused-import note for the sqlite3 driver registration.
var _ = generation.Example{}
var _ = representation.DDL
