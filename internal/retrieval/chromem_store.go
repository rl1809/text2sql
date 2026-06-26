package retrieval

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/rl1809/text2sql/internal/generation"
	"github.com/rl1809/text2sql/internal/representation"

	"github.com/philippgille/chromem-go"
)

const collectionName = "fewshot"

// ChromemStore implements few-shot retrieval using an in-memory chromem-go collection.
// Examples are pre-embedded and stored in-memory for fast cosine-similarity search at query time.
type ChromemStore struct {
	db         *chromem.DB
	collection *chromem.Collection
	examples   []ExampleRow
}

// ExampleRow holds a few-shot example paired with its embedding vector.
// Schemas maps representation-key -> pre-rendered schema text for that
// representation. Allowed keys: "sql_create", "m_schema", "mac_schema".
type ExampleRow struct {
	ID       string
	Question string
	SQL      string
	Schemas  map[string]string
	SQLClass string // BIRD SQL pattern class (ORDER_LIMIT, GROUP_BY, ...), for stats only
	DBID     string
	Evidence string
	Vector   []float32
}

// SchemaKey constants used as map keys for ExampleRow.Schemas.
const (
	SchemaKeySQLCreate = "sql_create"
	SchemaKeyMSchema   = "m_schema"
	SchemaKeyMACSchema = "mac_schema"
)

// NewChromemStore creates a ChromemStore from pre-embedded examples. Each example must already
// have its Vector field populated.
func NewChromemStore(examples []ExampleRow) (*ChromemStore, error) {
	if len(examples) == 0 {
		return &ChromemStore{}, nil
	}

	db := chromem.NewDB()
	collection, err := db.CreateCollection(collectionName, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("create chromem collection: %w", err)
	}

	docs := make([]chromem.Document, len(examples))
	for i, ex := range examples {
		docs[i] = chromem.Document{
			ID:        strconv.Itoa(i),
			Content:   ex.Question,
			Embedding: ex.Vector,
			Metadata: map[string]string{
				"sql":              ex.SQL,
				"db_id":            ex.DBID,
				"evidence":         ex.Evidence,
				"sql_class":        ex.SQLClass,
				"schema_sql_create": ex.Schemas[SchemaKeySQLCreate],
				"schema_m_schema":   ex.Schemas[SchemaKeyMSchema],
				"schema_mac_schema": ex.Schemas[SchemaKeyMACSchema],
			},
		}
	}

	batchSize := len(docs)
	if err := collection.AddDocuments(context.Background(), docs, batchSize); err != nil {
		return nil, fmt.Errorf("add documents: %w", err)
	}

	return &ChromemStore{
		db:         db,
		collection: collection,
		examples:   examples,
	}, nil
}

// Query embeds the question using the given embedder and returns the top-K similar examples.
func (s *ChromemStore) Query(ctx context.Context, embedder Embedder, question string, topK int) ([]generation.Example, error) {
	if s.collection == nil {
		return nil, fmt.Errorf("store is not initialized")
	}
	if topK <= 0 {
		topK = 3
	}

	vecs, err := embedder.Embed(ctx, []string{question})
	if err != nil {
		return nil, fmt.Errorf("embed question: %w", err)
	}
	if len(vecs) == 0 || len(vecs[0]) == 0 {
		return nil, fmt.Errorf("embedder returned empty vector")
	}

	results, err := s.collection.QueryEmbedding(ctx, vecs[0], topK, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("chromem query: %w", err)
	}

	out := make([]generation.Example, 0, len(results))
	for _, r := range results {
		idx, err := strconv.Atoi(r.ID)
		if err != nil || idx < 0 || idx >= len(s.examples) {
			continue
		}
		ex := s.examples[idx]
		// Pass all three schema variants through; the pipeline picks the
		// matching one per candidate via retrieval.SchemaKeyForFormat.
		out = append(out, generation.Example{
			Question: ex.Question,
			SQL:      ex.SQL,
			Schema:   ex.Schemas[SchemaKeyMSchema],
			Schemas:  ex.Schemas,
			DBID:     ex.DBID,
			Evidence: ex.Evidence,
		})
	}
	return out, nil
}

// Close releases the chromem-go resources.
func (s *ChromemStore) Close() error {
	s.collection = nil
	s.db = nil
	return nil
}

// AsRetriever returns a RetrieverAdapter that satisfies pipeline.RetrievalRetriever.
func (s *ChromemStore) AsRetriever(embedder Embedder) *ChromemRetrieverAdapter {
	return &ChromemRetrieverAdapter{store: s, embedder: embedder}
}

// ChromemRetrieverAdapter wraps a ChromemStore to satisfy pipeline.RetrievalRetriever.
type ChromemRetrieverAdapter struct {
	store    *ChromemStore
	embedder Embedder
}

func (a *ChromemRetrieverAdapter) Index(_ []generation.Example) error {
	return nil
}

func (a *ChromemRetrieverAdapter) Query(question string, topK int) ([]generation.Example, error) {
	return a.store.Query(context.Background(), a.embedder, question, topK)
}

// DefaultIndexPath is the default path for the bundled chromem index.
const DefaultIndexPath = "fewshot_data/chromem.index"

// DefaultIndexDir is the default directory for chromem indexes.
const DefaultIndexDir = "fewshot_data"

// IndexPathForType returns the absolute path to the chromem index for the given embedding type.
func IndexPathForType(embeddingType string) string {
	var rel string
	switch embeddingType {
	case "local":
		rel = DefaultIndexDir + "/chromem_local.index"
	case "gemini", "":
		rel = DefaultIndexDir + "/chromem_gemini.index"
	default:
		rel = DefaultIndexDir + "/chromem_gemini.index"
	}
	return ResolveModulePath(rel)
}

// Save persists the store to a single file.
// The file contains: [4-byte LE: chromemLen][chromemGob]
// All example metadata (sql, schema, db_id, evidence, format, question) is already
// stored in the ChromaDB document metadata and content, so no separate examples.gob is needed.
// The chromem export is streamed directly to the file to avoid holding a full copy
// of the serialized blob in memory (a few hundred MB for paper-aligned few-shot data).
func (s *ChromemStore) Save(path string) error {
	if s.collection == nil {
		return fmt.Errorf("store is not initialized")
	}

	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create file: %w", err)
	}
	success := false
	defer func() {
		if !success {
			_ = f.Close()
			_ = os.Remove(path)
		}
	}()

	// Reserve 4 bytes for the length prefix; patch after we know the size.
	if _, err := f.Write(make([]byte, 4)); err != nil {
		return fmt.Errorf("reserve length: %w", err)
	}

	startOffset, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		return fmt.Errorf("seek: %w", err)
	}

	if err := s.db.ExportToWriter(f, false, "", collectionName); err != nil {
		return fmt.Errorf("export chromem: %w", err)
	}

	endOffset, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		return fmt.Errorf("seek end: %w", err)
	}
	chromemLen := uint32(endOffset - startOffset)
	if int64(chromemLen) != endOffset-startOffset {
		return fmt.Errorf("chromem blob too large for 32-bit length header")
	}

	// Patch the length prefix.
	sizeBuf := make([]byte, 4)
	binary.LittleEndian.PutUint32(sizeBuf, chromemLen)
	if _, err := f.WriteAt(sizeBuf, 0); err != nil {
		return fmt.Errorf("write length: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close file: %w", err)
	}
	success = true
	return nil
}

// LoadChromemStore loads a pre-built chromem store.
// If path is a directory, it appends "/chromem.index".
// If path is a file, it loads that file directly.
func LoadChromemStore(path string) (*ChromemStore, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("stat path: %w", err)
	}
	if info.IsDir() {
		return LoadChromemStoreFile(path + "/chromem.index")
	}
	return LoadChromemStoreFile(path)
}

// LoadChromemStoreFile loads a pre-built chromem store from an explicit file path.
func LoadChromemStoreFile(path string) (*ChromemStore, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}
	if len(data) < 4 {
		return nil, fmt.Errorf("file too short")
	}

	chromemLen := int(binary.LittleEndian.Uint32(data[:4]))
	if chromemLen < 0 || chromemLen > len(data)-4 {
		return nil, fmt.Errorf("invalid chromem length: %d", chromemLen)
	}
	chromemBytes := data[4 : 4+chromemLen]

	db := chromem.NewDB()
	if err := db.ImportFromReader(bytes.NewReader(chromemBytes), ""); err != nil {
		return nil, fmt.Errorf("import chromem: %w", err)
	}

	collection := db.GetCollection(collectionName, nil)
	if collection == nil {
		return nil, fmt.Errorf("collection %q not found", collectionName)
	}

	// Reconstruct []ExampleRow from ChromaDB document metadata and content.
	// Each example carries three pre-rendered schema strings under separate
	// metadata keys (schema_sql_create, schema_m_schema, schema_mac_schema).
	examples := make([]ExampleRow, collection.Count())
	for i := range examples {
		id := strconv.Itoa(i)
		doc, err := collection.GetByID(context.Background(), id)
		if err != nil {
			return nil, fmt.Errorf("get document %s: %w", id, err)
		}
		examples[i] = ExampleRow{
			Question: doc.Content,
			SQL:      doc.Metadata["sql"],
			Schemas: map[string]string{
				SchemaKeySQLCreate: doc.Metadata["schema_sql_create"],
				SchemaKeyMSchema:   doc.Metadata["schema_m_schema"],
				SchemaKeyMACSchema: doc.Metadata["schema_mac_schema"],
			},
			SQLClass: doc.Metadata["sql_class"],
			DBID:     doc.Metadata["db_id"],
			Evidence: doc.Metadata["evidence"],
			Vector:   doc.Embedding,
		}
	}

	return &ChromemStore{
		db:         db,
		collection: collection,
		examples:   examples,
	}, nil
}

// LoadExamplesJSON loads examples from the paper-aligned few-shot JSON file.
// Each entry must include db_id, question, evidence, SQL, and at least one of
// sql_create / m_schema / mac_schema.
func LoadExamplesJSON(path string) ([]ExampleRow, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}

	var raw []struct {
		ID        string `json:"id"`
		DBID      string `json:"db_id"`
		Question  string `json:"question"`
		Evidence  string `json:"evidence"`
		SQL       string `json:"SQL"`
		SQLClass  string `json:"sql_class"`
		SQLCreate string `json:"sql_create"`
		MSchema   string `json:"m_schema"`
		MACSchema string `json:"mac_schema"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("unmarshal JSON: %w", err)
	}

	rows := make([]ExampleRow, len(raw))
	for i, r := range raw {
		rows[i] = ExampleRow{
			ID:       r.ID,
			Question: r.Question,
			SQL:      r.SQL,
			Schemas: map[string]string{
				SchemaKeySQLCreate: r.SQLCreate,
				SchemaKeyMSchema:   r.MSchema,
				SchemaKeyMACSchema: r.MACSchema,
			},
			SQLClass: r.SQLClass,
			DBID:     r.DBID,
			Evidence: r.Evidence,
		}
	}
	return rows, nil
}

// NewChromemStoreWithEmbeddings builds a ChromemStore from examples, embedding them with the given embedder.
// Use NewChromemStoreWithEmbeddingsChunked for large datasets to avoid OOM.
func NewChromemStoreWithEmbeddings(ctx context.Context, examples []ExampleRow, embedder Embedder) (*ChromemStore, error) {
	return NewChromemStoreWithEmbeddingsChunked(ctx, examples, embedder, 0, nil)
}

// NewChromemStoreWithEmbeddingsChunked builds a ChromemStore from examples, embedding them in chunks.
// The chunkSize parameter controls how many examples are embedded per batch. If chunkSize is 0,
// it defaults to 100. A logger function is called with progress updates.
func NewChromemStoreWithEmbeddingsChunked(ctx context.Context, examples []ExampleRow, embedder Embedder, chunkSize int, logger func(string)) (*ChromemStore, error) {
	if len(examples) == 0 {
		return &ChromemStore{}, nil
	}

	if chunkSize <= 0 {
		chunkSize = 100
	}
	if logger == nil {
		logger = func(string) {}
	}

	db := chromem.NewDB()
	collection, err := db.CreateCollection(collectionName, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("create chromem collection: %w", err)
	}

	// Process examples in chunks
	total := len(examples)
	allExamples := make([]ExampleRow, 0, total)

	for start := 0; start < total; start += chunkSize {
		end := start + chunkSize
		if end > total {
			end = total
		}

		chunk := examples[start:end]
		logger(fmt.Sprintf("embedding chunk %d-%d/%d...", start, end, total))

		// Extract questions from this chunk
		questions := make([]string, len(chunk))
		for i, ex := range chunk {
			questions[i] = ex.Question
		}

		// Embed the chunk
		vecs, err := embedder.Embed(ctx, questions)
		if err != nil {
			return nil, fmt.Errorf("embed chunk [%d:%d]: %w", start, end, err)
		}

		if len(vecs) != len(chunk) {
			// Can't close db directly, just let GC handle it
			return nil, fmt.Errorf("embedding count mismatch: got %d, want %d", len(vecs), len(chunk))
		}

		// Add to chromem collection
		docs := make([]chromem.Document, len(chunk))
		for i, ex := range chunk {
			docID := strconv.Itoa(start + i)
			docs[i] = chromem.Document{
				ID:        docID,
				Content:   ex.Question,
				Embedding: vecs[i],
				Metadata: map[string]string{
					"sql":               ex.SQL,
					"db_id":             ex.DBID,
					"evidence":          ex.Evidence,
					"sql_class":         ex.SQLClass,
					"schema_sql_create": ex.Schemas[SchemaKeySQLCreate],
					"schema_m_schema":   ex.Schemas[SchemaKeyMSchema],
					"schema_mac_schema": ex.Schemas[SchemaKeyMACSchema],
				},
			}
			allExamples = append(allExamples, ExampleRow{
				ID:       ex.ID,
				Question: ex.Question,
				SQL:      ex.SQL,
				Schemas:  ex.Schemas,
				SQLClass: ex.SQLClass,
				DBID:     ex.DBID,
				Evidence: ex.Evidence,
				Vector:   vecs[i],
			})
		}

		addBatchSize := len(docs)
		if err := collection.AddDocuments(ctx, docs, addBatchSize); err != nil {
			return nil, fmt.Errorf("add documents chunk [%d:%d]: %w", start, end, err)
		}
	}

	return &ChromemStore{
		db:         db,
		collection: collection,
		examples:   allExamples,
	}, nil
}

// SchemaKeyForFormat returns the JSON schema key for the given representation.
// Defaults to M-Schema when no specific mapping exists.
func SchemaKeyForFormat(f representation.Format) string {
	switch f {
	case representation.DDL:
		return SchemaKeySQLCreate
	case representation.MACSchema:
		return SchemaKeyMACSchema
	default:
		return SchemaKeyMSchema
	}
}
