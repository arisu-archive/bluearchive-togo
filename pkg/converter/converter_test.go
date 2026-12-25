package converter

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
	"github.com/arisu-archive/bluearchive-togo/pkg/generator"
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

type fakeGenerator struct {
	name           string
	artifacts      []generator.Artifact
	classExtension string
	err            error
}

func (f fakeGenerator) Name() string { return f.name }

func (f fakeGenerator) Generate(schema *types.Schema) ([]generator.Artifact, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.classExtension == "" {
		return f.artifacts, nil
	}

	artifacts := make([]generator.Artifact, 0, len(schema.Declarations))
	for _, declaration := range schema.Declarations {
		artifacts = append(artifacts, generator.Artifact{
			Path:    declaration.Name + f.classExtension,
			Content: []byte(declaration.Name),
		})
	}
	return artifacts, nil
}

func TestGenerateArtifactsPrefixesMultipleTargets(t *testing.T) {
	t.Parallel()

	c := &Converter{}
	artifacts, err := c.generateArtifacts([]generationJob{
		{
			generator: fakeGenerator{name: "go", classExtension: ".go"},
			schema:    testSchema(t, "GoClass"),
		},
		{
			generator: fakeGenerator{name: "python", classExtension: ".py"},
			schema:    testSchema(t, "PythonClass"),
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
	artifacts, err := c.generateArtifacts([]generationJob{
		{generator: fakeGenerator{name: "go", artifacts: []generator.Artifact{{Path: "A.go", Content: []byte("go")}}}, schema: testSchema(t, "A")},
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

func TestGenerateArtifactsReturnsNoArtifactsWhenGeneratorFails(t *testing.T) {
	t.Parallel()

	c := &Converter{}
	artifacts, err := c.generateArtifacts([]generationJob{
		{generator: fakeGenerator{name: "go", artifacts: []generator.Artifact{{Path: "A.go", Content: []byte("go")}}}, schema: testSchema(t, "A")},
		{generator: fakeGenerator{name: "python", err: errors.New("boom")}, schema: testSchema(t, "B")},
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
		{name: "go without module", targets: []Target{TargetGo}, wantErr: "module path is required for go output"},
		{name: "go with whitespace-only module", targets: []Target{TargetGo}, module: " \t\n", wantErr: "module path is required for go output"},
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

func TestSupportedTargetNamesComeFromTargetCatalog(t *testing.T) {
	t.Parallel()

	want := []string{"go", "python", "go-memorypack"}
	got := SupportedTargetNames()
	if len(got) != len(want) {
		t.Fatalf("SupportedTargetNames() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("SupportedTargetNames()[%d] = %q, want %q", i, got[i], want[i])
		}
		if _, err := ParseTargets([]string{got[i]}); err != nil {
			t.Errorf("ParseTargets(%q) error = %v", got[i], err)
		}
	}
}

func TestTargetModuleRequirementsComeFromTargetCatalog(t *testing.T) {
	t.Parallel()

	if !TargetRequiresModulePath(TargetGo) {
		t.Error("TargetRequiresModulePath(TargetGo) = false, want true")
	}
	if TargetRequiresModulePath(TargetPython) {
		t.Error("TargetRequiresModulePath(TargetPython) = true, want false")
	}
	if !TargetRequiresModulePath(TargetGoMemoryPack) {
		t.Error("TargetRequiresModulePath(TargetGoMemoryPack) = false, want true")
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

// A file's using directive says which type it means, whatever else ends in the same name.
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
	conv := NewConverter(
		input,
		output,
		WithModulePath("example/generated"),
		WithNamespaceFilter("MX.Model"),
		WithTargets(TargetGo, TargetPython),
	)

	if err := conv.Convert(context.Background()); err != nil {
		t.Fatalf("Convert() error = %v", err)
	}
	if source := readFixtureFile(t, filepath.Join(output, "go", "ArenaBattle.go")); !strings.Contains(source, "Summary *BattleSummary") {
		t.Errorf("go/ArenaBattle.go does not use BattleSummary:\n%s", source)
	}
	if source := readFixtureFile(t, filepath.Join(output, "go", "BattleSummary.go")); !strings.Contains(source, "Seed int64") {
		t.Errorf("go/BattleSummary.go is not the type from MX.Logic.Summary:\n%s", source)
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

func testSchema(t *testing.T, names ...string) *types.Schema {
	t.Helper()
	registry := types.NewRegistry()
	classes := make([]*types.ClassInfo, len(names))
	for i, name := range names {
		classes[i] = &types.ClassInfo{Name: name}
		if err := registry.Register(classes[i]); err != nil {
			t.Fatalf("Register(%s) error = %v", name, err)
		}
	}
	schema, err := types.BuildSchema(classes, registry)
	if err != nil {
		t.Fatalf("BuildSchema() error = %v", err)
	}
	return schema
}
