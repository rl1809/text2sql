package retrieval

import (
	"os"
	"path/filepath"
	"testing"
)

func TestModuleRoot(t *testing.T) {
	root := moduleRoot()
	if root == "" {
		t.Fatal("moduleRoot() returned empty string")
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); os.IsNotExist(err) {
		t.Fatalf("moduleRoot() returned %q but go.mod not found there", root)
	}
}

func TestResolveModulePath(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantRoot bool
	}{
		{
			name:     "absolute path unchanged",
			input:    "/absolute/path/to/model",
			wantRoot: false,
		},
		{
			name:     "relative path resolved",
			input:    "relative/path",
			wantRoot: true,
		},
		{
			name:     "empty path",
			input:    "",
			wantRoot: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ResolveModulePath(tt.input)
			if tt.wantRoot {
				root := moduleRoot()
				expected := filepath.Join(root, tt.input)
				if result != expected {
					t.Errorf("ResolveModulePath(%q) = %q, want %q", tt.input, result, expected)
				}
			} else {
				if result != tt.input {
					t.Errorf("ResolveModulePath(%q) = %q, want %q", tt.input, result, tt.input)
				}
			}
		})
	}
}

func TestResolveModelPath(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "empty uses default",
			input:    "",
			expected: DefaultModelPath,
		},
		{
			name:     "absolute path unchanged",
			input:    "/absolute/path",
			expected: "/absolute/path",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := resolveModelPath(tt.input)
			if tt.input == "" {
				// For empty, it should use DefaultModelPath resolved to module root
				expected := filepath.Join(moduleRoot(), DefaultModelPath)
				if result != expected {
					t.Errorf("resolveModelPath(%q) = %q, want %q", tt.input, result, expected)
				}
			} else {
				if result != tt.expected {
					t.Errorf("resolveModelPath(%q) = %q, want %q", tt.input, result, tt.expected)
				}
			}
		})
	}
}
