package linking

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/rl1809/text2sql/internal/llm"
)

func TestExtractJSON(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "no fences returns input",
			input: `{"users": ["id", "name"]}`,
			want:  `{"users": ["id", "name"]}`,
		},
		{
			name:  "sql code fence",
			input: "Here is the JSON:\n```sql\n{\"users\": [\"id\"]}\n```",
			want:  `{"users": ["id"]}`,
		},
		{
			name:  "json code fence",
			input: "```json\n{\"users\": [\"id\"]}\n```",
			want:  `{"users": ["id"]}`,
		},
		{
			name:  "fence with trailing content",
			input: "```json\n{\"users\": [\"id\"]}\n```\n\nHere is the explanation.",
			want:  `{"users": ["id"]}`,
		},
		{
			name:  "multiline json in fence",
			input: "```json\n{\n  \"users\": [\"id\", \"name\"]\n}\n```",
			want:  "{\n  \"users\": [\"id\", \"name\"]\n}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractJSON(tt.input)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestFixJSON(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "no-op valid JSON",
			input: `{"users": ["id"]}`,
			want:  `{"users": ["id"]}`,
		},
		{
			name:  "single quotes to double quotes",
			input: `{'users': ['id']}`,
			want:  `{"users": ["id"]}`,
		},
		{
			name:  "trailing comma in object",
			input: `{"users": ["id"],}`,
			want:  `{"users": ["id"]}`,
		},
		{
			name:  "trailing comma in array",
			input: `{"users": ["id",]}`,
			want:  `{"users": ["id"]}`,
		},
		{
			name:  "newlines stripped",
			input: `{"users": ["id"]}\n`,
			want:  `{"users": ["id"]}`,
		},
		{
			name:  "text before JSON trimmed",
			input: `Here is the result: {"users": ["id"]}`,
			want:  `{"users": ["id"]}`,
		},
		{
			name:  "text after JSON trimmed",
			input: `{"users": ["id"]} -- done`,
			want:  `{"users": ["id"]}`,
		},
		{
			name:  "whitespace around trimmed",
			input: `  {"users": ["id"]}  `,
			want:  `{"users": ["id"]}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := fixJSON(tt.input)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestParseLinkResultEdgeCases(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantErr   bool
		checkResult func(*SchemaLinkResult) bool
	}{
		{
			name:    "empty columns array",
			input:   `{"users": []}`,
			wantErr: false,
			checkResult: func(r *SchemaLinkResult) bool {
				return r.LinkedTables["users"] && len(r.LinkedColumns["users"]) == 0
			},
		},
		{
			name:    "columns with mixed whitespace",
			input:   `{"users": ["id", " name ", "email"]}`,
			wantErr: false,
			checkResult: func(r *SchemaLinkResult) bool {
				return len(r.LinkedColumns["users"]) == 3
			},
		},
		{
			name:    "multiple tables",
			input:   `{"users": ["id"], "orders": ["id", "user_id"], "products": []}`,
			wantErr: false,
			checkResult: func(r *SchemaLinkResult) bool {
				return r.LinkedTables["users"] &&
					r.LinkedTables["orders"] &&
					r.LinkedTables["products"] &&
					len(r.LinkedColumns["orders"]) == 2
			},
		},
		{
			name:    "single quotes fixed to double",
			input:   `{'users': ['id']}`,
			wantErr: false,
			checkResult: func(r *SchemaLinkResult) bool {
				return r.LinkedTables["users"]
			},
		},
		{
			name:    "single quotes with trailing comma",
			input:   `{'users': ['id'],}`,
			wantErr: false,
			checkResult: func(r *SchemaLinkResult) bool {
				return r.LinkedTables["users"]
			},
		},
		{
			name:    "markdown code fence with json tag",
			input:   "```json\n{\"users\": [\"id\"]}\n```",
			wantErr: false,
			checkResult: func(r *SchemaLinkResult) bool {
				return r.LinkedTables["users"]
			},
		},
		{
			name:    "markdown code fence with sql tag",
			input:   "```sql\n{\"users\": [\"id\"]}\n```",
			wantErr: false,
			checkResult: func(r *SchemaLinkResult) bool {
				return r.LinkedTables["users"]
			},
		},
		{
			name:    "markdown code fence no lang tag",
			input:   "```\n{\"users\": [\"id\"]}\n```",
			wantErr: false,
			checkResult: func(r *SchemaLinkResult) bool {
				return r.LinkedTables["users"]
			},
		},
		{
			name:    "no JSON at all",
			input:   "I could not parse the schema.",
			wantErr: true,
		},
		{
			name:    "truly invalid JSON",
			input:   `{users: [id}`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := ParseLinkResult(tt.input)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
			assert.NotNil(t, r)
			assert.True(t, tt.checkResult(r), "check failed for input: %s", tt.input)
		})
	}
}

func TestLevelString(t *testing.T) {
	assert.Equal(t, "none", None.String())
	assert.Equal(t, "table", TableOnly.String())
	assert.Equal(t, "full", Full.String())
}

func TestFormatExampleJSON(t *testing.T) {
	// Test the helper used by linker.go
	m := map[string][]string{
		"users":  {"id", "name"},
		"orders": {},
	}
	json := formatExampleJSON(m)

	assert.Contains(t, json, `"users"`)
	assert.Contains(t, json, `"id"`)
	assert.Contains(t, json, `"name"`)
	assert.Contains(t, json, `"orders"`)
	assert.True(t, strings.HasPrefix(json, "{"))
	assert.True(t, strings.HasSuffix(json, "}"))
}

func TestBuildFewShotMessages(t *testing.T) {
	examples := []FewShotExample{
		{
			Question:   "How many users?",
			SchemaText: "table 'users' with columns: id (INTEGER)",
			Expected:   map[string][]string{"users": {"id"}},
		},
	}
	msgs := BuildSchemaLinkingMessages(examples)
	assert.Len(t, msgs, 1) // user message only
	assert.Equal(t, llm.RoleUser, msgs[0].Role)
}

func TestFormatPrompt(t *testing.T) {
	examples := []FewShotExample{
		{
			Question:   "Q1",
			SchemaText: "schema text",
			Expected:   map[string][]string{"t": {}},
		},
	}
	msgs := FormatPrompt("main question", "schema repr", "", "gpt-5.5", "Basic", examples)
	assert.GreaterOrEqual(t, len(msgs), 2) // system + user
}

func TestDefaultFewShotExamples(t *testing.T) {
	assert.NotEmpty(t, DefaultFewShotExamples)
	for _, ex := range DefaultFewShotExamples {
		assert.NotEmpty(t, ex.Question)
		assert.NotEmpty(t, ex.SchemaText)
		assert.NotNil(t, ex.Expected)
	}
}
