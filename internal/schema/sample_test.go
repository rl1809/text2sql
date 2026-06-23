package schema

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIntrospectOptions(t *testing.T) {
	opts := IntrospectOptions{
		SampleValuesPerColumn: 10,
		MaxColumnsPerTable:    20,
	}
	assert.Equal(t, 10, opts.SampleValuesPerColumn)
	assert.Equal(t, 20, opts.MaxColumnsPerTable)
}
