package converter

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/backend"
	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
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

type fakeBackend struct {
	name           string
	artifacts      []backend.Artifact
	classExtension string
	err            error
}

func (f fakeBackend) Name() string { return f.name }

func (f fakeBackend) Generate(classes []*types.ClassInfo, _ *types.Registry) ([]backend.Artifact, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.classExtension == "" {
		return f.artifacts, nil
	}

	artifacts := make([]backend.Artifact, 0, len(classes))
	for _, class := range classes {
		artifacts = append(artifacts, backend.Artifact{
			Path:    class.Name + f.classExtension,
			Content: []byte(class.Name),
		})
	}
	return artifacts, nil
}

func TestGenerateArtifactsPrefixesMultipleTargets(t *testing.T) {
	t.Parallel()

	c := &Converter{}
	artifacts, err := c.generateArtifacts(types.NewRegistry(), []generationJob{
		{
			backend: fakeBackend{name: "go", classExtension: ".go"},
			classes: []*types.ClassInfo{{Name: "GoClass"}},
		},
		{
			backend: fakeBackend{name: "python", classExtension: ".py"},
			classes: []*types.ClassInfo{{Name: "PythonClass"}},
		},
	})
	if err != nil {
		t.Fatalf("generate artifacts: %v", err)
	}

	want := []string{path.Join("go", "GoClass.go"), path.Join("python", "PythonClass.py")}
	if len(artifacts) != len(want) {
		t.Fatalf("artifact count = %d, want %d", len(artifacts), len(want))
	}
	for i, path := range want {
		if artifacts[i].Path != path {
			t.Errorf("artifact %d path = %q, want %q", i, artifacts[i].Path, path)
		}
	}
}

func TestGenerateArtifactsDoesNotPrefixSingleTarget(t *testing.T) {
	t.Parallel()

	c := &Converter{}
	artifacts, err := c.generateArtifacts(types.NewRegistry(), []generationJob{
		{backend: fakeBackend{name: "go", artifacts: []backend.Artifact{{Path: "A.go", Content: []byte("go")}}}},
	})
	if err != nil {
		t.Fatalf("generate artifacts: %v", err)
	}
	if len(artifacts) != 1 {
		t.Fatalf("artifact count = %d, want 1", len(artifacts))
	}
	if artifacts[0].Path != "A.go" {
		t.Errorf("artifact path = %q, want A.go", artifacts[0].Path)
	}
}

func TestGenerateArtifactsReturnsNoArtifactsWhenBackendFails(t *testing.T) {
	t.Parallel()

	c := &Converter{}
	artifacts, err := c.generateArtifacts(types.NewRegistry(), []generationJob{
		{backend: fakeBackend{name: "go", artifacts: []backend.Artifact{{Path: "A.go", Content: []byte("go")}}}},
		{backend: fakeBackend{name: "python", err: errors.New("boom")}},
	})
	if err == nil || err.Error() != "generate python artifacts: boom" {
		t.Fatalf("error = %v, want generate python artifacts: boom", err)
	}
	if artifacts != nil {
		t.Fatalf("artifacts = %#v, want nil", artifacts)
	}
}

func TestValidateInputsRequiresKnownOutputTargets(t *testing.T) {
	t.Parallel()

	input := t.TempDir()
	tests := []struct {
		name    string
		targets []Target
		module  string
		wantErr string
	}{
		{name: "no targets", targets: nil, wantErr: "at least one output target is required"},
		{name: "unknown target", targets: []Target{"ruby"}, wantErr: "unknown target \"ruby\""},
		{name: "go without module", targets: []Target{TargetGo}, wantErr: "module path is required for Go output"},
		{name: "go with whitespace-only module", targets: []Target{TargetGo}, module: " \t\n", wantErr: "module path is required for Go output"},
		{name: "python without module", targets: []Target{TargetPython}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewConverter(input, t.TempDir(), WithTargets(tt.targets...), WithModulePath(tt.module))
			err := c.validateInputs()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("validate inputs: %v", err)
				}
				return
			}
			if err == nil || err.Error() != tt.wantErr {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestConverterDefaultTargetWritesGoArtifacts(t *testing.T) {
	t.Parallel()

	input := writeCSharpFixture(t, accountCSharp)
	output := filepath.Join(t.TempDir(), "generated_go")
	conv := NewConverter(
		input,
		output,
		WithModulePath("example/generated"),
		WithNamespaceFilter("MX.NetworkProtocol"),
	)

	if err := conv.Convert(context.Background()); err != nil {
		t.Fatalf("convert default Go target: %v", err)
	}

	assertFileExists(t, filepath.Join(output, "unity_types.go"))
	assertFileExists(t, filepath.Join(output, "mx_types.go"))
	accountPath := filepath.Join(output, "AccountInfo.go")
	assertFileExists(t, accountPath)
	assertFileAbsent(t, filepath.Join(output, "models.py"))
	if source := readFixtureFile(t, accountPath); !strings.Contains(source, "UserId int64") {
		t.Fatalf("AccountInfo.go does not contain the mapped UserId field:\n%s", source)
	}
}

func TestConverterDuplicateProgrammaticTargetsPreserveSingleTargetLayout(t *testing.T) {
	t.Parallel()

	input := writeCSharpFixture(t, accountCSharp)
	output := filepath.Join(t.TempDir(), "generated_go")
	conv := NewConverter(
		input,
		output,
		WithModulePath("example/generated"),
		WithNamespaceFilter("MX.NetworkProtocol"),
		WithTargets(TargetGo, TargetGo),
	)

	if err := conv.Convert(context.Background()); err != nil {
		t.Fatalf("convert duplicate Go targets: %v", err)
	}

	assertFileExists(t, filepath.Join(output, "AccountInfo.go"))
	assertFileAbsent(t, filepath.Join(output, "go", "AccountInfo.go"))
}

func TestConverterPythonTargetWritesPackageAtOutputRoot(t *testing.T) {
	t.Parallel()

	input := writeCSharpFixture(t, accountCSharp)
	output := filepath.Join(t.TempDir(), "generated_python")
	conv := NewConverter(
		input,
		output,
		WithNamespaceFilter("MX.NetworkProtocol"),
		WithTargets(TargetPython),
	)

	if err := conv.Convert(context.Background()); err != nil {
		t.Fatalf("convert Python target: %v", err)
	}

	modelsPath := filepath.Join(output, "models.py")
	assertFileExists(t, modelsPath)
	assertFileExists(t, filepath.Join(output, "__init__.py"))
	assertFileAbsent(t, filepath.Join(output, "unity_types.go"))
	if source := readFixtureFile(t, modelsPath); !strings.Contains(source, `user_id: int = Field(alias="UserId")`) {
		t.Fatalf("models.py does not contain the mapped UserId field:\n%s", source)
	}
}

func TestConverterBothTargetsUseTargetSubdirectories(t *testing.T) {
	t.Parallel()

	input := writeCSharpFixture(t, accountCSharp)
	output := filepath.Join(t.TempDir(), "generated")
	conv := NewConverter(
		input,
		output,
		WithModulePath("example/generated"),
		WithNamespaceFilter("MX.NetworkProtocol"),
		WithTargets(TargetGo, TargetPython),
	)

	if err := conv.Convert(context.Background()); err != nil {
		t.Fatalf("convert both targets: %v", err)
	}

	goPath := filepath.Join(output, "go", "AccountInfo.go")
	pythonPath := filepath.Join(output, "python", "models.py")
	assertFileExists(t, goPath)
	assertFileExists(t, pythonPath)
	assertFileExists(t, filepath.Join(output, "python", "__init__.py"))
	assertFileAbsent(t, filepath.Join(output, "AccountInfo.go"))
	assertFileAbsent(t, filepath.Join(output, "models.py"))
	if source := readFixtureFile(t, goPath); !strings.Contains(source, "UserId int64") {
		t.Fatalf("go/AccountInfo.go does not contain the mapped UserId field:\n%s", source)
	}
	if source := readFixtureFile(t, pythonPath); !strings.Contains(source, `user_id: int = Field(alias="UserId")`) {
		t.Fatalf("python/models.py does not contain the mapped UserId field:\n%s", source)
	}
}

func TestConverterBothTargetsApplyNamespaceMappingsOnlyToGoResolution(t *testing.T) {
	t.Parallel()

	input := writeCSharpFixture(t, `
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
	conv := NewConverter(
		input,
		output,
		WithModulePath("example/generated"),
		WithNamespaceFilter("MX.Root"),
		WithNamespaceMappings(map[string]string{"MX.External": "example/external"}),
		WithTargets(TargetGo, TargetPython),
	)

	if err := conv.Convert(context.Background()); err != nil {
		t.Fatalf("convert both targets with namespace mapping: %v", err)
	}

	assertFileExists(t, filepath.Join(output, "go", "RootInfo.go"))
	assertFileAbsent(t, filepath.Join(output, "go", "ExternalInfo.go"))
	assertFileExists(t, filepath.Join(output, "python", "models.py"))
	models := readFixtureFile(t, filepath.Join(output, "python", "models.py"))
	if !strings.Contains(models, "class RootInfo(_ArchiveModel):") {
		t.Fatalf("python/models.py does not contain RootInfo:\n%s", models)
	}
	if !strings.Contains(models, "class ExternalInfo(_ArchiveModel):") {
		t.Fatalf("python/models.py does not contain mapped Go dependency ExternalInfo:\n%s", models)
	}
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

func readFixtureFile(t *testing.T, filename string) string {
	t.Helper()
	content, err := os.ReadFile(filename)
	if err != nil {
		t.Fatalf("read %s: %v", filename, err)
	}
	return string(content)
}
