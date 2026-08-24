package writer

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/backend"
)

func TestValidateArtifactsRejectsUnsafePaths(t *testing.T) {
	t.Parallel()

	abs := filepath.Join(t.TempDir(), "absolute.py")
	tests := []struct {
		name string
		path string
	}{
		{name: "empty", path: ""},
		{name: "dot", path: "."},
		{name: "parent", path: "../escape.py"},
		{name: "nested parent", path: "models/../../escape.py"},
		{name: "absolute", path: abs},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := NewWriter(t.TempDir())
			err := w.ValidateArtifacts([]backend.Artifact{{Path: tt.path, Content: []byte("x")}})
			if err == nil {
				t.Fatalf("ValidateArtifacts(%q) returned nil error", tt.path)
			}
		})
	}
}

func TestWriteArtifactsValidatesEntireBatchBeforeWriting(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	w := NewWriter(root)
	err := w.WriteArtifacts([]backend.Artifact{
		{Path: "models.py", Content: []byte("valid")},
		{Path: "../escape.py", Content: []byte("invalid")},
	})
	if err == nil {
		t.Fatal("WriteArtifacts returned nil error for an invalid batch")
	}
	_, statErr := os.Stat(filepath.Join(root, "models.py"))
	if !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("models.py exists or could not be checked after rejected batch: %v", statErr)
	}
}

func TestWriteArtifactsRejectsExistingChildSymlinkBeforeWritingBatch(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	outside := t.TempDir()
	link := filepath.Join(root, "linked")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("operating system refused symlink creation: %v", err)
	}

	w := NewWriter(root)
	err := w.WriteArtifacts([]backend.Artifact{
		{Path: "safe.txt", Content: []byte("safe")},
		{Path: filepath.Join("linked", "escape.txt"), Content: []byte("escaped")},
	})
	if err == nil {
		t.Fatal("WriteArtifacts returned nil error for an artifact under an escaping child symlink")
	}
	if _, statErr := os.Stat(filepath.Join(root, "safe.txt")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("safe.txt exists or could not be checked after rejected batch: %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(outside, "escape.txt")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("escape.txt exists or could not be checked outside output root: %v", statErr)
	}
}

func TestWriteArtifactsRejectsExistingFileSymlink(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("original"), 0o644); err != nil {
		t.Fatalf("create outside file: %v", err)
	}
	link := filepath.Join(root, "linked.txt")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("operating system refused symlink creation: %v", err)
	}

	err := NewWriter(root).WriteFile("linked.txt", "replacement")
	if err == nil {
		t.Fatal("WriteFile returned nil error for an escaping file symlink")
	}
	content, readErr := os.ReadFile(outside)
	if readErr != nil {
		t.Fatalf("read outside file after rejected write: %v", readErr)
	}
	if got, want := string(content), "original"; got != want {
		t.Fatalf("outside file content = %q, want %q", got, want)
	}
}

func TestWriteArtifactsWritesNestedFiles(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	w := NewWriter(root)
	err := w.WriteArtifacts([]backend.Artifact{
		{Path: "python/models.py", Content: []byte("from __future__ import annotations\n")},
	})
	if err != nil {
		t.Fatalf("WriteArtifacts returned an error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "python", "models.py")); err != nil {
		t.Fatalf("nested artifact file was not written: %v", err)
	}
}
