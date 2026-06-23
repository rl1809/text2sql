//go:build ignore

// Build script for creating a portable chromem-go few-shot index.
// Run with: go run scripts/build_fewshot_index.go --embedding-type=gemini
//
// Prerequisites:
//   - fewshot_data/fewshot_examples.json must exist
//   - For local embedder: TEXT2SQL_EMBEDDING_TYPE=local (model auto-downloaded)
//   - For gemini embedder: GOOGLE_API_KEY env var
//
// Output:
//   - fewshot_data/chromem_gemini.index for gemini embedder (768 dim)
//   - fewshot_data/chromem_local.index for local embedder (1024 dim)
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/rl1809/text2sql/internal/retrieval"
)

func main() {
	embeddingType := flag.String("embedding-type", "gemini", "Embedding type: 'local' or 'gemini' (default: gemini)")
	examplesPath := flag.String("examples", "fewshot_data/fewshot_examples.json", "Path to fewshot examples JSON")
	chunkSize := flag.Int("chunk-size", 100, "Embedding chunk size")
	flag.Parse()

	// Resolve paths
	examplesPath = resolvePathPtr(examplesPath)

	// Determine output path based on embedding type
	var outputPath string
	switch *embeddingType {
	case "local":
		outputPath = "fewshot_data/chromem_local.index"
	case "gemini":
		outputPath = "fewshot_data/chromem_gemini.index"
	default:
		log.Fatalf("unsupported embedding type: %q (supported: local, gemini)", *embeddingType)
	}
	outputPath = resolvePath(outputPath)

	log.Printf("Building fewshot index with embedding type: %s", *embeddingType)
	log.Printf("Examples: %s", *examplesPath)
	log.Printf("Output: %s", outputPath)
	log.Printf("Chunk size: %d", *chunkSize)

	rows, err := retrieval.LoadExamplesJSON(*examplesPath)
	if err != nil {
		log.Fatalf("load examples: %v", err)
	}
	log.Printf("Loaded %d examples", len(rows))

	// Create embedder based on type
	var embedder retrieval.Embedder
	switch *embeddingType {
	case "local":
		embedder, err = retrieval.NewLocalEmbedder(retrieval.LocalEmbedderConfig{})
	case "gemini":
		embedder, err = retrieval.NewGeminiEmbedder("")
	}
	if err != nil {
		log.Fatalf("create embedder: %v", err)
	}

	startTime := time.Now()
	progress := newProgressLogger(len(rows), *chunkSize)

	store, err := retrieval.NewChromemStoreWithEmbeddingsChunked(
		context.Background(),
		rows,
		embedder,
		*chunkSize,
		progress.Log,
	)
	embedder.Close()
	if err != nil {
		log.Fatalf("create store: %v", err)
	}

	if err := os.MkdirAll(filepath.Dir(outputPath), 0755); err != nil {
		log.Fatalf("create output dir: %v", err)
	}
	if err := store.Save(outputPath); err != nil {
		log.Fatalf("save store: %v", err)
	}

	info, _ := os.Stat(outputPath)
	elapsed := time.Since(startTime)
	log.Printf("Index saved to %s (%.1f MB, %d examples) in %s",
		outputPath, float64(info.Size())/1024/1024, len(rows), elapsed.Round(time.Second))
}

// progressLogger tracks and reports embedding progress.
type progressLogger struct {
	total     int
	chunkSize int
	processed int
	startTime time.Time
}

func newProgressLogger(total, chunkSize int) *progressLogger {
	return &progressLogger{
		total:     total,
		chunkSize: chunkSize,
		startTime: time.Now(),
	}
}

func (p *progressLogger) Log(msg string) {
	newProcessed := p.processed + p.chunkSize
	if newProcessed > p.total {
		newProcessed = p.total
	}
	// Only log when we've actually progressed (avoid duplicate lines from chunked embedding)
	if newProcessed <= p.processed {
		return
	}
	p.processed = newProcessed
	percent := float64(p.processed) / float64(p.total) * 100
	elapsed := time.Since(p.startTime)

	var rateStr string
	if elapsed < 200*time.Millisecond {
		rateStr = "..."
	} else {
		rate := float64(p.processed) / elapsed.Seconds()
		rateStr = fmt.Sprintf("%d", int(rate))
	}

	var memMB string
	if p.processed >= p.chunkSize { // Skip memory on first call
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		memMB = fmt.Sprintf("%d MB heap", int(float64(m.Alloc)/1024/1024))
	} else {
		memMB = "..."
	}

	fmt.Printf("\r[%d/%d] %d%% — %s ex/s — %s — %s elapsed",
		p.processed, p.total, int(percent), rateStr, memMB, elapsed.Round(time.Second))
	if p.processed >= p.total {
		fmt.Println()
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return fallback
}

func resolvePath(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	dir, _ := os.Getwd()
	return filepath.Join(dir, p)
}

func resolvePathPtr(p *string) *string {
	resolved := resolvePath(*p)
	return &resolved
}
