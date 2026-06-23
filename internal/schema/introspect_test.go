package schema

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDefaultIntrospectOptions(t *testing.T) {
	opts := DefaultIntrospectOptions()
	assert.Equal(t, 5, opts.SampleValuesPerColumn)
	assert.Equal(t, 50, opts.MaxColumnsPerTable)
}

func TestDialectFromDriverName(t *testing.T) {
	tests := []struct {
		driver   string
		expected string
	}{
		{"sqlite3", "sqlite"},
		{"mysql", "mysql"},
		{"mysql", "mysql"},
		{"pgx", "postgres"},
		{"postgres", "postgres"},
		{"postgres", "postgres"},
		{"unknown", "sqlite"},
		{"", "sqlite"},
	}

	for _, tt := range tests {
		t.Run(tt.driver, func(t *testing.T) {
			assert.Equal(t, tt.expected, DialectFromDriverName(tt.driver))
		})
	}
}
