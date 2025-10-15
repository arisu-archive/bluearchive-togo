package writer

import (
	"fmt"
	"os"
	"path/filepath"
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

// WriteFile writes generated Go code to a file
func (w *Writer) WriteFile(filename string, content string) error {
	// Ensure output directory exists
	if err := os.MkdirAll(w.outputDir, 0o755); err != nil {
		return fmt.Errorf("failed to create output directory %s: %w", w.outputDir, err)
	}

	// Construct full path
	fullPath := filepath.Join(w.outputDir, filename)

	// Write file
	if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
		return fmt.Errorf("failed to write file %s: %w", fullPath, err)
	}

	return nil
}

// EnsureOutputDir creates the output directory if it doesn't exist
func (w *Writer) EnsureOutputDir() error {
	return os.MkdirAll(w.outputDir, 0o755)
}
