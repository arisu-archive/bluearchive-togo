//go:build integration

package python_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
)

type pythonEnv struct {
	executable      string
	pythonVersion   string
	pydanticVersion string
}

type runtimeScenario struct {
	name    string
	classes func() []*csharp.ClassInfo
	file    string
}

var runtimeScenarios = []runtimeScenario{
	{
		name: "string enum",
		classes: func() []*csharp.ClassInfo {
			return []*csharp.ClassInfo{
				{Name: "DisplayMode", IsEnum: true, JsonConverter: "StringEnumConverter", EnumValues: []csharp.EnumValue{{Name: "None"}, {Name: "Active"}}},
				{Name: "EnumHolder", Fields: []csharp.FieldInfo{{Name: "Mode", Type: "DisplayMode", Modifiers: []string{"public"}}}},
			}
		},
		file: "scenario_string_enum.py",
	},
	{
		name: "kill log keyed map",
		classes: func() []*csharp.ClassInfo {
			return []*csharp.ClassInfo{
				{Name: "EntityId", Fields: []csharp.FieldInfo{{Name: "UniqueId", Type: "long", Modifiers: []string{"public"}}}},
				{Name: "KillLog", Fields: []csharp.FieldInfo{
					{Name: "Frame", Type: "int", Modifiers: []string{"public"}},
					{Name: "EntityId", Type: "EntityId?", Modifiers: []string{"public"}},
				}},
				{Name: "KillLogCollection", JsonConverter: "KillLogCollectionConverter"},
			}
		},
		file: "scenario_kill_log.py",
	},
	{
		name: "vector arrays",
		classes: func() []*csharp.ClassInfo {
			return []*csharp.ClassInfo{{
				Name: "VectorHolder",
				Fields: []csharp.FieldInfo{
					{Name: "Position2", Type: "Vector2", Modifiers: []string{"public"}, JsonConverter: "VectorConverter"},
					{Name: "Position3", Type: "Vector3", Modifiers: []string{"public"}, JsonConverter: "VectorConverter"},
					{Name: "Position4", Type: "Vector4", Modifiers: []string{"public"}, JsonConverter: "VectorConverter"},
				},
			}}
		},
		file: "scenario_vectors.py",
	},
	{
		name: "hex string",
		classes: func() []*csharp.ClassInfo {
			return []*csharp.ClassInfo{
				{Name: "HexLocation", Fields: []csharp.FieldInfo{
					{Name: "X", Type: "int", Modifiers: []string{"public"}},
					{Name: "Y", Type: "int", Modifiers: []string{"public"}},
					{Name: "Z", Type: "int", Modifiers: []string{"public"}},
				}},
				{Name: "HexHolder", Fields: []csharp.FieldInfo{{Name: "Location", Type: "HexLocation", Modifiers: []string{"public"}, JsonConverter: "TBGHexLocationConverter"}}},
			}
		},
		file: "scenario_hex.py",
	},
	{
		name: "nested json string with json class",
		classes: func() []*csharp.ClassInfo {
			return []*csharp.ClassInfo{
				{Name: "NestedPayload", Fields: []csharp.FieldInfo{{Name: "Value", Type: "int", Modifiers: []string{"public"}}}},
				{Name: "json", Namespace: "MX", Fields: []csharp.FieldInfo{{Name: "Payload", Type: "NestedPayload", Modifiers: []string{"public"}, JsonConverter: "JsonStringConverter"}}},
			}
		},
		file: "scenario_json_string.py",
	},
	{
		name:    "tbg discriminator aliases and omission",
		classes: tbgIntegrationClasses,
		file:    "scenario_tbg.py",
	},
}

func tbgIntegrationClasses() []*csharp.ClassInfo {
	defaultNull := "null"
	defaultZero := "0"
	return []*csharp.ClassInfo{
		{
			Name: "TBGEncounterDB", Namespace: "MX", IsAbstract: true, JsonConverter: "TBGEncounterDBConverter",
			Fields: []csharp.FieldInfo{
				{Name: "Type", Type: "int", Modifiers: []string{"public"}, JsonName: stringPointer("type")},
				{Name: "OptionalNote", Type: "string?", Modifiers: []string{"public"}, DefaultValue: &defaultNull, JsonNullHandling: "Ignore"},
				{Name: "Count", Type: "int", Modifiers: []string{"public"}, DefaultValue: &defaultZero, JsonDefaultHandling: "IgnoreAndPopulate"},
			},
		},
		{
			Name: "TBGBattleEncounterDB", Namespace: "MX", BaseTypes: []string{"TBGEncounterDB"},
			Fields: []csharp.FieldInfo{{Name: "BattleId", Type: "int", Modifiers: []string{"public"}, JsonName: stringPointer("battle_id")}},
		},
		{
			Name: "TBGRandomEncounterDB", Namespace: "MX", BaseTypes: []string{"TBGEncounterDB"},
			Fields: []csharp.FieldInfo{{Name: "RandomId", Type: "int", Modifiers: []string{"public"}, JsonName: stringPointer("random_id")}},
		},
		{
			Name: "TBGFacilityEncounterDB", Namespace: "MX", BaseTypes: []string{"TBGEncounterDB"},
			Fields: []csharp.FieldInfo{{Name: "FacilityId", Type: "int", Modifiers: []string{"public"}, JsonName: stringPointer("facility_id")}},
		},
		{
			Name: "TBGTreasureBoxEncounterDB", Namespace: "MX", BaseTypes: []string{"TBGEncounterDB"},
			Fields: []csharp.FieldInfo{{Name: "TreasureId", Type: "int", Modifiers: []string{"public"}, JsonName: stringPointer("treasure_id")}},
		},
		{
			Name: "TBGHolder", Namespace: "MX",
			Fields: []csharp.FieldInfo{{Name: "Encounter", Type: "TBGEncounterDB", Modifiers: []string{"public"}, JsonConverter: "TBGEncounterDBConverter"}},
		},
	}
}

func TestPythonGeneratedModelsCompile(t *testing.T) {
	t.Parallel()

	pyBin := requirePythonExecutable(t)
	registry := csharp.NewRegistry()
	class := &csharp.ClassInfo{
		Name: "SyntaxFixture", Namespace: "MX",
		Fields: []csharp.FieldInfo{{Name: "CreatedAt", Type: "DateTime", Modifiers: []string{"public"}}},
	}
	if err := registry.Register(class); err != nil {
		t.Fatalf("Register(SyntaxFixture) error = %v", err)
	}
	artifacts, err := generateClasses([]*csharp.ClassInfo{class}, registry)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	requirePythonSyntax(t, pyBin, artifacts[0].Content)
}

func TestGeneratedSpecialConvertersRuntimeRoundTrips(t *testing.T) {
	t.Parallel()

	env := requirePydanticV2(t)
	t.Logf("runtime coverage using Python %s and Pydantic %s", env.pythonVersion, env.pydanticVersion)

	for _, sc := range runtimeScenarios {
		t.Run(sc.name, func(t *testing.T) {
			t.Parallel()
			runPythonModelScenario(t, env.executable, sc.classes(), sc.file)
		})
	}
}

func requirePythonExecutable(t *testing.T) string {
	t.Helper()
	for _, candidate := range []string{"python3", "python"} {
		if path, err := exec.LookPath(candidate); err == nil {
			return path
		}
	}
	t.Fatal("integration test requires python3 or python in PATH")
	return ""
}

func requirePydanticV2(t *testing.T) pythonEnv {
	t.Helper()
	pyBin := requirePythonExecutable(t)
	cmd := exec.CommandContext(t.Context(), pyBin, "-c", "import platform, pydantic; print(platform.python_version()); print(pydantic.__version__)")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("integration test requires pydantic v2 (cannot import pydantic): %v\n%s", err, output)
	}
	versions := strings.Fields(string(output))
	if len(versions) != 2 {
		t.Fatalf("unexpected python/pydantic version output %q", output)
	}
	if major, _, _ := strings.Cut(versions[1], "."); major != "2" {
		t.Fatalf("integration test requires pydantic major version 2, got %s", versions[1])
	}
	return pythonEnv{
		executable:      pyBin,
		pythonVersion:   versions[0],
		pydanticVersion: versions[1],
	}
}

func runPythonModelScenario(t *testing.T, pyBin string, classes []*csharp.ClassInfo, scenarioFile string) {
	t.Helper()

	registry := csharp.NewRegistry()
	for _, class := range classes {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}
	artifacts, err := generateClasses(classes, registry)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	models := artifactByPath(t, artifacts, "models.py")
	scenario, err := os.ReadFile(filepath.Join("testdata", scenarioFile))
	if err != nil {
		t.Fatalf("read testdata/%s: %v", scenarioFile, err)
	}

	dir := t.TempDir()
	if writeErr := os.WriteFile(filepath.Join(dir, "models.py"), []byte(models), 0o600); writeErr != nil {
		t.Fatalf("write models.py: %v", writeErr)
	}
	scenarioPath := filepath.Join(dir, "scenario.py")
	if writeErr := os.WriteFile(scenarioPath, scenario, 0o600); writeErr != nil {
		t.Fatalf("write scenario.py: %v", writeErr)
	}
	cmd := exec.CommandContext(t.Context(), pyBin, scenarioPath)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Python runtime scenario %s failed: %v\n%s", scenarioFile, err, output)
	}
}

func requirePythonSyntax(t *testing.T, pyBin string, source []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "models.py")
	if err := os.WriteFile(path, source, 0o600); err != nil {
		t.Fatalf("write models.py: %v", err)
	}
	cmd := exec.CommandContext(t.Context(), pyBin, "-m", "py_compile", path)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python -m py_compile %s: %v\n%s", path, err, output)
	}
}
