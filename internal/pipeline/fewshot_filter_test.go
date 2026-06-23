package pipeline

import (
	"testing"

	"github.com/rl1809/text2sql/internal/generation"
	"github.com/rl1809/text2sql/internal/representation"
	"github.com/stretchr/testify/assert"
)

func TestFilterExamplesByFormat_KeepsExamplesWithMatchingSchema(t *testing.T) {
	exs := []generation.Example{
		{
			Question: "q1",
			SQL:      "SELECT 1",
			Schemas: map[string]string{
				"sql_create": "CREATE TABLE foo (x INTEGER)",
				"m_schema":   "m-schema for foo",
				"mac_schema": "mac-schema for foo",
			},
		},
		{
			Question: "q2",
			SQL:      "SELECT 2",
			Schemas: map[string]string{
				// Missing sql_create — should be filtered out for DDL candidates.
				"m_schema":   "m-schema for bar",
				"mac_schema": "mac-schema for bar",
			},
		},
	}

	got := filterExamplesByFormat(exs, representation.DDL)
	assert.Len(t, got, 1)
	assert.Equal(t, "q1", got[0].Question)
}

func TestFilterExamplesByFormat_FallsBackWhenNoMatch(t *testing.T) {
	exs := []generation.Example{
		{
			Question: "q1",
			SQL:      "SELECT 1",
			Schemas: map[string]string{
				// No matching format available.
				"m_schema": "m only",
			},
		},
	}
	got := filterExamplesByFormat(exs, representation.DDL)
	// Fallback returns the original list when no example has the requested format.
	assert.Len(t, got, 1)
}

func TestFilterExamplesByFormat_EmptyInput(t *testing.T) {
	got := filterExamplesByFormat(nil, representation.MSchema)
	assert.Nil(t, got)
}

func TestApplyExampleSchema_OverridesSchemaPerFormat(t *testing.T) {
	exs := []generation.Example{
		{
			Question: "q1",
			Schemas: map[string]string{
				"sql_create": "CREATE TABLE foo (x INTEGER)",
				"m_schema":   "m for foo",
				"mac_schema": "mac for foo",
			},
		},
	}

	ddlOut := applyExampleSchema(exs, representation.DDL)
	assert.Equal(t, "CREATE TABLE foo (x INTEGER)", ddlOut[0].Schema)

	macOut := applyExampleSchema(exs, representation.MACSchema)
	assert.Equal(t, "mac for foo", macOut[0].Schema)

	mOut := applyExampleSchema(exs, representation.MSchema)
	assert.Equal(t, "m for foo", mOut[0].Schema)
}

func TestApplyExampleSchema_EmptyInput(t *testing.T) {
	got := applyExampleSchema(nil, representation.DDL)
	assert.Nil(t, got)
}
