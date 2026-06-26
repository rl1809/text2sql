package retrieval

import (
	"os"
	"path/filepath"
	"runtime"
)

// moduleRoot returns the directory containing the go.mod file.
// It walks up from the caller's location to find the module root.
func moduleRoot() string {
	_, file, _, _ := runtime.Caller(0)
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// ResolveModulePath resolves a relative path from the module root.
// If the path is already absolute, it is returned as-is.
func ResolveModulePath(relative string) string {
	if filepath.IsAbs(relative) {
		return relative
	}
	root := moduleRoot()
	if root == "" {
		return relative
	}
	return filepath.Join(root, relative)
}

// resolveModelPath resolves a model path relative to the module root if not absolute.
// If the path is empty, DefaultModelPath is used.
func resolveModelPath(modelPath string) string {
	if modelPath == "" {
		modelPath = DefaultModelPath
	}
	if filepath.IsAbs(modelPath) {
		return modelPath
	}
	root := moduleRoot()
	if root == "" {
		return modelPath
	}
	return filepath.Join(root, modelPath)
}
