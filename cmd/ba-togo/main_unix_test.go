//go:build !windows

package main_test

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestBuiltBinarySignalCancellation(t *testing.T) {
	t.Parallel()

	binPath := buildTestBinary(t, "9.8.7-test")
	inputDir := createSignalFixtureDir(t, 500)

	signals := []struct {
		name string
		sig  os.Signal
	}{
		{name: "SIGINT", sig: syscall.SIGINT},
		{name: "SIGTERM", sig: syscall.SIGTERM},
	}

	for _, tc := range signals {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assertSignalCancelsConversion(t, binPath, inputDir, tc.sig)
		})
	}
}

func createSignalFixtureDir(t *testing.T, fileCount int) string {
	t.Helper()
	inputDir := filepath.Join(t.TempDir(), "many_models")
	if err := os.MkdirAll(inputDir, 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", inputDir, err)
	}

	var body strings.Builder
	for i := range fileCount {
		body.Reset()
		fmt.Fprintf(&body, "namespace MX.SignalTest\n{\n\tpublic class SignalModel%04d\n\t{\n", i)
		for prop := range 40 {
			fmt.Fprintf(&body, "\t\tpublic long Field%02d { get; set; }\n", prop)
		}
		body.WriteString("\t}\n}\n")

		filePath := filepath.Join(inputDir, fmt.Sprintf("SignalModel%04d.cs", i))
		if err := os.WriteFile(filePath, []byte(body.String()), 0o600); err != nil {
			t.Fatalf("write %s: %v", filePath, err)
		}
	}
	return inputDir
}

func assertSignalCancelsConversion(t *testing.T, binPath, inputDir string, sig os.Signal) {
	t.Helper()
	outDir := filepath.Join(t.TempDir(), "out")
	cmd := exec.CommandContext(
		t.Context(),
		binPath,
		"-v",
		"convert",
		"-i", inputDir,
		"-o", outDir,
		"-n", "MX.SignalTest",
		"-m", "example.com/signaltest",
		"--target", "go",
	)

	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		t.Fatalf("StderrPipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start %s: %v", binPath, err)
	}

	stderrText, signaled, streamErr := streamStderrAndInterrupt(cmd, stderrPipe, sig)
	waitErr := cmd.Wait()
	if streamErr != nil {
		t.Fatalf("interrupt conversion: %v (waitErr=%v)\nstderr:\n%s", streamErr, waitErr, stderrText)
	}
	if !signaled {
		t.Fatalf("never observed verbose parsing log line before exit (waitErr=%v)\nstderr:\n%s", waitErr, stderrText)
	}

	var exitErr *exec.ExitError
	if !errors.As(waitErr, &exitErr) || exitErr.ExitCode() != 1 {
		t.Fatalf("Wait() = %v, want *exec.ExitError with exit code 1\nstderr:\n%s", waitErr, stderrText)
	}
	if stdout.Len() != 0 {
		t.Errorf("signaled conversion wrote to stdout: %q", stdout.String())
	}
	if !strings.Contains(stderrText, "context canceled") {
		t.Errorf("stderr missing %q:\n%s", "context canceled", stderrText)
	}
	if _, statErr := os.Stat(outDir); !os.IsNotExist(statErr) {
		t.Errorf("signaled conversion unexpectedly created %s (statErr=%v)", outDir, statErr)
	}
}

func streamStderrAndInterrupt(
	cmd *exec.Cmd,
	stderrPipe io.Reader,
	sig os.Signal,
) (string, bool, error) {
	var stderrBuf strings.Builder
	scanner := bufio.NewScanner(stderrPipe)
	signaled := false
	var signalErr error

	for scanner.Scan() {
		line := scanner.Text()
		stderrBuf.WriteString(line)
		stderrBuf.WriteByte('\n')
		if !signaled && strings.Contains(line, "Parsing file:") {
			if err := cmd.Process.Signal(sig); err != nil {
				signalErr = fmt.Errorf("signal %v: %w", sig, err)
			}
			signaled = true
		}
	}
	if signalErr != nil {
		return stderrBuf.String(), signaled, signalErr
	}
	if err := scanner.Err(); err != nil {
		return stderrBuf.String(), signaled, fmt.Errorf("scan stderr: %w", err)
	}
	return stderrBuf.String(), signaled, nil
}
