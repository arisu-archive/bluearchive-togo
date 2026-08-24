package writer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/backend"
)

// Writer handles file I/O operations
type Writer struct {
	outputDir string
}

// NewWriter creates a new file writer
func NewWriter(outputDir string) *Writer {
	return &Writer{
		outputDir: outputDir,
	}
}

// ValidateArtifacts rejects paths that do not remain under the output directory.
func (w *Writer) ValidateArtifacts(artifacts []backend.Artifact) error {
	resolvedRoot, err := resolveExistingPath(w.outputDir)
	if err != nil {
		return fmt.Errorf("resolve output directory %q: %w", w.outputDir, err)
	}

	for _, artifact := range artifacts {
		clean := filepath.Clean(artifact.Path)
		if artifact.Path == "" || clean == "." {
			return fmt.Errorf("invalid empty artifact path")
		}
		if filepath.IsAbs(clean) || filepath.VolumeName(clean) != "" {
			return fmt.Errorf("artifact path must be relative: %s", artifact.Path)
		}
		if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return fmt.Errorf("artifact path escapes output directory: %s", artifact.Path)
		}
		fullPath := filepath.Join(w.outputDir, clean)
		resolvedPath, err := resolveExistingPath(fullPath)
		if err != nil {
			return fmt.Errorf("resolve artifact path %s: %w", artifact.Path, err)
		}
		rel, err := filepath.Rel(resolvedRoot, resolvedPath)
		if err != nil {
			return fmt.Errorf("compare resolved artifact path %s with output directory: %w", artifact.Path, err)
		}
		if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return fmt.Errorf("artifact path escapes resolved output directory: %s", artifact.Path)
		}
	}
	return nil
}

// resolveExistingPath evaluates links in the deepest existing ancestor and
// appends any nonexistent path components without requiring them to exist.
func resolveExistingPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}

	existing := filepath.Clean(abs)
	var missing []string
	for {
		if _, err := os.Lstat(existing); err == nil {
			break
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("inspect existing path %q: %w", existing, err)
		}

		parent := filepath.Dir(existing)
		if parent == existing {
			return "", fmt.Errorf("no existing ancestor for %q", path)
		}
		missing = append(missing, filepath.Base(existing))
		existing = parent
	}

	resolved := existing
	for component := existing; ; component = filepath.Dir(component) {
		info, err := os.Lstat(component)
		if err != nil {
			return "", fmt.Errorf("inspect path component %q: %w", component, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			resolved, err = filepath.EvalSymlinks(existing)
			if err != nil {
				return "", fmt.Errorf("evaluate links in existing path %q: %w", existing, err)
			}
			break
		}
		if filepath.Dir(component) == component {
			break
		}
	}
	for i := len(missing) - 1; i >= 0; i-- {
		resolved = filepath.Join(resolved, missing[i])
	}
	return filepath.Clean(resolved), nil
}

// WriteArtifacts validates an entire batch before writing any of its files.
func (w *Writer) WriteArtifacts(artifacts []backend.Artifact) error {
	if err := w.ValidateArtifacts(artifacts); err != nil {
		return err
	}
	for _, artifact := range artifacts {
		fullPath := filepath.Join(w.outputDir, filepath.Clean(artifact.Path))
		if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
			return fmt.Errorf("create parent directory for %s: %w", artifact.Path, err)
		}
		if err := os.WriteFile(fullPath, artifact.Content, 0o644); err != nil {
			return fmt.Errorf("write artifact %s: %w", artifact.Path, err)
		}
	}
	return nil
}

// WriteFile writes generated Go code to a file.
func (w *Writer) WriteFile(filename string, content string) error {
	return w.WriteArtifacts([]backend.Artifact{{Path: filename, Content: []byte(content)}})
}

// EnsureOutputDir creates the output directory if it doesn't exist
func (w *Writer) EnsureOutputDir() error {
	return os.MkdirAll(w.outputDir, 0o755)
}
