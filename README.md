# text2sql

A Go implementation of **N-rep (N-representation consistency)**, a robust and cost-efficient text-to-SQL framework from the paper [Cheaper, Better, Faster, Stronger: Robust Text-to-SQL without Chain-of-Thought or Fine-Tuning](https://arxiv.org/abs/2505.14174).

N-rep achieves comparable accuracy to state-of-the-art methods by generating multiple SQL candidates from different schema representations and selecting the best via confidence-aware voting.

## Features

- **N-rep pipeline** — schema linking, multi-candidate generation, two-stage selection
- **5 schema representation formats** — DDL, M-Schema, MAC-Schema, Basic, JSON
- **3-level schema filtering** — no filtering, table-only, full (table + column)
- **Local embedding** — ONNX via Hugot (CPU) or Gemini API, no external dependencies for local
- **Few-shot retrieval** — pre-built chromem-go index with per-format schema strings, <10ms query
- **Two-stage candidate selection** — execution-based voting + CHASE-style pairwise LLM comparison
- **SQLite, MySQL, PostgreSQL** introspection
- **Read-only SQL safety** — keyword-based validation prevents destructive queries

## Quick Start

```go
package main

import (
    "context"
    "database/sql"
    "fmt"

    _ "github.com/mattn/go-sqlite3"
    "github.com/rl1809/text2sql"
)

func main() {
    db, err := sql.Open("sqlite3", "mydb.sqlite")
    if err != nil {
        panic(err)
    }
    defer db.Close()

    t2s, err := text2sql.New(db, "sqlite", "gemini", apiKey, "gemini-3.5-flash")
    if err != nil {
        panic(err)
    }

    sqlStr, err := t2s.TextToSQL(context.Background(), "How many users registered in January 2024?")
    if err != nil {
        panic(err)
    }
    fmt.Println(sqlStr)
}
```

Set `TEXT2SQL_EMBEDDING_TYPE=gemini` (or `local`) to enable few-shot retrieval.

## Environment Variables

| Variable | Description |
|----------|-------------|
| `TEXT2SQL_PROVIDER` | LLM provider: `openai`, `anthropic`, `gemini`, `azure`, `openrouter` |
| `TEXT2SQL_MODEL` | Model name (auto-selected per provider if empty) |
| `TEXT2SQL_DB_URI` | Database URI for CLI |
| `TEXT2SQL_DIALECT` | SQL dialect: `sqlite`, `mysql`, `postgres` |
| `TEXT2SQL_EMBEDDING_TYPE` | Embedder type: `local` (ONNX) or `gemini` (Google API, default) |
| `TEXT2SQL_EMBEDDER_MODEL_PATH` | Path to local ONNX embedder model (e.g., `models/multilingual-e5-small`) |
| `OPENAI_API_KEY` | OpenAI / OpenRouter API key |
| `ANTHROPIC_API_KEY` | Anthropic API key |
| `GOOGLE_API_KEY` | Google API key |
| `AZURE_OPENAI_API_KEY` | Azure API key |
| `AZURE_OPENAI_ENDPOINT` | Azure endpoint URL |
| `OPENAI_BASE_URL` | Custom base URL for OpenAI-compatible endpoints |

## Architecture

```
User Question
     │
     ▼
Schema Linker (parallel per format: DDL, MAC-Schema, M-Schema)
     │
     ▼
Filtered Schemas (3 levels: no filtering, table-only, full)
     │
     ▼
SQL Candidate Generator (parallel per config → 5 candidates)
     │
     ▼
SQL Validator (read-only check)
     │
     ▼
Candidate Selector
     │
     ├─ High confidence → Execution-based voting
     └─ Low confidence → CHASE-style pairwise LLM voting
          │
          ▼
      Final SQL
```

## CLI

```bash
text2sql generate "How many orders?" \
         --db-uri "sqlite:///mydb.sqlite" \
         --provider openai
```

## Supported Providers

| Provider | Package |
|----------|---------|
| OpenAI (GPT-5.5, GPT-5.4 mini/nano, etc.) | `openai` |
| Anthropic Claude (Sonnet 4.6, Opus 4.8, etc.) | `anthropic` |
| Google Gemini (3.5 Flash, 3.1 Pro, etc.) | `gemini` |
| Azure OpenAI | `azure` |
| OpenRouter / any OpenAI-compatible | `openrouter` |

## Few-shot Retrieval

The pipeline supports **dynamic few-shot example retrieval** using a pre-built chromem-go in-memory index for fast cosine similarity search. Examples are embedded offline during the build step and stored in the index, so query-time only requires embedding the user's question (not re-embedding all examples).

The few-shot corpus (`fewshot_data/fewshot_examples.json`, ~7k multi-table BIRD-style questions) is curated to align with the paper's training distribution. The optional Vietnamese-translated mirror `fewshot_examples.vi.json` lets the retriever match Vietnamese user questions against Vietnamese examples for better recall. Each example carries three pre-rendered schema strings — `sql_create` (DDL), `m_schema`, and `mac_schema` — so the prompt builder picks the right variant for each candidate's representation format (matching the Python reference's `GenaCoTwEvidencePromptFormatter(fewshot_schema_key=schema_format)`).

### Setup

1. **Local embedding model** (ONNX, ~470 MB, git-ignored):
   ```bash
   python3 scripts/download_embedder_model.py
   # Produces models/multilingual-e5-small/{model.onnx, config.json, tokenizer*.json, special_tokens_map.json}
   ```

   Requires `pip install "optimum[exporters]" transformers`. Uses `intfloat/multilingual-e5-small`, which handles both English and Vietnamese queries.

2. **(Optional) Translate the few-shot corpus to Vietnamese** — one-time GPU pass, see `scripts/translate_fewshot_to_vi.py`. The translated file is `fewshot_data/fewshot_examples.vi.json`. Skip if your queries are only in English.

3. **Build the few-shot index** (run once, outputs portable binary):
   ```bash
   # Gemini-embedded index (768-dim)
   TEXT2SQL_EMBEDDING_TYPE=gemini \
   go run scripts/build_fewshot_index.go

   # Local ONNX-embedded index (1024-dim)
   TEXT2SQL_EMBEDDING_TYPE=local \
   TEXT2SQL_EMBEDDER_MODEL_PATH=models/multilingual-e5-small \
   go run scripts/build_fewshot_index.go
   ```

   This creates:
   - `fewshot_data/chromem_gemini.index` — embedded with Gemini API
   - `fewshot_data/chromem_local.index` — embedded with local ONNX model

   The pipeline auto-selects the correct index based on `TEXT2SQL_EMBEDDING_TYPE`.

### Programmatic Usage

```go
import (
    "github.com/rl1809/text2sql"
    _ "github.com/mattn/go-sqlite3"
)

// New() enables few-shot retrieval automatically when TEXT2SQL_EMBEDDING_TYPE is set.
// The pipeline auto-selects the correct index (chromem_gemini.index or chromem_local.index).
t2s, err := text2sql.New(db, "sqlite", "gemini", apiKey, "gemini-3.5-flash")
if err != nil {
    panic(err)
}

// Generate SQL — pipeline uses few-shot retrieval automatically
sql, err := t2s.TextToSQL(ctx, "How many orders were placed last month?")
```

The pipeline automatically:
- Enables the embedder based on `TEXT2SQL_EMBEDDING_TYPE` (local or gemini)
- Loads the corresponding pre-built index (`chromem_gemini.index` or `chromem_local.index`)
- Embeds the user's question and retrieves relevant examples at query time

### How It Works

- At **query time**: `text2sql.New()` checks `TEXT2SQL_EMBEDDING_TYPE` and loads the matching pre-built index. No embedding API calls at startup.
- The user's question is embedded via the configured embedder (~100ms on CPU for local ONNX), then cosine similarity search finds the top-K relevant examples in <10ms.
- For each candidate, the pipeline picks the matching schema string (DDL / M-Schema / MAC-Schema) from the example's metadata and uses it in the few-shot prompt, mirroring the paper's §4.2.
- Using a **matching embedder** matters: embeddings are not compatible between local ONNX (1024-dim) and Gemini (768-dim). Build both indexes and set `TEXT2SQL_EMBEDDING_TYPE` to select.

## License

MIT
