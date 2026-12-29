package artifact

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Writer handles path-validated file output into a target directory.
type Writer struct {
	outputDir string
}

const (
	dirMode  = 0o750
	fileMode = 0o644
)

var (
	// ErrEmptyPath indicates an empty or dot-only artifact path.
	ErrEmptyPath = errors.New("invalid empty artifact path")
	// ErrAbsolutePath indicates an absolute or volume-qualified artifact path.
	ErrAbsolutePath = errors.New("artifact path must be relative")
	// ErrPathEscape indicates an artifact path that escapes the output directory.
	ErrPathEscape = errors.New("artifact path escapes output directory")
)

// NewWriter creates a new file writer rooted at outputDir.
func NewWriter(outputDir string) *Writer {
	return &Writer{
		outputDir: outputDir,
	}
}

// ValidateArtifacts rejects paths that do not remain under the output directory.
func (w *Writer) ValidateArtifacts(artifacts []Artifact) error {
	resolvedRoot, err := resolveExistingPath(w.outputDir)
	if err != nil {
		return fmt.Errorf("resolve output directory %q: %w", w.outputDir, err)
	}

	for _, item := range artifacts {
		if err := validateArtifactPath(w.outputDir, resolvedRoot, item.Path); err != nil {
			return err
		}
	}
	return nil
}

// WriteArtifacts validates an entire batch before writing any of its files.
func (w *Writer) WriteArtifacts(artifacts []Artifact) error {
	if err := w.ValidateArtifacts(artifacts); err != nil {
		return err
	}
	for _, item := range artifacts {
		fullPath := filepath.Join(w.outputDir, filepath.Clean(item.Path))
		if err := os.MkdirAll(filepath.Dir(fullPath), dirMode); err != nil {
			return fmt.Errorf("create parent directory for %s: %w", item.Path, err)
		}
		//nolint:gosec // G306: generated source files are intended to be readable by downstream tools (0644).
		if err := os.WriteFile(fullPath, item.Content, fileMode); err != nil {
			return fmt.Errorf("write artifact %s: %w", item.Path, err)
		}
	}
	return nil
}

// WriteFile writes generated text content to a single relative file path.
func (w *Writer) WriteFile(filename, content string) error {
	return w.WriteArtifacts([]Artifact{{Path: filename, Content: []byte(content)}})
}

// EnsureOutputDir creates the output directory if it does not exist.
func (w *Writer) EnsureOutputDir() error {
	if err := os.MkdirAll(w.outputDir, dirMode); err != nil {
		return fmt.Errorf("create output directory %q: %w", w.outputDir, err)
	}
	return nil
}

func validateArtifactPath(outputDir, resolvedRoot, rawPath string) error {
	clean := filepath.Clean(rawPath)
	if rawPath == "" || clean == "." {
		return ErrEmptyPath
	}
	if filepath.IsAbs(clean) || filepath.VolumeName(clean) != "" {
		return fmt.Errorf("%w: %s", ErrAbsolutePath, rawPath)
	}
	parentPrefix := ".." + string(filepath.Separator)
	if clean == ".." || strings.HasPrefix(clean, parentPrefix) {
		return fmt.Errorf("%w: %s", ErrPathEscape, rawPath)
	}

	fullPath := filepath.Join(outputDir, clean)
	resolvedPath, err := resolveExistingPath(fullPath)
	if err != nil {
		return fmt.Errorf("resolve artifact path %s: %w", rawPath, err)
	}
	rel, err := filepath.Rel(resolvedRoot, resolvedPath)
	if err != nil {
		return fmt.Errorf("compare resolved artifact path %s with output directory: %w", rawPath, err)
	}
	if rel == ".." || strings.HasPrefix(rel, parentPrefix) || filepath.IsAbs(rel) {
		return fmt.Errorf("%w: %s", ErrPathEscape, rawPath)
	}
	return nil
}

// resolveExistingPath evaluates links in the deepest existing ancestor and
// appends any nonexistent path components without requiring them to exist.
func resolveExistingPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve absolute path %q: %w", path, err)
	}

	existing, missing, err := splitExistingAncestor(abs)
	if err != nil {
		return "", err
	}

	resolved, err := evalSymlinksIfNeeded(existing)
	if err != nil {
		return "", err
	}
	for _, part := range slices.Backward(missing) {
		resolved = filepath.Join(resolved, part)
	}
	return filepath.Clean(resolved), nil
}

func splitExistingAncestor(absPath string) (string, []string, error) {
	existing := filepath.Clean(absPath)
	var missing []string
	for {
		_, err := os.Lstat(existing)
		if err == nil {
			return existing, missing, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", nil, fmt.Errorf("inspect existing path %q: %w", existing, err)
		}

		parent := filepath.Dir(existing)
		if parent == existing {
			return "", nil, fmt.Errorf("no existing ancestor for %q", absPath)
		}
		missing = append(missing, filepath.Base(existing))
		existing = parent
	}
}

func evalSymlinksIfNeeded(existing string) (string, error) {
	for component := existing; ; component = filepath.Dir(component) {
		info, err := os.Lstat(component)
		if err != nil {
			return "", fmt.Errorf("inspect path component %q: %w", component, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			resolved, err := filepath.EvalSymlinks(existing)
			if err != nil {
				return "", fmt.Errorf("evaluate links in existing path %q: %w", existing, err)
			}
			return resolved, nil
		}
		if filepath.Dir(component) == component {
			return existing, nil
		}
	}
}
