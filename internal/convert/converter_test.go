package convert_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"

	"github.com/arisu-archive/bluearchive-togo/internal/convert"
)

const accountCSharp = `
namespace MX.NetworkProtocol
{
	public enum Mode { None = 0, Active = 1 }
	public class AccountInfo
	{
		public long UserId { get; set; }
		public string Nickname { get; set; }
		public Mode Mode { get; set; }
	}
}`

func discardLogger() *logrus.Logger {
	logger := logrus.New()
	logger.SetOutput(io.Discard)
	return logger
}

func TestTargetCatalogMetadata(t *testing.T) {
	t.Parallel()

	want := []string{"go", "python", "go-memorypack"}
	got := convert.SupportedTargetNames()
	if len(got) != len(want) {
		t.Fatalf("SupportedTargetNames() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("SupportedTargetNames()[%d] = %q, want %q", i, got[i], want[i])
		}
		if _, err := convert.ParseTargets([]string{got[i]}); err != nil {
			t.Errorf("ParseTargets(%q) error = %v", got[i], err)
		}
	}
	if !convert.TargetRequiresModulePath(convert.TargetGo) {
		t.Error("TargetRequiresModulePath(TargetGo) = false, want true")
	}
	if convert.TargetRequiresModulePath(convert.TargetPython) {
		t.Error("TargetRequiresModulePath(TargetPython) = true, want false")
	}
	if !convert.TargetRequiresModulePath(convert.TargetGoMemoryPack) {
		t.Error("TargetRequiresModulePath(TargetGoMemoryPack) = false, want true")
	}
}

func TestValidateInputsRequiresKnownTargets(t *testing.T) {
	t.Parallel()

	input := writeCSharpFixture(t, accountCSharp)
	tests := []struct {
		name    string
		targets []convert.Target
		module  string
		wantErr string
	}{
		{name: "no targets", targets: nil, wantErr: "at least one output target is required"},
		{name: "unknown target", targets: []convert.Target{"ruby"}, wantErr: `unknown target "ruby"`},
		{name: "go without module", targets: []convert.Target{convert.TargetGo}, wantErr: "module path is required for go output"},
		{name: "go with whitespace-only module", targets: []convert.Target{convert.TargetGo}, module: " \t\n", wantErr: "module path is required for go output"},
		{name: "python without module", targets: []convert.Target{convert.TargetPython}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			outDir := filepath.Join(t.TempDir(), "out")
			conv := convert.New(
				input,
				outDir,
				convert.WithLogger(discardLogger()),
				convert.WithTargets(tt.targets...),
				convert.WithModulePath(tt.module),
				convert.WithNamespaceFilter("MX.NetworkProtocol"),
			)
			err := conv.Convert(t.Context())
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Convert() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Convert() error = %v, want substring %q", err, tt.wantErr)
			}
			assertDirEmptyOrAbsent(t, outDir)
		})
	}
}

func TestConverterDefaultAndDuplicateTargetsWriteGoArtifacts(t *testing.T) {
	t.Parallel()

	t.Run("default target writes go at output root", func(t *testing.T) {
		t.Parallel()
		input := writeCSharpFixture(t, accountCSharp)
		output := filepath.Join(t.TempDir(), "generated_go")
		conv := convert.New(
			input,
			output,
			convert.WithLogger(discardLogger()),
			convert.WithModulePath("example/generated"),
			convert.WithNamespaceFilter("MX.NetworkProtocol"),
		)
		if err := conv.Convert(t.Context()); err != nil {
			t.Fatalf("convert default Go target: %v", err)
		}
		assertFileExists(t, filepath.Join(output, "unity_types.go"))
		assertFileExists(t, filepath.Join(output, "mx_types.go"))
		accountPath := filepath.Join(output, "AccountInfo.go")
		assertFileExists(t, accountPath)
		assertFileAbsent(t, filepath.Join(output, "models.py"))
		if source := readFixtureFile(t, accountPath); !strings.Contains(source, "UserId int64") {
			t.Fatalf("AccountInfo.go does not contain UserId:\n%s", source)
		}
	})

	t.Run("duplicate programmatic targets preserve single target layout", func(t *testing.T) {
		t.Parallel()
		input := writeCSharpFixture(t, accountCSharp)
		output := filepath.Join(t.TempDir(), "generated_go")
		conv := convert.New(
			input,
			output,
			convert.WithLogger(discardLogger()),
			convert.WithModulePath("example/generated"),
			convert.WithNamespaceFilter("MX.NetworkProtocol"),
			convert.WithTargets(convert.TargetGo, convert.TargetGo),
		)
		if err := conv.Convert(t.Context()); err != nil {
			t.Fatalf("convert duplicate Go targets: %v", err)
		}
		assertFileExists(t, filepath.Join(output, "AccountInfo.go"))
		assertFileAbsent(t, filepath.Join(output, "go", "AccountInfo.go"))
	})
}

func TestConverterPythonAndBothTargetsLayout(t *testing.T) {
	t.Parallel()

	t.Run("python target writes at output root", func(t *testing.T) {
		t.Parallel()
		input := writeCSharpFixture(t, accountCSharp)
		output := filepath.Join(t.TempDir(), "generated_python")
		conv := convert.New(
			input,
			output,
			convert.WithLogger(discardLogger()),
			convert.WithNamespaceFilter("MX.NetworkProtocol"),
			convert.WithTargets(convert.TargetPython),
		)
		if err := conv.Convert(t.Context()); err != nil {
			t.Fatalf("convert Python target: %v", err)
		}
		modelsPath := filepath.Join(output, "models.py")
		assertFileExists(t, modelsPath)
		assertFileExists(t, filepath.Join(output, "__init__.py"))
		assertFileAbsent(t, filepath.Join(output, "unity_types.go"))
		if source := readFixtureFile(t, modelsPath); !strings.Contains(source, `user_id: int = Field(alias="UserId")`) {
			t.Fatalf("models.py does not contain UserId:\n%s", source)
		}
	})

	t.Run("both targets use subdirectories", func(t *testing.T) {
		t.Parallel()
		input := writeCSharpFixture(t, accountCSharp)
		output := filepath.Join(t.TempDir(), "generated")
		conv := convert.New(
			input,
			output,
			convert.WithLogger(discardLogger()),
			convert.WithModulePath("example/generated"),
			convert.WithNamespaceFilter("MX.NetworkProtocol"),
			convert.WithTargets(convert.TargetGo, convert.TargetPython),
		)
		if err := conv.Convert(t.Context()); err != nil {
			t.Fatalf("convert both targets: %v", err)
		}
		assertFileExists(t, filepath.Join(output, "go", "AccountInfo.go"))
		assertFileExists(t, filepath.Join(output, "python", "models.py"))
		assertFileExists(t, filepath.Join(output, "python", "__init__.py"))
		assertFileAbsent(t, filepath.Join(output, "AccountInfo.go"))
		assertFileAbsent(t, filepath.Join(output, "models.py"))
	})
}

func TestConverterNamespaceMappingsApplyOnlyToGoResolution(t *testing.T) {
	t.Parallel()

	input := writeCSharpFixture(t, `
using MX.External;

namespace MX.Root
{
	public class RootInfo
	{
		public ExternalInfo External { get; set; }
	}
}
namespace MX.External
{
	public class ExternalInfo
	{
		public int Value { get; set; }
	}
}`)
	output := filepath.Join(t.TempDir(), "generated")
	conv := convert.New(
		input,
		output,
		convert.WithLogger(discardLogger()),
		convert.WithModulePath("example/generated"),
		convert.WithNamespaceFilter("MX.Root"),
		convert.WithNamespaceMappings(map[string]string{"MX.External": "example/external"}),
		convert.WithTargets(convert.TargetGo, convert.TargetPython),
	)
	if err := conv.Convert(t.Context()); err != nil {
		t.Fatalf("convert with namespace mapping: %v", err)
	}
	assertFileExists(t, filepath.Join(output, "go", "RootInfo.go"))
	assertFileAbsent(t, filepath.Join(output, "go", "ExternalInfo.go"))
	models := readFixtureFile(t, filepath.Join(output, "python", "models.py"))
	if !strings.Contains(models, "class RootInfo(_ArchiveModel):") || !strings.Contains(models, "class ExternalInfo(_ArchiveModel):") {
		t.Fatalf("python/models.py missing RootInfo or ExternalInfo:\n%s", models)
	}
}

func TestConverterResolvesTypeThroughUsingDirective(t *testing.T) {
	t.Parallel()

	input := writeCSharpFixture(t, `
using MX.Logic.Summary;

public class UIPopup_BattleSummary
{
	public int Panel { get; set; }
}
namespace MX.Logic.Summary
{
	public class BattleSummary
	{
		public long Seed { get; set; }
	}
}
namespace MX.Model
{
	public class ArenaBattle
	{
		public BattleSummary Summary { get; set; }
	}
}`)
	output := filepath.Join(t.TempDir(), "generated")
	conv := convert.New(
		input,
		output,
		convert.WithLogger(discardLogger()),
		convert.WithModulePath("example/generated"),
		convert.WithNamespaceFilter("MX.Model"),
		convert.WithTargets(convert.TargetGo, convert.TargetPython),
	)
	if err := conv.Convert(t.Context()); err != nil {
		t.Fatalf("Convert() error = %v", err)
	}
	if source := readFixtureFile(t, filepath.Join(output, "go", "ArenaBattle.go")); !strings.Contains(source, "Summary *BattleSummary") {
		t.Errorf("go/ArenaBattle.go does not use BattleSummary:\n%s", source)
	}
	if source := readFixtureFile(t, filepath.Join(output, "go", "BattleSummary.go")); !strings.Contains(source, "Seed int64") {
		t.Errorf("go/BattleSummary.go is not the type from MX.Logic.Summary:\n%s", source)
	}
}

func TestConverterCanceledContextReturnsErrorAndWritesNoFiles(t *testing.T) {
	t.Parallel()

	inputDir := t.TempDir()
	for _, name := range []string{"First.cs", "Second.cs"} {
		if err := os.WriteFile(filepath.Join(inputDir, name), []byte(accountCSharp), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	outputDir := filepath.Join(t.TempDir(), "canceled_out")

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	conv := convert.New(
		inputDir,
		outputDir,
		convert.WithLogger(discardLogger()),
		convert.WithModulePath("example/generated"),
		convert.WithNamespaceFilter("MX.NetworkProtocol"),
		convert.WithTargets(convert.TargetGo, convert.TargetPython),
	)
	err := conv.Convert(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Convert(canceled) error = %v, want context.Canceled", err)
	}
	assertDirEmptyOrAbsent(t, outputDir)
}

func TestConverterFailureDuringMultiTargetGenerationWritesNoFiles(t *testing.T) {
	t.Parallel()

	// Python target rejects class named "None" (reserved Python keyword),
	// while Go target succeeds — multi-target failure must write zero files.
	input := writeCSharpFixture(t, `
namespace MX.NetworkProtocol
{
	public class None
	{
		public int Value { get; set; }
	}
}`)
	outputDir := filepath.Join(t.TempDir(), "failed_out")
	conv := convert.New(
		input,
		outputDir,
		convert.WithLogger(discardLogger()),
		convert.WithModulePath("example/generated"),
		convert.WithNamespaceFilter("MX.NetworkProtocol"),
		convert.WithTargets(convert.TargetGo, convert.TargetPython),
	)
	err := conv.Convert(t.Context())
	if err == nil || !strings.Contains(err.Error(), "generate python artifacts") {
		t.Fatalf("Convert() error = %v, want generate python artifacts error", err)
	}
	assertDirEmptyOrAbsent(t, outputDir)
}

func writeCSharpFixture(t *testing.T, source string) string {
	t.Helper()
	filename := filepath.Join(t.TempDir(), "Models.cs")
	if err := os.WriteFile(filename, []byte(source), 0o600); err != nil {
		t.Fatalf("write C# fixture: %v", err)
	}
	return filename
}

func assertFileExists(t *testing.T, filename string) {
	t.Helper()
	if _, err := os.Stat(filename); err != nil {
		t.Fatalf("expected file %s: %v", filename, err)
	}
}

func assertFileAbsent(t *testing.T, filename string) {
	t.Helper()
	if _, err := os.Stat(filename); !os.IsNotExist(err) {
		t.Fatalf("expected no file %s, stat error = %v", filename, err)
	}
}

func assertDirEmptyOrAbsent(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		t.Fatalf("ReadDir(%s) error = %v", dir, err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected zero files written in %s, found %d entries", dir, len(entries))
	}
}

func readFixtureFile(t *testing.T, filename string) string {
	t.Helper()
	content, err := os.ReadFile(filename)
	if err != nil {
		t.Fatalf("read %s: %v", filename, err)
	}
	return string(content)
}
