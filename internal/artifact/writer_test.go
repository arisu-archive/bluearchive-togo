package artifact_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/internal/artifact"
)

func TestValidateArtifactsRejectsUnsafePaths(t *testing.T) {
	t.Parallel()

	abs := filepath.Join(t.TempDir(), "absolute.py")
	tests := []struct {
		name    string
		path    string
		wantErr error
	}{
		{name: "empty", path: "", wantErr: artifact.ErrEmptyPath},
		{name: "dot", path: ".", wantErr: artifact.ErrEmptyPath},
		{name: "parent", path: "../escape.py", wantErr: artifact.ErrPathEscape},
		{name: "nested parent", path: "models/../../escape.py", wantErr: artifact.ErrPathEscape},
		{name: "absolute", path: abs, wantErr: artifact.ErrAbsolutePath},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			w := artifact.NewWriter(t.TempDir())
			err := w.ValidateArtifacts([]artifact.Artifact{{Path: tt.path, Content: []byte("x")}})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ValidateArtifacts(%q) error = %v, want %v", tt.path, err, tt.wantErr)
			}
		})
	}
}

func TestWriteArtifactsValidatesEntireBatchBeforeWriting(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	w := artifact.NewWriter(root)
	err := w.WriteArtifacts([]artifact.Artifact{
		{Path: "models.py", Content: []byte("valid")},
		{Path: "../escape.py", Content: []byte("invalid")},
	})
	if !errors.Is(err, artifact.ErrPathEscape) {
		t.Fatalf("WriteArtifacts error = %v, want %v", err, artifact.ErrPathEscape)
	}
	if _, statErr := os.Stat(filepath.Join(root, "models.py")); !errors.Is(statErr, os.ErrNotExist) {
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

	w := artifact.NewWriter(root)
	err := w.WriteArtifacts([]artifact.Artifact{
		{Path: "safe.txt", Content: []byte("safe")},
		{Path: filepath.Join("linked", "escape.txt"), Content: []byte("escaped")},
	})
	if !errors.Is(err, artifact.ErrPathEscape) {
		t.Fatalf("WriteArtifacts error = %v, want %v", err, artifact.ErrPathEscape)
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

	err := artifact.NewWriter(root).WriteFile("linked.txt", "replacement")
	if !errors.Is(err, artifact.ErrPathEscape) {
		t.Fatalf("WriteFile error = %v, want %v", err, artifact.ErrPathEscape)
	}
	content, readErr := os.ReadFile(outside)
	if readErr != nil {
		t.Fatalf("read outside file after rejected write: %v", readErr)
	}
	if got, want := string(content), "original"; got != want {
		t.Fatalf("outside file content = %q, want %q", got, want)
	}
}

func TestWriteArtifactsAllowsSymlinkedDirectoryInsideRoot(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	realSub := filepath.Join(root, "real")
	if err := os.MkdirAll(realSub, 0o750); err != nil {
		t.Fatalf("create real subdirectory: %v", err)
	}
	linkSub := filepath.Join(root, "alias")
	if err := os.Symlink(realSub, linkSub); err != nil {
		t.Skipf("operating system refused symlink creation: %v", err)
	}

	w := artifact.NewWriter(root)
	if err := w.WriteFile(filepath.Join("alias", "model.go"), "package demo\n"); err != nil {
		t.Fatalf("WriteFile through in-root symlink error = %v", err)
	}
	got, err := os.ReadFile(filepath.Join(realSub, "model.go"))
	if err != nil {
		t.Fatalf("read written file: %v", err)
	}
	if want := "package demo\n"; string(got) != want {
		t.Fatalf("written content = %q, want %q", string(got), want)
	}
}

func TestWriteArtifactsWritesNestedFilesAndEnsureOutputDir(t *testing.T) {
	t.Parallel()

	root := filepath.Join(t.TempDir(), "nested", "out")
	w := artifact.NewWriter(root)
	if err := w.EnsureOutputDir(); err != nil {
		t.Fatalf("EnsureOutputDir() error = %v", err)
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		t.Fatalf("EnsureOutputDir() did not create directory: info=%v err=%v", info, err)
	}

	want := "from __future__ import annotations\n"
	err := w.WriteArtifacts([]artifact.Artifact{
		{Path: "python/models.py", Content: []byte(want)},
	})
	if err != nil {
		t.Fatalf("WriteArtifacts returned an error: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, "python", "models.py"))
	if err != nil {
		t.Fatalf("nested artifact file was not written: %v", err)
	}
	if string(got) != want {
		t.Fatalf("written content = %q, want %q", string(got), want)
	}
}
