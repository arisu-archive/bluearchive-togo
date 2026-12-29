package main_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

type binaryResult struct {
	stdout string
	stderr string
}

func buildTestBinary(t *testing.T, version string) string {
	t.Helper()
	binName := "ba-togo"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(t.TempDir(), binName)
	ldflags := "-s -w -X main.Version=" + version
	cmd := exec.CommandContext(t.Context(), "go", "build", "-ldflags", ldflags, "-o", binPath, ".")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build cmd/ba-togo failed: %v\n%s", err, output)
	}
	return binPath
}

func runBinary(t *testing.T, binPath string, args ...string) (binaryResult, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), binPath, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return binaryResult{stdout: stdout.String(), stderr: stderr.String()}, err
}

func TestBuiltBinaryVersionHelpAndGoldenOutputs(t *testing.T) {
	t.Parallel()

	binPath := buildTestBinary(t, "9.8.7-test")

	t.Run("version ldflags injection", func(t *testing.T) {
		t.Parallel()
		assertBuiltBinaryVersion(t, binPath)
	})
	t.Run("go and python golden match baseline 1a9dd32", func(t *testing.T) {
		t.Parallel()
		assertBuiltBinaryGoPythonGolden(t, binPath)
	})
	t.Run("go-memorypack golden match baseline 1a9dd32", func(t *testing.T) {
		t.Parallel()
		assertBuiltBinaryMemoryPackGolden(t, binPath)
	})
	t.Run("invalid flags exit 1 with zero files written", func(t *testing.T) {
		t.Parallel()
		assertBuiltBinaryInvalidFlags(t, binPath)
	})
}

func assertBuiltBinaryVersion(t *testing.T, binPath string) {
	t.Helper()
	res, err := runBinary(t, binPath, "--version")
	if err != nil {
		t.Fatalf("--version failed: %v, stderr=%q", err, res.stderr)
	}
	if got, want := strings.TrimSpace(res.stdout), "ba-togo version 9.8.7-test"; got != want {
		t.Errorf("--version stdout = %q, want %q", got, want)
	}
	if res.stderr != "" {
		t.Errorf("--version stderr = %q, want empty", res.stderr)
	}
}

func stageFixtureDir(t *testing.T, fixtureFile, destName string) string {
	t.Helper()
	inputDir := filepath.Join(t.TempDir(), "input")
	if err := os.MkdirAll(inputDir, 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", inputDir, err)
	}
	content, err := os.ReadFile(filepath.Join("testdata", fixtureFile))
	if err != nil {
		t.Fatalf("read fixture %s: %v", fixtureFile, err)
	}
	if err := os.WriteFile(filepath.Join(inputDir, destName), content, 0o600); err != nil {
		t.Fatalf("write staged fixture %s: %v", destName, err)
	}
	return inputDir
}

func assertBuiltBinaryGoPythonGolden(t *testing.T, binPath string) {
	t.Helper()
	inputDir := stageFixtureDir(t, "account_model.cs", "Account.cs")
	outDir := filepath.Join(t.TempDir(), "go_python")
	res, err := runBinary(
		t,
		binPath,
		"-j",
		"-v",
		"convert",
		"-i", inputDir,
		"-o", outDir,
		"-n", "MX.NetworkProtocol",
		"-m", "example.com/models",
		"--target", "go,python",
	)
	if err != nil {
		t.Fatalf("convert go,python failed: %v\nstderr:\n%s", err, res.stderr)
	}
	if res.stdout != "" {
		t.Errorf("convert stdout = %q, want empty", res.stdout)
	}
	assertJSONLinesWithDebug(t, res.stderr)
	assertMatchesGoldenSet(t, outDir, "gp--")
}

func assertBuiltBinaryMemoryPackGolden(t *testing.T, binPath string) {
	t.Helper()
	inputDir := stageFixtureDir(t, "battle_dao.cs", "BattleDAO.cs")
	outDir := filepath.Join(t.TempDir(), "memorypack")
	res, err := runBinary(
		t,
		binPath,
		"convert",
		"-i", inputDir,
		"-o", outDir,
		"--roots", "MX.GameData.DAO.Battle.SampleEffectDAO",
		"-m", "example.com/dao",
		"--target", "go-memorypack",
	)
	if err != nil {
		t.Fatalf("convert go-memorypack failed: %v\nstderr:\n%s", err, res.stderr)
	}
	if res.stdout != "" {
		t.Errorf("convert stdout = %q, want empty", res.stdout)
	}
	assertMatchesGoldenSet(t, outDir, "mp--")
}

func assertBuiltBinaryInvalidFlags(t *testing.T, binPath string) {
	t.Helper()
	outDir := filepath.Join(t.TempDir(), "bad_out")
	res, err := runBinary(t, binPath, "convert", "--unknown-flag", "-o", outDir)
	if err == nil {
		t.Fatalf("expected non-zero exit code for invalid flag, got nil (stdout=%q stderr=%q)", res.stdout, res.stderr)
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
		t.Fatalf("expected exit code 1, got %v", err)
	}
	if res.stdout != "" {
		t.Errorf("failed command wrote to stdout: %q", res.stdout)
	}
	if !strings.Contains(res.stderr, "unknown flag") {
		t.Errorf("stderr = %q, want unknown flag message", res.stderr)
	}
	if _, statErr := os.Stat(outDir); !os.IsNotExist(statErr) {
		t.Errorf("failed command unexpectedly created %s", outDir)
	}
}

func assertJSONLinesWithDebug(t *testing.T, stderr string) {
	t.Helper()
	trimmed := strings.TrimSpace(stderr)
	if trimmed == "" {
		t.Fatal("expected JSON log lines on stderr, got empty")
	}
	sawDebug := false
	for i, line := range strings.Split(trimmed, "\n") {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("stderr line %d is not valid JSON (%v): %q", i+1, err, line)
		}
		if entry["level"] == "debug" {
			sawDebug = true
		}
	}
	if !sawDebug {
		t.Errorf("expected debug log entries when -v is set:\n%s", stderr)
	}
}

func assertMatchesGoldenSet(t *testing.T, actualDir, goldenPrefix string) {
	t.Helper()

	actualFiles := collectRelativeFiles(t, actualDir)
	goldenFiles := collectGoldenFiles(t, "testdata", goldenPrefix)
	if !slices.Equal(actualFiles, goldenFiles) {
		t.Fatalf("generated file list mismatch:\ngot:  %v\nwant: %v", actualFiles, goldenFiles)
	}

	for _, rel := range goldenFiles {
		gotBytes, err := os.ReadFile(filepath.Join(actualDir, rel))
		if err != nil {
			t.Fatalf("read generated %s: %v", rel, err)
		}
		goldenName := goldenPrefix + strings.ReplaceAll(rel, "/", "--") + ".golden"
		wantBytes, err := os.ReadFile(filepath.Join("testdata", goldenName))
		if err != nil {
			t.Fatalf("read golden %s: %v", goldenName, err)
		}
		if !bytes.Equal(gotBytes, wantBytes) {
			t.Errorf("file %s differs from 1a9dd32 baseline golden:\n--- got ---\n%s\n--- want ---\n%s", rel, gotBytes, wantBytes)
		}
	}
}

func collectGoldenFiles(t *testing.T, dir, prefix string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir %s: %v", dir, err)
	}
	var files []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".golden") {
			continue
		}
		trimmed := strings.TrimSuffix(strings.TrimPrefix(name, prefix), ".golden")
		files = append(files, strings.ReplaceAll(trimmed, "--", "/"))
	}
	slices.Sort(files)
	return files
}

func collectRelativeFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	slices.Sort(files)
	return files
}
