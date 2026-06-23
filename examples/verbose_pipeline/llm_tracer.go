// LLM-call tracer for the verbose pipeline example.
//
// This is a transparent wrapper around any llm.Client. It logs every Chat
// request that the pipeline makes — system prompt, user prompt, and which
// stage invoked it (schema-linking / candidate-generation / selector).
//
// The library is unchanged; we instrument at the example boundary because
// production callers don't pay any cost.
package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/rl1809/text2sql/internal/llm"
)

// tracedClient wraps an llm.Client and logs each Chat call.
//
// The label is a short string identifying the caller (e.g. "schema-link",
// "candidate-gen[0]") — we tag every log line with it so users can see which
// pipeline stage fired which LLM request.
type tracedClient struct {
	inner llm.Client
	label string
	start time.Time
}

func newTracedClient(inner llm.Client, label string) *tracedClient {
	return &tracedClient{inner: inner, label: label, start: time.Now()}
}

func (t *tracedClient) Chat(ctx context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
	t.dumpMessages(req.Messages)
	resp, err := t.inner.Chat(ctx, req)
	if err != nil {
		fmt.Printf("    [%-22s] ✗ error: %v\n", t.label, err)
		return nil, err
	}
	preview := resp.Content
	if len(preview) > 200 {
		preview = preview[:200] + "..."
	}
	fmt.Printf("    [%-22s] ← response (%d chars): %s\n", t.label, len(resp.Content), preview)
	if _, ok := os.LookupEnv("TEXT2SQL_TRACER_FULL"); ok {
		// Opt-in: dump the full response, useful when debugging parser failures.
		fmt.Printf("    [%-22s] FULL response:\n%s\n", t.label, indentBlock("    │   ", resp.Content))
	}
	return resp, nil
}

func (t *tracedClient) ChatStream(ctx context.Context, req llm.ChatRequest) (<-chan llm.StreamChunk, error) {
	t.dumpMessages(req.Messages)
	return t.inner.ChatStream(ctx, req)
}

func (t *tracedClient) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	return t.inner.Embed(ctx, texts)
}

func (t *tracedClient) Close() error { return t.inner.Close() }

func (t *tracedClient) dumpMessages(msgs []llm.Message) {
	elapsed := time.Since(t.start).Round(10 * time.Millisecond)
	fmt.Printf("\n    ┌── [%-22s] LLM call @ %s ─────────────────────\n", t.label, elapsed)
	for i, m := range msgs {
		role := strings.ToUpper(string(m.Role))
		fmt.Printf("    │ msg[%d] %s (%d chars):\n", i, role, len(m.Content))
		printIndented(fmt.Sprintf("    │   "), m.Content)
	}
	fmt.Printf("    └─────────────────────────────────────────────────\n")
}

func printIndented(prefix, s string) {
	for _, line := range strings.Split(s, "\n") {
		fmt.Printf("%s%s\n", prefix, line)
	}
}

// indentBlock indents every line of s with prefix and returns the result as a
// single string with embedded newlines (no trailing newline).
func indentBlock(prefix, s string) string {
	return prefix + strings.ReplaceAll(s, "\n", "\n"+prefix)
}

// Compile-time check that we satisfy the interface.
var _ llm.Client = (*tracedClient)(nil)