package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/arisu-archive/bluearchive-togo/internal/cli"
)

type convertFlagCase struct {
	name    string
	args    func(inputFile, outDir string) []string
	wantErr string
}

const sampleCS = `
namespace MX.NetworkProtocol
{
	public enum Mode { None = 0, Active = 1 }
	public class AccountInfo
	{
		public long UserId { get; set; }
		public Mode Mode { get; set; }
	}
}
`

var convertFlagCases = []convertFlagCase{
	{
		name: "requires module for default go target",
		args: func(in, out string) []string {
			return []string{"convert", "-i", in, "-o", out, "-n", "MX.NetworkProtocol"}
		},
		wantErr: "--module is required when target go is selected",
	},
	{
		name: "requires module for go-memorypack",
		args: func(in, out string) []string {
			return []string{"convert", "-i", in, "-o", out, "--target", "go-memorypack", "--roots", "MX.NetworkProtocol.AccountInfo"}
		},
		wantErr: "--module is required when target go-memorypack is selected",
	},
	{
		name: "requires namespace when roots not set",
		args: func(in, out string) []string {
			return []string{"convert", "-i", in, "-o", out, "-m", "example.com/models"}
		},
		wantErr: "--namespace is required when --roots is not set",
	},
	{
		name: "rejects empty root in csv",
		args: func(in, out string) []string {
			return []string{"convert", "-i", in, "-o", out, "-m", "example.com/models", "--roots", "MX.Root,"}
		},
		wantErr: "invalid empty root type in --roots",
	},
	{
		name: "rejects unknown target",
		args: func(in, out string) []string {
			return []string{"convert", "-i", in, "-o", out, "-n", "MX.NetworkProtocol", "--target", "ruby"}
		},
		wantErr: `unknown target "ruby"`,
	},
	{
		name: "rejects empty target in csv",
		args: func(in, out string) []string {
			return []string{"convert", "-i", in, "-o", out, "-n", "MX.NetworkProtocol", "-m", "example.com/models", "--target", "go,"}
		},
		wantErr: `unknown target ""`,
	},
	{
		name: "rejects invalid namespace mapping",
		args: func(in, out string) []string {
			return []string{"convert", "-i", in, "-o", out, "-n", "MX.NetworkProtocol", "-m", "example.com/models", "--map", "NoEqualsSign"}
		},
		wantErr: "invalid namespace mapping format",
	},
	{
		name:    "rejects unknown flag",
		args:    func(_, out string) []string { return []string{"convert", "--does-not-exist", "-o", out} },
		wantErr: "unknown flag",
	},
}

func TestRootHelpAndVersionUseBaTogoName(t *testing.T) {
	t.Parallel()

	t.Run("help", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := cli.Execute(t.Context(), "1.2.3", cli.IOStreams{
			In:  strings.NewReader(""),
			Out: &stdout,
			Err: &stderr,
		}, []string{"--help"})
		if code != 0 {
			t.Fatalf("Execute(--help) exit code = %d, stderr = %s", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "ba-togo [command]") {
			t.Errorf("root help missing ba-togo usage:\n%s", stdout.String())
		}
		if strings.Contains(stdout.String(), "todo <command>") {
			t.Errorf("root help still contains legacy typo:\n%s", stdout.String())
		}
	})

	t.Run("version", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := cli.Execute(t.Context(), "2.3.4", cli.IOStreams{
			In:  strings.NewReader(""),
			Out: &stdout,
			Err: &stderr,
		}, []string{"--version"})
		if code != 0 {
			t.Fatalf("Execute(--version) exit code = %d, stderr = %s", code, stderr.String())
		}
		if got, want := strings.TrimSpace(stdout.String()), "ba-togo version 2.3.4"; got != want {
			t.Errorf("--version stdout = %q, want %q", got, want)
		}
		if stderr.Len() != 0 {
			t.Errorf("--version wrote to stderr: %q", stderr.String())
		}
	})

	t.Run("convert help", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := cli.Execute(t.Context(), "1.0.0", cli.IOStreams{
			In:  strings.NewReader(""),
			Out: &stdout,
			Err: &stderr,
		}, []string{"convert", "--help"})
		if code != 0 {
			t.Fatalf("Execute(convert --help) exit code = %d, stderr = %s", code, stderr.String())
		}
		for _, fragment := range []string{
			"Convert decompiled C# models into Go and Python source code",
			"Go module base path (required when target go or go-memorypack is selected)",
			"Output target: go, python, go-memorypack",
			"--roots",
			"required unless --roots is set",
		} {
			if !strings.Contains(stdout.String(), fragment) {
				t.Errorf("convert help missing %q:\n%s", fragment, stdout.String())
			}
		}
	})
}

func TestConvertFlagValidationAndZeroWritesOnFailure(t *testing.T) {
	t.Parallel()

	inputFile := filepath.Join(t.TempDir(), "Sample.cs")
	if err := os.WriteFile(inputFile, []byte(sampleCS), 0o600); err != nil {
		t.Fatalf("write sample: %v", err)
	}

	for _, tt := range convertFlagCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			outDir := filepath.Join(t.TempDir(), "out")
			root := cli.NewRootCommand("1.0.0")
			var stdout, stderr bytes.Buffer
			root.SetIn(strings.NewReader(""))
			root.SetOut(&stdout)
			root.SetErr(&stderr)
			root.SetArgs(tt.args(inputFile, outDir))

			err := root.ExecuteContext(t.Context())
			if err == nil {
				t.Fatalf("ExecuteContext() error = nil, want %q", tt.wantErr)
			}
			if stdout.Len() != 0 {
				t.Errorf("failed command wrote to stdout: %q", stdout.String())
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %q, want substring %q", err.Error(), tt.wantErr)
			}
			entries, readErr := os.ReadDir(outDir)
			if readErr == nil && len(entries) > 0 {
				t.Errorf("failed command wrote %d files to %s", len(entries), outDir)
			}
		})
	}
}

func TestLoggingFlagsJSONAndVerboseOnStderrOnly(t *testing.T) {
	t.Parallel()

	inputFile := filepath.Join(t.TempDir(), "Sample.cs")
	if err := os.WriteFile(inputFile, []byte(sampleCS), 0o600); err != nil {
		t.Fatalf("write sample: %v", err)
	}
	outDir := filepath.Join(t.TempDir(), "models")

	var stdout, stderr bytes.Buffer
	code := cli.Execute(t.Context(), "1.0.0", cli.IOStreams{
		In:  strings.NewReader(""),
		Out: &stdout,
		Err: &stderr,
	}, []string{"-j", "-v", "convert", "-i", inputFile, "-o", outDir, "-n", "MX.NetworkProtocol", "--target", "python"})
	if code != 0 {
		t.Fatalf("Execute(-j -v convert) exit code = %d, stderr:\n%s", code, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("convert wrote unexpectedly to stdout: %q", stdout.String())
	}

	lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
	if len(lines) == 0 {
		t.Fatal("expected JSON log lines on stderr, got none")
	}
	sawDebug := false
	for i, line := range lines {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("stderr line %d is not valid JSON (%v): %q", i+1, err, line)
		}
		if record["level"] == "debug" {
			sawDebug = true
		}
	}
	if !sawDebug {
		t.Errorf("expected at least one debug log record with -v:\n%s", stderr.String())
	}
}

func TestBaselineExitCodesAndJSONErrors(t *testing.T) {
	t.Parallel()

	inputFile := filepath.Join(t.TempDir(), "Sample.cs")
	if err := os.WriteFile(inputFile, []byte(sampleCS), 0o600); err != nil {
		t.Fatalf("write sample: %v", err)
	}

	t.Run("unknown root subcommand with -j prints help and exits 0", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := cli.Execute(t.Context(), "1.0.0", cli.IOStreams{
			In:  strings.NewReader(""),
			Out: &stdout,
			Err: &stderr,
		}, []string{"-j", "conver"})
		if code != 0 {
			t.Fatalf("Execute(-j conver) exit code = %d, want 0 (stderr=%q)", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "ba-togo [command]") {
			t.Errorf("Execute(-j conver) stdout missing root help:\n%s", stdout.String())
		}
		if stderr.Len() != 0 {
			t.Errorf("Execute(-j conver) wrote unexpectedly to stderr: %q", stderr.String())
		}
	})

	t.Run("convert accepts extra positional argument like baseline", func(t *testing.T) {
		t.Parallel()
		outDir := filepath.Join(t.TempDir(), "extra_out")
		var stdout, stderr bytes.Buffer
		code := cli.Execute(t.Context(), "1.0.0", cli.IOStreams{
			In:  strings.NewReader(""),
			Out: &stdout,
			Err: &stderr,
		}, []string{"convert", "-i", inputFile, "-o", outDir, "-n", "MX.NetworkProtocol", "--target", "python", "extra"})
		if code != 0 {
			t.Fatalf("Execute(convert ... extra) exit code = %d, want 0 (stderr=%s)", code, stderr.String())
		}
		if stdout.Len() != 0 {
			t.Errorf("Execute(convert ... extra) wrote to stdout: %q", stdout.String())
		}
	})

	t.Run("invalid flag with -j exits 1 with valid JSON stderr and empty stdout", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := cli.Execute(t.Context(), "1.0.0", cli.IOStreams{
			In:  strings.NewReader(""),
			Out: &stdout,
			Err: &stderr,
		}, []string{"-j", "convert", "--unknown-flag"})
		if code != 1 {
			t.Fatalf("Execute(-j convert --unknown-flag) exit code = %d, want 1", code)
		}
		if stdout.Len() != 0 {
			t.Errorf("Execute(-j convert --unknown-flag) wrote to stdout: %q", stdout.String())
		}
		assertValidJSONStderrWithError(t, stderr.String(), "unknown flag")
	})
}

func assertValidJSONStderrWithError(t *testing.T, stderr, wantErrSubstr string) {
	t.Helper()
	trimmed := strings.TrimSpace(stderr)
	if trimmed == "" {
		t.Fatal("expected JSON log output on stderr, got empty")
	}
	sawMatch := false
	for i, line := range strings.Split(trimmed, "\n") {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("stderr line %d is not valid JSON (%v): %q", i+1, err, line)
		}
		if errText, ok := record["error"].(string); ok && strings.Contains(errText, wantErrSubstr) {
			sawMatch = true
		}
	}
	if !sawMatch {
		t.Errorf("stderr JSON records missing error %q:\n%s", wantErrSubstr, stderr)
	}
}

func TestPanicGuardReturnsCommandNameErrorAndWritesStackToStderr(t *testing.T) {
	t.Parallel()

	root := cli.NewRootCommand("1.0.0")
	root.AddCommand(&cobra.Command{
		Use:  "explode",
		Args: cobra.NoArgs,
		RunE: cli.RunE("explode", func(*cobra.Command, []string) error {
			panic("unexpected crash")
		}),
	})

	var stdout, stderr bytes.Buffer
	root.SetIn(strings.NewReader(""))
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetArgs([]string{"explode"})

	err := root.ExecuteContext(t.Context())
	if err == nil {
		t.Fatal("ExecuteContext(explode) error = nil, want panic error")
	}
	if !strings.Contains(err.Error(), "explode failed") || !strings.Contains(err.Error(), "unexpected crash") {
		t.Errorf("panic error = %q, want command name and panic message", err.Error())
	}
	if stdout.Len() != 0 {
		t.Errorf("panic guard wrote to stdout: %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "panic: unexpected crash") {
		t.Errorf("stderr missing panic stack trace:\n%s", stderr.String())
	}
}

func TestCanceledContextReturnsCanceledAndWritesZeroFiles(t *testing.T) {
	t.Parallel()

	inputFile := filepath.Join(t.TempDir(), "Sample.cs")
	if err := os.WriteFile(inputFile, []byte(sampleCS), 0o600); err != nil {
		t.Fatalf("write sample: %v", err)
	}
	outDir := filepath.Join(t.TempDir(), "canceled_out")

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	root := cli.NewRootCommand("1.0.0")
	var stdout, stderr bytes.Buffer
	root.SetIn(strings.NewReader(""))
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetArgs([]string{"convert", "-i", inputFile, "-o", outDir, "-n", "MX.NetworkProtocol", "--target", "python"})

	err := root.ExecuteContext(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("ExecuteContext(canceled) error = %v, want context.Canceled", err)
	}
	if _, statErr := os.Stat(outDir); !os.IsNotExist(statErr) {
		t.Fatalf("canceled convert should not create output directory %s, statErr = %v", outDir, statErr)
	}
}
