package pipeline

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExecutionMatch(t *testing.T) {
	tests := []struct {
		name string
		a    []map[string]any
		b    []map[string]any
		want bool
	}{
		{
			name: "identical empty results",
			a:    []map[string]any{},
			b:    []map[string]any{},
			want: true,
		},
		{
			name: "identical single row",
			a:    []map[string]any{{"id": float64(1), "name": "Alice"}},
			b:    []map[string]any{{"id": float64(1), "name": "Alice"}},
			want: true,
		},
		{
			name: "different column values",
			a:    []map[string]any{{"id": float64(1), "name": "Alice"}},
			b:    []map[string]any{{"id": float64(2), "name": "Bob"}},
			want: false,
		},
		{
			name: "different row count",
			a:    []map[string]any{{"id": float64(1)}},
			b:    []map[string]any{{"id": float64(1)}, {"id": float64(2)}},
			want: false,
		},
		{
			name: "same floats within tolerance and round",
			a:    []map[string]any{{"val": float64(3.141592653)}},
			b:    []map[string]any{{"val": float64(3.141592654)}},
			want: true,
		},
		{
			name: "same floats within tolerance small diff",
			a:    []map[string]any{{"val": float64(1.0)}},
			b:    []map[string]any{{"val": float64(1.0000000005)}},
			want: true,
		},
		{
			name: "floats outside tolerance",
			a:    []map[string]any{{"val": float64(1.0)}},
			b:    []map[string]any{{"val": float64(1.2)}},
			want: false,
		},
		{
			name: "mixed row order same content",
			a: []map[string]any{
				{"id": float64(1), "name": "Alice"},
				{"id": float64(2), "name": "Bob"},
			},
			b: []map[string]any{
				{"id": float64(2), "name": "Bob"},
				{"id": float64(1), "name": "Alice"},
			},
			want: true,
		},
		{
			name: "null handling",
			a:    []map[string]any{{"val": nil}},
			b:    []map[string]any{{"val": nil}},
			want: true,
		},
		{
			name: "null vs non-null",
			a:    []map[string]any{{"val": nil}},
			b:    []map[string]any{{"val": float64(0)}},
			want: false,
		},
		{
			name: "bool handling",
			a:    []map[string]any{{"active": true}, {"active": false}},
			b:    []map[string]any{{"active": true}, {"active": false}},
			want: true,
		},
		{
			name: "int handling",
			a:    []map[string]any{{"count": int(42)}},
			b:    []map[string]any{{"count": int(42)}},
			want: true,
		},
		{
			name: "different column names",
			a:    []map[string]any{{"a": float64(1)}},
			b:    []map[string]any{{"b": float64(1)}},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := executionMatch(tt.a, tt.b)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestValueKey(t *testing.T) {
	// Verify valueKey produces deterministic, comparable strings.
	// Values within the 1e-9 tolerance round to the same string.
	key1 := valueKey(float64(3.1415926535))
	key2 := valueKey(float64(3.1415926540))
	assert.Equal(t, key1, key2, "floats within 1e-9 tolerance should produce equal keys")

	key3 := valueKey(float64(3.1415926535))
	key4 := valueKey(float64(3.1415926535))
	assert.Equal(t, key3, key4, "identical floats should produce equal keys")

	assert.NotEqual(t, valueKey(float64(1.0)), valueKey(float64(1.1)), "floats outside tolerance should differ")

	tests := []struct {
		name  string
		input any
	}{
		{"nil", nil},
		{"float", float64(3.1415926535)},
		{"float32", float32(2.718281828)},
		{"int", 42},
		{"int64", int64(99)},
		{"string", "hello"},
		{"bool true", true},
		{"bool false", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := valueKey(tt.input)
			assert.NotEmpty(t, got)
		})
	}
}

func TestRowKey(t *testing.T) {
	row := map[string]any{
		"name": "Alice",
		"id":   float64(1),
		"active": true,
	}
	key := rowKey(row)
	assert.Contains(t, key, "active=b:1")
	assert.Contains(t, key, "id=")
	assert.Contains(t, key, "name=s:Alice")
}
