package python

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
	"github.com/arisu-archive/bluearchive-togo/pkg/generator"
)

func TestPythonIdentifierNormalizesFieldsAndEscapesKeywords(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"UserId":        "user_id",
		"TBGObjectType": "tbg_object_type",
		"class":         "class_",
		"9-lives":       "field_9_lives",
		"@@@":           "field",
	}
	for input, want := range cases {
		t.Run(input, func(t *testing.T) {
			if got := pythonIdentifier(input); got != want {
				t.Fatalf("pythonIdentifier(%q) = %q, want %q", input, got, want)
			}
		})
	}
}

func TestPythonEnumMemberPreservesCaseAndEscapesInvalidIdentifiers(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"None":    "None_",
		"Active":  "Active",
		"9-Lives": "Value_9_Lives",
		"@@@":     "___",
	}
	for input, want := range cases {
		t.Run(input, func(t *testing.T) {
			if got := pythonEnumMember(input); got != want {
				t.Fatalf("pythonEnumMember(%q) = %q, want %q", input, got, want)
			}
		})
	}
}

func TestGeneratorConsumesNormalizedSchema(t *testing.T) {
	t.Parallel()

	class := &types.ClassInfo{
		Name:      "Account",
		Namespace: "MX",
		Fields: []types.FieldInfo{
			{Name: "DisplayName", Type: "string", Modifiers: []string{"public"}},
		},
	}
	registry := types.NewRegistry()
	if err := registry.Register(class); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	schema, err := types.BuildSchema([]*types.ClassInfo{class}, registry)
	if err != nil {
		t.Fatalf("BuildSchema() error = %v", err)
	}

	class.Fields[0].Name = "MutatedAfterNormalization"
	artifacts, err := New().Generate(schema)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	models := artifactByPath(t, artifacts, "models.py")
	if !strings.Contains(models, "display_name: str") {
		t.Errorf("models.py does not contain normalized field\n%s", models)
	}
	if strings.Contains(models, "mutated_after_normalization") {
		t.Errorf("models.py used parser metadata mutated after BuildSchema()\n%s", models)
	}
}

func TestMapperMapsCSharpTypesRecursively(t *testing.T) {
	t.Parallel()

	registry := types.NewRegistry()
	if err := registry.Register(&types.ClassInfo{Name: "AccountInfo", Namespace: "MX"}); err != nil {
		t.Fatalf("register AccountInfo: %v", err)
	}
	mapper := mapperFromRegistry(t, registry)

	cases := []struct {
		input       string
		wantExpr    string
		wantImports []string
	}{
		{input: "int", wantExpr: "int"},
		{input: "string", wantExpr: "str"},
		{input: "DateTime", wantExpr: "datetime", wantImports: []string{"from datetime import datetime"}},
		{input: "TimeSpan", wantExpr: "timedelta", wantImports: []string{"from datetime import timedelta"}},
		{input: "int?", wantExpr: "int | None"},
		{input: "DateTime[]", wantExpr: "list[datetime]", wantImports: []string{"from datetime import datetime"}},
		{input: "Nullable<List<int>>", wantExpr: "list[int] | None"},
		{input: "Vector3", wantExpr: "Vector3"},
		{input: "List<AccountInfo>", wantExpr: "list[AccountInfo]"},
		{input: "KeyedCollection<string, AccountInfo>", wantExpr: "list[AccountInfo]"},
		{input: "Dictionary<string, List<int>>", wantExpr: "dict[str, list[int]]"},
		{input: "KeyValuePair<string, int>", wantExpr: "tuple[str, int]"},
		{input: "Tuple<int, string>", wantExpr: "tuple[int, str]"},
		{input: "TypedJsonWrapper<AccountInfo>", wantExpr: "AccountInfo"},
		{
			input:       "Dictionary<DateTime, List<TimeSpan>>",
			wantExpr:    "dict[datetime, list[timedelta]]",
			wantImports: []string{"from datetime import datetime", "from datetime import timedelta"},
		},
		{
			input:       "Dictionary<DateTime, List<DateTime>>",
			wantExpr:    "dict[datetime, list[datetime]]",
			wantImports: []string{"from datetime import datetime"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			got, err := mapper.MapType(tc.input, types.Scope{Namespace: "MX", Class: "Holder"})
			if err != nil {
				t.Fatalf("MapType(%q) error = %v", tc.input, err)
			}
			if got.Expr != tc.wantExpr {
				t.Fatalf("MapType(%q) expression = %q, want %q", tc.input, got.Expr, tc.wantExpr)
			}
			if !reflect.DeepEqual(got.Imports, tc.wantImports) {
				t.Fatalf("MapType(%q) imports = %v, want %v", tc.input, got.Imports, tc.wantImports)
			}
		})
	}
}

func TestMapperRejectsInvalidGenericArityAndUnknownCustomTypes(t *testing.T) {
	t.Parallel()

	mapper := mapperFromRegistry(t, types.NewRegistry())
	cases := []struct {
		input     string
		wantError string
	}{
		{input: "Dictionary<string>", wantError: "Dictionary: got 1 type arguments, want 2"},
		{input: "List<int, string>", wantError: "List: got 2 type arguments, want 1"},
		{input: "KeyedCollection<string>", wantError: "KeyedCollection: got 1 type arguments, want 2"},
		{input: "KeyValuePair<string>", wantError: "KeyValuePair: got 1 type arguments, want 2"},
		{input: "UnknownModel", wantError: `map C# type "UnknownModel"`},
	}

	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			_, err := mapper.MapType(tc.input, types.Scope{Namespace: "MX", Class: "Holder"})
			if err == nil {
				t.Fatalf("MapType(%q) unexpectedly succeeded", tc.input)
			}
			if !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("MapType(%q) error = %q, want it to contain %q", tc.input, err, tc.wantError)
			}
		})
	}
}

func TestMapperMapsSupportedDefaultLiterals(t *testing.T) {
	t.Parallel()

	mapper := mapperFromRegistry(t, types.NewRegistry())
	cases := map[string]string{
		"null":        "None",
		"true":        "True",
		"false":       "False",
		"42":          "42",
		"1.5f":        "1.5",
		"\"hello\"":   "\"hello\"",
		"Mode.Active": "Mode.Active",
		"Mode.None":   "Mode.None_",
	}

	for input, want := range cases {
		t.Run(input, func(t *testing.T) {
			got, err := mapper.MapDefault(input)
			if err != nil {
				t.Fatalf("MapDefault(%q) error = %v", input, err)
			}
			if got != want {
				t.Fatalf("MapDefault(%q) = %q, want %q", input, got, want)
			}
		})
	}
}

func TestMapperNormalizesCSharpNumericDefaultLiterals(t *testing.T) {
	t.Parallel()

	mapper := mapperFromRegistry(t, types.NewRegistry())
	tests := []struct {
		input string
		want  string
	}{
		{input: "08", want: "8"},
		{input: "+08", want: "8"},
		{input: "-08", want: "-8"},
		{input: "123_456", want: "123456"},
		{input: "1e3", want: "1e3"},
		{input: "-2.5E+03f", want: "-2.5e+3"},
		{input: "08f", want: "8.0"},
		{input: "08D", want: "8.0"},
		{input: "1.25m", want: "1.25"},
		{input: "42u", want: "42"},
		{input: "42L", want: "42"},
		{input: "42ul", want: "42"},
		{input: "42lu", want: "42"},
		{input: "0xFF_FF", want: "65535"},
		{input: "0x_FF", want: "255"},
		{input: "0b1010_0101UL", want: "165"},
		{input: "0b_1010u", want: "10"},
		{input: "184467440737095516160ul", want: "184467440737095516160"},
	}

	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			got, err := mapper.MapDefault(test.input)
			if err != nil {
				t.Fatalf("MapDefault(%q) error = %v", test.input, err)
			}
			if got != test.want {
				t.Fatalf("MapDefault(%q) = %q, want %q", test.input, got, test.want)
			}
		})
	}
}

func TestMapperRejectsUnsupportedDefaultLiteral(t *testing.T) {
	t.Parallel()

	_, err := mapperFromRegistry(t, types.NewRegistry()).MapDefault("typeof(int)")
	if err == nil {
		t.Fatal("MapDefault(typeof(int)) unexpectedly succeeded")
	}
	if !strings.Contains(err.Error(), "unsupported C# default literal") {
		t.Fatalf("MapDefault(typeof(int)) error = %q, want unsupported literal context", err)
	}
}

func TestMapperRejectsInvalidCSharpNumericDefaultLiterals(t *testing.T) {
	t.Parallel()

	mapper := mapperFromRegistry(t, types.NewRegistry())
	for _, input := range []string{"1.0u", "1e3ul", "0x", "0b2", "1__0", "1e9999"} {
		t.Run(input, func(t *testing.T) {
			_, err := mapper.MapDefault(input)
			if err == nil {
				t.Fatalf("MapDefault(%q) unexpectedly succeeded", input)
			}
			if !strings.Contains(err.Error(), "unsupported C# default literal") {
				t.Fatalf("MapDefault(%q) error = %q, want unsupported literal context", input, err)
			}
		})
	}
}

func TestGeneratorEmitsPydanticModelsAndEnums(t *testing.T) {
	t.Parallel()

	registry := types.NewRegistry()
	mode := &types.ClassInfo{
		Name: "Mode", Namespace: "MX", IsEnum: true,
		EnumValues: []types.EnumValue{{Name: "None"}, {Name: "Active"}},
	}
	displayMode := &types.ClassInfo{
		Name: "DisplayMode", Namespace: "MX", IsEnum: true, JsonConverter: "StringEnumConverter",
		EnumValues: []types.EnumValue{{Name: "None"}, {Name: "Active"}},
	}
	defaultMode := "Mode.None"
	defaultZero := "0"
	account := &types.ClassInfo{
		Name: "AccountInfo", Namespace: "MX",
		Properties: []types.PropertyInfo{
			{Name: "UserId", Type: "long", Modifiers: []string{"public"}, HasGetter: true, JsonName: stringPointer("user_id")},
			{Name: "Nickname", Type: "string?", Modifiers: []string{"public"}, HasGetter: true},
			{Name: "Mode", Type: "Mode", Modifiers: []string{"public"}, HasGetter: true},
			{Name: "DefaultMode", Type: "Mode", Modifiers: []string{"public"}, HasGetter: true, DefaultValue: &defaultMode},
			{Name: "ModeName", Type: "Mode", Modifiers: []string{"public"}, HasGetter: true, DefaultValue: &defaultMode, JsonConverter: "StringEnumConverter"},
			{Name: "Score", Type: "int", Modifiers: []string{"public"}, HasGetter: true, DefaultValue: &defaultZero, JsonNullHandling: "Ignore", JsonDefaultHandling: "IgnoreAndPopulate"},
		},
	}
	for _, class := range []*types.ClassInfo{mode, displayMode, account} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	generator := New()
	if got, want := generator.Name(), "python"; got != want {
		t.Fatalf("Name() = %q, want %q", got, want)
	}
	artifacts, err := generator.Generate(mustSchema(t, []*types.ClassInfo{account, mode, displayMode}, registry))
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if got, want := len(artifacts), 2; got != want {
		t.Fatalf("len(artifacts) = %d, want %d", got, want)
	}
	if got, want := artifacts[0].Path, "models.py"; got != want {
		t.Errorf("artifacts[0].Path = %q, want %q", got, want)
	}
	if got, want := artifacts[1].Path, "__init__.py"; got != want {
		t.Errorf("artifacts[1].Path = %q, want %q", got, want)
	}

	models := string(artifacts[0].Content)
	for _, want := range []string{
		"from __future__ import annotations\n\nfrom enum import IntEnum, StrEnum\nfrom typing import Any\n\nfrom pydantic import BaseModel, ConfigDict, Field, RootModel, field_serializer, field_validator, model_serializer, model_validator",
		"class Mode(IntEnum):",
		"    None_ = 0",
		"    Active = 1",
		"class DisplayMode(StrEnum):",
		`    None_ = "None"`,
		"class AccountInfo(_ArchiveModel):",
		`user_id: int = Field(alias="user_id")`,
		`nickname: str | None = Field(alias="Nickname")`,
		`default_mode: Mode = Field(default=Mode.None_, alias="DefaultMode")`,
		`mode_name: str = Field(default="None", alias="ModeName")`,
		`score: int = Field(default=0, alias="Score", json_schema_extra={"ba_omit_none": True, "ba_omit_default": True})`,
		"AccountInfo.model_rebuild()",
	} {
		if !strings.Contains(models, want) {
			t.Errorf("models.py does not contain %q\n%s", want, models)
		}
	}
	modeIndex := strings.Index(models, "class Mode(IntEnum):")
	accountIndex := strings.Index(models, "class AccountInfo(_ArchiveModel):")
	if modeIndex == -1 || accountIndex == -1 || modeIndex >= accountIndex {
		t.Errorf("declaration indexes Mode=%d, AccountInfo=%d; want enum before model default that references it\n%s", modeIndex, accountIndex, models)
	}

	initSource := string(artifacts[1].Content)
	if want := "from .models import AccountInfo, DisplayMode, Mode"; !strings.Contains(initSource, want) {
		t.Errorf("__init__.py does not contain %q\n%s", want, initSource)
	}
	if got, want := generateInit(nil), "__all__ = []\n"; got != want {
		t.Errorf("generateInit(nil) = %q, want %q", got, want)
	}
}

func TestGeneratorOrdersBaseBeforeDerivedModel(t *testing.T) {
	t.Parallel()

	registry := types.NewRegistry()
	base := &types.ClassInfo{Name: "ZBase", Namespace: "MX"}
	child := &types.ClassInfo{Name: "AChild", Namespace: "MX", BaseTypes: []string{"ZBase"}}
	for _, class := range []*types.ClassInfo{base, child} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	artifacts, err := generateClasses([]*types.ClassInfo{child, base}, registry)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	models := string(artifacts[0].Content)
	baseIndex := strings.Index(models, "class ZBase(")
	childIndex := strings.Index(models, "class AChild(ZBase):")
	if baseIndex == -1 {
		t.Fatalf("models.py does not contain ZBase declaration\n%s", models)
	}
	if childIndex == -1 {
		t.Fatalf("models.py does not contain AChild declaration\n%s", models)
	}
	if baseIndex >= childIndex {
		t.Errorf("ZBase declaration index = %d, AChild declaration index = %d; want base first", baseIndex, childIndex)
	}
}

func TestGeneratorOrdersUnrelatedBasesLexicallyButPreservesDeclaredInheritance(t *testing.T) {
	t.Parallel()

	registry := types.NewRegistry()
	zebra := &types.ClassInfo{Name: "ZebraBase", Namespace: "MX"}
	yankee := &types.ClassInfo{Name: "YankeeBase", Namespace: "MX"}
	child := &types.ClassInfo{Name: "AChild", Namespace: "MX", BaseTypes: []string{"ZebraBase", "YankeeBase"}}
	for _, class := range []*types.ClassInfo{zebra, yankee, child} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	artifacts, err := generateClasses([]*types.ClassInfo{child, zebra, yankee}, registry)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	models := string(artifacts[0].Content)
	yankeeIndex := strings.Index(models, "class YankeeBase(")
	zebraIndex := strings.Index(models, "class ZebraBase(")
	childIndex := strings.Index(models, "class AChild(ZebraBase, YankeeBase):")
	if yankeeIndex == -1 || zebraIndex == -1 || childIndex == -1 {
		t.Fatalf("models.py is missing a multiple-inheritance declaration\n%s", models)
	}
	if yankeeIndex >= zebraIndex || zebraIndex >= childIndex {
		t.Errorf("declaration indexes YankeeBase=%d, ZebraBase=%d, AChild=%d; want lexical unrelated bases before child", yankeeIndex, zebraIndex, childIndex)
	}
}

func TestGeneratorSortsDynamicImportsAndUnrelatedDeclarations(t *testing.T) {
	t.Parallel()

	registry := types.NewRegistry()
	zeta := &types.ClassInfo{
		Name: "Zeta", Namespace: "MX",
		Fields: []types.FieldInfo{{Name: "When", Type: "DateTime", Modifiers: []string{"public"}}},
	}
	alpha := &types.ClassInfo{
		Name: "Alpha", Namespace: "MX",
		Fields: []types.FieldInfo{{Name: "Duration", Type: "TimeSpan", Modifiers: []string{"public"}}},
	}
	for _, class := range []*types.ClassInfo{zeta, alpha} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	artifacts, err := generateClasses([]*types.ClassInfo{zeta, alpha}, registry)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	models := string(artifacts[0].Content)
	wantPreamble := "from __future__ import annotations\n\nfrom datetime import datetime\nfrom datetime import timedelta\nfrom enum import IntEnum, StrEnum\nfrom typing import Any"
	if !strings.HasPrefix(models, wantPreamble) {
		t.Errorf("models.py preamble is not deterministic\n%s", models)
	}
	if alphaIndex, zetaIndex := strings.Index(models, "class Alpha("), strings.Index(models, "class Zeta("); alphaIndex == -1 || zetaIndex == -1 || alphaIndex >= zetaIndex {
		t.Errorf("unrelated declaration order is not Alpha then Zeta\n%s", models)
	}
}

func TestGeneratorRejectsInheritanceCycle(t *testing.T) {
	t.Parallel()

	registry := types.NewRegistry()
	alpha := &types.ClassInfo{Name: "Alpha", Namespace: "MX", BaseTypes: []string{"Beta"}}
	beta := &types.ClassInfo{Name: "Beta", Namespace: "MX", BaseTypes: []string{"Alpha"}}
	for _, class := range []*types.ClassInfo{alpha, beta} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	_, err := generateClasses([]*types.ClassInfo{beta, alpha}, registry)
	if err == nil {
		t.Fatal("Generate() unexpectedly accepted inheritance cycle")
	}
	for _, want := range []string{"inheritance cycle", "MX.Alpha", "MX.Beta"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Generate() error = %q, want it to contain %q", err, want)
		}
	}
}

func TestGeneratorRejectsPythonNameCollisions(t *testing.T) {
	t.Parallel()

	t.Run("exported classes", func(t *testing.T) {
		registry := types.NewRegistry()
		left := &types.ClassInfo{Name: "Shared", Namespace: "Left"}
		right := &types.ClassInfo{Name: "Shared", Namespace: "Right"}
		for _, class := range []*types.ClassInfo{left, right} {
			if err := registry.Register(class); err != nil {
				t.Fatalf("Register(%s.%s) error = %v", class.Namespace, class.Name, err)
			}
		}
		_, err := generateClasses([]*types.ClassInfo{left, right}, registry)
		if err == nil || !strings.Contains(err.Error(), "Shared") || !strings.Contains(err.Error(), "Left.Shared") || !strings.Contains(err.Error(), "Right.Shared") {
			t.Fatalf("Generate() error = %v, want duplicate export with both classes", err)
		}
	})

	t.Run("model members", func(t *testing.T) {
		registry := types.NewRegistry()
		class := &types.ClassInfo{
			Name: "Collision", Namespace: "MX",
			Fields: []types.FieldInfo{
				{Name: "UserId", Type: "long", Modifiers: []string{"public"}},
				{Name: "user_id", Type: "long", Modifiers: []string{"public"}},
			},
		}
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(Collision) error = %v", err)
		}
		_, err := generateClasses([]*types.ClassInfo{class}, registry)
		if err == nil || !strings.Contains(err.Error(), "Collision") || !strings.Contains(err.Error(), "UserId") || !strings.Contains(err.Error(), "user_id") {
			t.Fatalf("Generate() error = %v, want member collision context", err)
		}
	})

	t.Run("enum members", func(t *testing.T) {
		registry := types.NewRegistry()
		class := &types.ClassInfo{
			Name: "CollisionEnum", Namespace: "MX", IsEnum: true,
			EnumValues: []types.EnumValue{{Name: "None"}, {Name: "None_"}},
		}
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(CollisionEnum) error = %v", err)
		}
		_, err := generateClasses([]*types.ClassInfo{class}, registry)
		if err == nil || !strings.Contains(err.Error(), "CollisionEnum") || !strings.Contains(err.Error(), "None") || !strings.Contains(err.Error(), "None_") {
			t.Fatalf("Generate() error = %v, want enum collision context", err)
		}
	})
}

func TestGeneratorRejectsClassNamesThatShadowModuleBindings(t *testing.T) {
	t.Parallel()

	bindings := []string{
		"IntEnum", "StrEnum", "Any",
		"BaseModel", "ConfigDict", "Field", "RootModel",
		"field_serializer", "field_validator", "model_serializer", "model_validator",
		"datetime", "timedelta",
		"_json",
		"_ArchiveModel", "Vector2", "Vector3", "Vector4", "Quaternion", "Color",
	}
	for _, binding := range bindings {
		t.Run(binding, func(t *testing.T) {
			registry := types.NewRegistry()
			class := &types.ClassInfo{Name: binding, Namespace: "MX"}
			if err := registry.Register(class); err != nil {
				t.Fatalf("Register(%s) error = %v", binding, err)
			}

			_, err := generateClasses([]*types.ClassInfo{class}, registry)
			if err == nil {
				t.Fatalf("Generate() unexpectedly accepted reserved module binding %q", binding)
			}
			for _, want := range []string{"reserved Python module binding", "MX." + binding, binding} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("Generate() error = %q, want it to contain %q", err, want)
				}
			}
		})
	}
}

func TestGeneratorRejectsInvalidPythonDeclarationNames(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"None", "9Lives", "Bad-Name"} {
		t.Run(name, func(t *testing.T) {
			registry := types.NewRegistry()
			class := &types.ClassInfo{Name: name, Namespace: "MX"}
			if err := registry.Register(class); err != nil {
				t.Fatalf("Register(%s) error = %v", name, err)
			}

			_, err := generateClasses([]*types.ClassInfo{class}, registry)
			if err == nil {
				t.Fatalf("Generate() unexpectedly accepted Python declaration name %q", name)
			}
			for _, want := range []string{"invalid Python declaration identifier", "MX." + name, name} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("Generate() error = %q, want it to contain %q", err, want)
				}
			}
		})
	}
}

func TestGeneratorAliasesJSONImportWhenClassIsNamedJSON(t *testing.T) {
	t.Parallel()

	registry := types.NewRegistry()
	class := &types.ClassInfo{
		Name: "json", Namespace: "MX",
		Fields: []types.FieldInfo{{
			Name: "Payload", Type: "Dictionary<string, int>", Modifiers: []string{"public"}, JsonConverter: "JsonStringConverter",
		}},
	}
	if err := registry.Register(class); err != nil {
		t.Fatalf("Register(json) error = %v", err)
	}

	artifacts, err := generateClasses([]*types.ClassInfo{class}, registry)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	models := string(artifacts[0].Content)
	for _, want := range []string{
		"import json as _json",
		"return _json.loads(value) if isinstance(value, str) else value",
		`return _json.dumps(payload, separators=(",", ":"))`,
		"class json(_ArchiveModel):",
	} {
		if !strings.Contains(models, want) {
			t.Errorf("models.py does not contain %q\n%s", want, models)
		}
	}
	requirePythonSyntax(t, artifacts[0].Content)
}

func TestGeneratorAutoIncrementsNumericEnumsAndRejectsInvalidValues(t *testing.T) {
	t.Parallel()

	registry := types.NewRegistry()
	valid := &types.ClassInfo{
		Name: "Numbered", Namespace: "MX", IsEnum: true,
		EnumValues: []types.EnumValue{{Name: "First", Value: "0x10"}, {Name: "Second"}, {Name: "Third", Value: "20"}, {Name: "Fourth"}},
	}
	invalid := &types.ClassInfo{
		Name: "Broken", Namespace: "MX", IsEnum: true,
		EnumValues: []types.EnumValue{{Name: "Bad", Value: "Success"}},
	}
	for _, class := range []*types.ClassInfo{valid, invalid} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	artifacts, err := generateClasses([]*types.ClassInfo{valid}, registry)
	if err != nil {
		t.Fatalf("Generate(Numbered) error = %v", err)
	}
	models := string(artifacts[0].Content)
	for _, want := range []string{"    First = 16", "    Second = 17", "    Third = 20", "    Fourth = 21"} {
		if !strings.Contains(models, want) {
			t.Errorf("models.py does not contain %q\n%s", want, models)
		}
	}

	_, err = generateClasses([]*types.ClassInfo{invalid}, registry)
	if err == nil || !strings.Contains(err.Error(), "Broken") || !strings.Contains(err.Error(), "Bad") || !strings.Contains(err.Error(), "Success") {
		t.Fatalf("Generate(Broken) error = %v, want numeric enum context", err)
	}
}

func TestGeneratorEmitsSpecialConverters(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		classes  []*types.ClassInfo
		contains []string
	}{
		{
			name: "kill log collection",
			classes: []*types.ClassInfo{{
				Name: "KillLogCollection", JsonConverter: "KillLogCollectionConverter",
			}},
			contains: []string{
				"class KillLogCollection(RootModel[list[KillLog]]):",
				"return [{\"Frame\": frame, \"EntityId\": {\"UniqueId\": int(key)}} for key, frame in value.items()]",
				"str(item.entity_id.unique_id): item.frame",
				"if item.entity_id is not None",
			},
		},
		{
			name: "vector field",
			classes: []*types.ClassInfo{{
				Name: "Holder",
				Fields: []types.FieldInfo{{
					Name: "Rotate", Type: "Vector3", Modifiers: []string{"public"}, JsonConverter: "VectorConverter",
				}},
			}},
			contains: []string{
				`@field_validator("rotate", mode="before")`,
				"def _validate_rotate",
				"return {\"X\": value[0], \"Y\": value[1], \"Z\": value[2]}",
				"return [value.x, value.y, value.z]",
			},
		},
		{
			name: "vector4 field",
			classes: []*types.ClassInfo{{
				Name: "Holder",
				Fields: []types.FieldInfo{{
					Name: "Bounds", Type: "Vector4", Modifiers: []string{"public"}, JsonConverter: "VectorConverter",
				}},
			}},
			contains: []string{
				"if isinstance(value, (list, tuple)) and len(value) == 4:",
				"return {\"X\": value[0], \"Y\": value[1], \"Z\": value[2], \"W\": value[3]}",
				"return [value.x, value.y, value.z, value.w]",
			},
		},
		{
			name: "hex location field",
			classes: []*types.ClassInfo{
				{
					Name: "HexLocation",
					Fields: []types.FieldInfo{
						{Name: "X", Type: "int", Modifiers: []string{"public"}},
						{Name: "Y", Type: "int", Modifiers: []string{"public"}},
						{Name: "Z", Type: "int", Modifiers: []string{"public"}},
					},
				},
				{
					Name: "Holder",
					Fields: []types.FieldInfo{{
						Name: "Location", Type: "HexLocation", Modifiers: []string{"public"}, JsonConverter: "TBGHexLocationConverter",
					}},
				},
			},
			contains: []string{
				"def _validate_location",
				`parts = [part.strip() for part in value.split(",")]`,
				`return f"{value.x},{value.y},{value.z}"`,
			},
		},
		{
			name: "json string field",
			classes: []*types.ClassInfo{{
				Name: "Holder",
				Fields: []types.FieldInfo{{
					Name: "Payload", Type: "Dictionary<string, int>", Modifiers: []string{"public"}, JsonConverter: "JsonStringConverter",
				}},
			}},
			contains: []string{
				"return _json.loads(value) if isinstance(value, str) else value",
				"payload = value.model_dump(by_alias=True) if isinstance(value, BaseModel) else value",
				`return _json.dumps(payload, separators=(",", ":"))`,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			registry := types.NewRegistry()
			for _, class := range test.classes {
				if err := registry.Register(class); err != nil {
					t.Fatalf("Register(%s) error = %v", class.Name, err)
				}
			}
			artifacts, err := generateClasses(test.classes, registry)
			if err != nil {
				t.Fatalf("Generate() error = %v", err)
			}
			models := string(artifacts[0].Content)
			for _, fragment := range test.contains {
				if !strings.Contains(models, fragment) {
					t.Errorf("models.py does not contain %q\n%s", fragment, models)
				}
			}
			requirePythonSyntax(t, artifacts[0].Content)
		})
	}
}

func TestGeneratorSpecialFieldMethodsUseSafePythonNames(t *testing.T) {
	t.Parallel()

	registry := types.NewRegistry()
	hexLocation := &types.ClassInfo{Name: "HexLocation"}
	holder := &types.ClassInfo{
		Name: "Holder",
		Fields: []types.FieldInfo{
			{Name: "class", Type: "Vector2", Modifiers: []string{"public"}, JsonConverter: "VectorConverter"},
			{Name: "from", Type: "HexLocation", Modifiers: []string{"public"}, JsonConverter: "TBGHexLocationConverter"},
			{Name: "yield", Type: "Dictionary<string, int>", Modifiers: []string{"public"}, JsonConverter: "JsonStringConverter"},
		},
	}
	for _, class := range []*types.ClassInfo{hexLocation, holder} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}
	artifacts, err := generateClasses([]*types.ClassInfo{hexLocation, holder}, registry)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	models := string(artifacts[0].Content)
	for _, want := range []string{
		`class_: Vector2 = Field(alias="class")`,
		`@field_validator("class_", mode="before")`,
		"def _validate_class_",
		`@field_serializer("class_")`,
		"def _serialize_class_",
		`from_: HexLocation = Field(alias="from")`,
		`@field_validator("from_", mode="before")`,
		"def _validate_from_",
		`@field_serializer("from_")`,
		"def _serialize_from_",
		`yield_: dict[str, int] = Field(alias="yield")`,
		`@field_validator("yield_", mode="before")`,
		"def _validate_yield_",
		`@field_serializer("yield_")`,
		"def _serialize_yield_",
	} {
		if !strings.Contains(models, want) {
			t.Errorf("models.py does not contain %q\n%s", want, models)
		}
	}
	requirePythonSyntax(t, artifacts[0].Content)
}

func TestGeneratorRejectsUnsupportedClassConverter(t *testing.T) {
	t.Parallel()

	registry := types.NewRegistry()
	class := &types.ClassInfo{
		Name: "Holder", Namespace: "MX", JsonConverter: "MysteryConverter",
		Fields: []types.FieldInfo{{Name: "Value", Type: "int", Modifiers: []string{"public"}}},
	}
	if err := registry.Register(class); err != nil {
		t.Fatalf("Register(Holder) error = %v", err)
	}
	_, err := generateClasses([]*types.ClassInfo{class}, registry)
	if err == nil {
		t.Fatal("Generate() unexpectedly accepted an unsupported class converter")
	}
	for _, want := range []string{"unsupported JsonConverter", "MysteryConverter", "MX.Holder"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Generate() error = %q, want it to contain %q", err, want)
		}
	}
}

func TestGeneratorRejectsUnsupportedSpecialFieldConverters(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		field         types.FieldInfo
		extraClasses  []*types.ClassInfo
		wantFragments []string
	}{
		{
			name:          "vector target",
			field:         types.FieldInfo{Name: "Rotate", Type: "float", Modifiers: []string{"public"}, JsonConverter: "VectorConverter"},
			wantFragments: []string{"VectorConverter", "Holder.Rotate", "float", "Vector2/Vector3/Vector4"},
		},
		{
			name:          "hex target",
			field:         types.FieldInfo{Name: "Location", Type: "Vector3", Modifiers: []string{"public"}, JsonConverter: "TBGHexLocationConverter"},
			wantFragments: []string{"TBGHexLocationConverter", "Holder.Location", "Vector3", "HexLocation"},
		},
		{
			name:          "unknown converter",
			field:         types.FieldInfo{Name: "Payload", Type: "int", Modifiers: []string{"public"}, JsonConverter: "MysteryConverter"},
			wantFragments: []string{"unsupported JsonConverter", "MysteryConverter", "Holder.Payload"},
		},
		{
			name:          "polymorphic wrapper unavailable",
			field:         types.FieldInfo{Name: "Encounter", Type: "TBGEncounterDB", Modifiers: []string{"public"}, JsonConverter: "TBGEncounterDBConverter"},
			extraClasses:  []*types.ClassInfo{{Name: "TBGEncounterDB", JsonConverter: "TBGEncounterDBConverter"}},
			wantFragments: []string{"TBGEncounterDBConverter", "Holder.Encounter", "TBGEncounterDBPoly", "unavailable"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			registry := types.NewRegistry()
			holder := &types.ClassInfo{Name: "Holder", Fields: []types.FieldInfo{test.field}}
			for _, class := range append(test.extraClasses, holder) {
				if err := registry.Register(class); err != nil {
					t.Fatalf("Register(%s) error = %v", class.Name, err)
				}
			}
			_, err := generateClasses([]*types.ClassInfo{holder}, registry)
			if err == nil {
				t.Fatal("Generate() unexpectedly accepted unsupported special converter")
			}
			for _, fragment := range test.wantFragments {
				if !strings.Contains(err.Error(), fragment) {
					t.Errorf("Generate() error = %q, want it to contain %q", err, fragment)
				}
			}
		})
	}
}

func TestGeneratorEmitsTBGEncounterPolymorphism(t *testing.T) {
	t.Parallel()

	base := &types.ClassInfo{
		Name: "TBGEncounterDB", Namespace: "MX", JsonConverter: "TBGEncounterDBConverter",
		Fields: []types.FieldInfo{{
			Name: "RewardUniqueIdByIndex", Type: "Dictionary<string, int>", Modifiers: []string{"public"},
		}},
	}
	battle := &types.ClassInfo{Name: "TBGBattleEncounterDB", Namespace: "MX", BaseTypes: []string{"TBGEncounterDB"}}
	random := &types.ClassInfo{Name: "TBGRandomEncounterDB", Namespace: "MX", BaseTypes: []string{"TBGEncounterDB"}}
	facility := &types.ClassInfo{Name: "TBGFacilityEncounterDB", Namespace: "MX", BaseTypes: []string{"TBGEncounterDB"}}
	treasure := &types.ClassInfo{Name: "TBGTreasureBoxEncounterDB", Namespace: "MX", BaseTypes: []string{"TBGEncounterDB"}}
	unselected := &types.ClassInfo{Name: "TBGUnusedEncounterDB", Namespace: "MX", BaseTypes: []string{"TBGEncounterDB"}}
	holder := &types.ClassInfo{
		Name: "Holder", Namespace: "MX",
		Fields: []types.FieldInfo{{
			Name: "Encounter", Type: "TBGEncounterDB", Modifiers: []string{"public"}, JsonConverter: "TBGEncounterDBConverter",
		}},
	}
	selected := []*types.ClassInfo{holder, treasure, facility, random, battle, base}
	registry := types.NewRegistry()
	for _, class := range append(append([]*types.ClassInfo(nil), selected...), unselected) {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	artifacts, err := generateClasses(selected, registry)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	models := string(artifacts[0].Content)
	for _, want := range []string{
		"class TBGEncounterDB(_ArchiveModel):",
		`@field_validator("reward_unique_id_by_index", mode="before")`,
		"return _json.loads(value) if isinstance(value, str) else value",
		"class TBGEncounterDBPoly(RootModel[TBGBattleEncounterDB | TBGFacilityEncounterDB | TBGRandomEncounterDB | TBGTreasureBoxEncounterDB]):",
		"1: TBGBattleEncounterDB,",
		"2: TBGBattleEncounterDB,",
		"3: TBGRandomEncounterDB,",
		"4: TBGFacilityEncounterDB,",
		"5: TBGTreasureBoxEncounterDB,",
		`raise ValueError("TBGEncounterDBPoly expects an object")`,
		`raise ValueError(f"TBGEncounterDBPoly: unknown type {value.get('type')!r}")`,
		"return model_type.model_validate(value)",
		"return self.root.model_dump(by_alias=True)",
		`encounter: TBGEncounterDBPoly = Field(alias="Encounter")`,
		"TBGEncounterDBPoly.model_rebuild()",
	} {
		if !strings.Contains(models, want) {
			t.Errorf("models.py does not contain %q\n%s", want, models)
		}
	}
	if strings.Contains(models, "TBGUnusedEncounterDB") {
		t.Errorf("models.py unexpectedly contains unselected direct subclass\n%s", models)
	}
	if got := base.Fields[0].JsonConverter; got != "" {
		t.Errorf("Generate() mutated TBGEncounterDB.RewardUniqueIdByIndex JsonConverter to %q", got)
	}

	again, err := generateClasses([]*types.ClassInfo{base, battle, facility, random, treasure, holder}, registry)
	if err != nil {
		t.Fatalf("second Generate() error = %v", err)
	}
	if !reflect.DeepEqual(again, artifacts) {
		t.Errorf("special-converter artifacts are nondeterministic\nfirst: %#v\nsecond: %#v", artifacts, again)
	}
	requirePythonSyntax(t, artifacts[0].Content)
}

func TestPythonGeneratedModelsCompile(t *testing.T) {
	t.Parallel()

	registry := types.NewRegistry()
	class := &types.ClassInfo{
		Name: "SyntaxFixture", Namespace: "MX",
		Fields: []types.FieldInfo{{Name: "CreatedAt", Type: "DateTime", Modifiers: []string{"public"}}},
	}
	if err := registry.Register(class); err != nil {
		t.Fatalf("Register(SyntaxFixture) error = %v", err)
	}
	artifacts, err := generateClasses([]*types.ClassInfo{class}, registry)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	requirePythonSyntax(t, artifacts[0].Content)
}

func TestGeneratedSpecialConvertersRuntimeRoundTrips(t *testing.T) {
	t.Parallel()

	python, pythonVersion, pydanticVersion := requirePydanticV2(t)
	t.Logf("runtime coverage using Python %s and Pydantic %s", pythonVersion, pydanticVersion)

	t.Run("string enum", func(t *testing.T) {
		classes := []*types.ClassInfo{
			{
				Name: "DisplayMode", IsEnum: true, JsonConverter: "StringEnumConverter",
				EnumValues: []types.EnumValue{{Name: "None"}, {Name: "Active"}},
			},
			{
				Name:   "EnumHolder",
				Fields: []types.FieldInfo{{Name: "Mode", Type: "DisplayMode", Modifiers: []string{"public"}}},
			},
		}
		runPythonModelScenario(t, python, classes, `from models import DisplayMode, EnumHolder

wire = {"Mode": "Active"}
model = EnumHolder.model_validate(wire)
assert model.mode is DisplayMode.Active, model
assert model.model_dump(by_alias=True, mode="json") == wire, model.model_dump(by_alias=True, mode="json")
`)
	})

	t.Run("kill log keyed map", func(t *testing.T) {
		classes := []*types.ClassInfo{
			{
				Name:   "EntityId",
				Fields: []types.FieldInfo{{Name: "UniqueId", Type: "long", Modifiers: []string{"public"}}},
			},
			{
				Name: "KillLog",
				Fields: []types.FieldInfo{
					{Name: "Frame", Type: "int", Modifiers: []string{"public"}},
					{Name: "EntityId", Type: "EntityId?", Modifiers: []string{"public"}},
				},
			},
			{Name: "KillLogCollection", JsonConverter: "KillLogCollectionConverter"},
		}
		runPythonModelScenario(t, python, classes, `from models import KillLogCollection

wire = {"7": 12, "9": 14}
model = KillLogCollection.model_validate(wire)
assert [(item.entity_id.unique_id, item.frame) for item in model.root] == [(7, 12), (9, 14)], model.root
assert model.model_dump(by_alias=True, mode="json") == wire, model.model_dump(by_alias=True, mode="json")
`)
	})

	t.Run("vector arrays", func(t *testing.T) {
		classes := []*types.ClassInfo{{
			Name: "VectorHolder",
			Fields: []types.FieldInfo{
				{Name: "Position2", Type: "Vector2", Modifiers: []string{"public"}, JsonConverter: "VectorConverter"},
				{Name: "Position3", Type: "Vector3", Modifiers: []string{"public"}, JsonConverter: "VectorConverter"},
				{Name: "Position4", Type: "Vector4", Modifiers: []string{"public"}, JsonConverter: "VectorConverter"},
			},
		}}
		runPythonModelScenario(t, python, classes, `from models import VectorHolder

wire = {"Position2": [1, 2], "Position3": [3, 4, 5], "Position4": [6, 7, 8, 9]}
model = VectorHolder.model_validate(wire)
assert (model.position2.x, model.position2.y) == (1, 2), model.position2
assert (model.position3.x, model.position3.y, model.position3.z) == (3, 4, 5), model.position3
assert (model.position4.x, model.position4.y, model.position4.z, model.position4.w) == (6, 7, 8, 9), model.position4
assert model.model_dump(by_alias=True, mode="json") == wire, model.model_dump(by_alias=True, mode="json")
`)
	})

	t.Run("hex string", func(t *testing.T) {
		classes := []*types.ClassInfo{
			{
				Name: "HexLocation",
				Fields: []types.FieldInfo{
					{Name: "X", Type: "int", Modifiers: []string{"public"}},
					{Name: "Y", Type: "int", Modifiers: []string{"public"}},
					{Name: "Z", Type: "int", Modifiers: []string{"public"}},
				},
			},
			{
				Name:   "HexHolder",
				Fields: []types.FieldInfo{{Name: "Location", Type: "HexLocation", Modifiers: []string{"public"}, JsonConverter: "TBGHexLocationConverter"}},
			},
		}
		runPythonModelScenario(t, python, classes, `from models import HexHolder

wire = {"Location": "1, 2,3"}
model = HexHolder.model_validate(wire)
assert (model.location.x, model.location.y, model.location.z) == (1, 2, 3), model.location
assert model.model_dump(by_alias=True, mode="json") == {"Location": "1,2,3"}, model.model_dump(by_alias=True, mode="json")
`)
	})

	t.Run("nested json string with json class", func(t *testing.T) {
		classes := []*types.ClassInfo{
			{
				Name:   "NestedPayload",
				Fields: []types.FieldInfo{{Name: "Value", Type: "int", Modifiers: []string{"public"}}},
			},
			{
				Name: "json", Namespace: "MX",
				Fields: []types.FieldInfo{{Name: "Payload", Type: "NestedPayload", Modifiers: []string{"public"}, JsonConverter: "JsonStringConverter"}},
			},
		}
		runPythonModelScenario(t, python, classes, `from models import json

wire = {"Payload": "{\"Value\":7}"}
model = json.model_validate(wire)
assert model.payload.value == 7, model.payload
assert model.model_dump(by_alias=True, mode="json") == wire, model.model_dump(by_alias=True, mode="json")
`)
	})

	t.Run("tbg discriminator aliases and omission", func(t *testing.T) {
		defaultNull := "null"
		defaultZero := "0"
		base := &types.ClassInfo{
			Name: "TBGEncounterDB", Namespace: "MX", IsAbstract: true, JsonConverter: "TBGEncounterDBConverter",
			Fields: []types.FieldInfo{
				{Name: "Type", Type: "int", Modifiers: []string{"public"}, JsonName: stringPointer("type")},
				{Name: "OptionalNote", Type: "string?", Modifiers: []string{"public"}, DefaultValue: &defaultNull, JsonNullHandling: "Ignore"},
				{Name: "Count", Type: "int", Modifiers: []string{"public"}, DefaultValue: &defaultZero, JsonDefaultHandling: "IgnoreAndPopulate"},
			},
		}
		battle := &types.ClassInfo{
			Name: "TBGBattleEncounterDB", Namespace: "MX", BaseTypes: []string{"TBGEncounterDB"},
			Fields: []types.FieldInfo{{Name: "BattleId", Type: "int", Modifiers: []string{"public"}, JsonName: stringPointer("battle_id")}},
		}
		random := &types.ClassInfo{
			Name: "TBGRandomEncounterDB", Namespace: "MX", BaseTypes: []string{"TBGEncounterDB"},
			Fields: []types.FieldInfo{{Name: "RandomId", Type: "int", Modifiers: []string{"public"}, JsonName: stringPointer("random_id")}},
		}
		facility := &types.ClassInfo{
			Name: "TBGFacilityEncounterDB", Namespace: "MX", BaseTypes: []string{"TBGEncounterDB"},
			Fields: []types.FieldInfo{{Name: "FacilityId", Type: "int", Modifiers: []string{"public"}, JsonName: stringPointer("facility_id")}},
		}
		treasure := &types.ClassInfo{
			Name: "TBGTreasureBoxEncounterDB", Namespace: "MX", BaseTypes: []string{"TBGEncounterDB"},
			Fields: []types.FieldInfo{{Name: "TreasureId", Type: "int", Modifiers: []string{"public"}, JsonName: stringPointer("treasure_id")}},
		}
		holder := &types.ClassInfo{
			Name: "TBGHolder", Namespace: "MX",
			Fields: []types.FieldInfo{{Name: "Encounter", Type: "TBGEncounterDB", Modifiers: []string{"public"}, JsonConverter: "TBGEncounterDBConverter"}},
		}
		runPythonModelScenario(t, python, []*types.ClassInfo{base, battle, random, facility, treasure, holder}, `from models import (
    TBGBattleEncounterDB,
    TBGFacilityEncounterDB,
    TBGHolder,
    TBGRandomEncounterDB,
    TBGTreasureBoxEncounterDB,
)

cases = [
    (1, TBGBattleEncounterDB, "battle_id"),
    (2, TBGBattleEncounterDB, "battle_id"),
    (3, TBGRandomEncounterDB, "random_id"),
    (4, TBGFacilityEncounterDB, "facility_id"),
    (5, TBGTreasureBoxEncounterDB, "treasure_id"),
]
for discriminator, expected_type, identifier_name in cases:
    payload = {"type": discriminator, identifier_name: 100 + discriminator}
    wire = {"Encounter": payload}
    model = TBGHolder.model_validate(wire)
    assert isinstance(model.encounter.root, expected_type), model.encounter.root
    assert model.model_dump(by_alias=True, mode="json") == wire, model.model_dump(by_alias=True, mode="json")
`)
	})
}

func requirePydanticV2(t *testing.T) (python, pythonVersion, pydanticVersion string) {
	t.Helper()
	python, err := exec.LookPath("python")
	if err != nil {
		t.Skip("Pydantic runtime test skipped: python executable is not available")
	}
	cmd := exec.Command(python, "-c", "import platform, pydantic; print(platform.python_version()); print(pydantic.__version__)")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Skipf("Pydantic runtime test skipped: cannot import pydantic: %v\n%s", err, output)
	}
	versions := strings.Fields(string(output))
	if len(versions) != 2 {
		t.Skipf("Pydantic runtime test skipped: unexpected version output %q", output)
	}
	pythonVersion, pydanticVersion = versions[0], versions[1]
	if strings.SplitN(pydanticVersion, ".", 2)[0] != "2" {
		t.Skipf("Pydantic runtime test skipped: installed version is %s, need major version 2", pydanticVersion)
	}
	return python, pythonVersion, pydanticVersion
}

func runPythonModelScenario(t *testing.T, python string, classes []*types.ClassInfo, scenario string) {
	t.Helper()

	registry := types.NewRegistry()
	for _, class := range classes {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}
	artifacts, err := generateClasses(classes, registry)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	var models []byte
	for _, artifact := range artifacts {
		if artifact.Path == "models.py" {
			models = artifact.Content
			break
		}
	}
	if models == nil {
		t.Fatal("Generate() did not emit models.py")
	}

	dir := t.TempDir()
	modelsPath := filepath.Join(dir, "models.py")
	if err := os.WriteFile(modelsPath, models, 0o600); err != nil {
		t.Fatalf("write models.py: %v", err)
	}
	scenarioPath := filepath.Join(dir, "scenario.py")
	if err := os.WriteFile(scenarioPath, []byte(scenario), 0o600); err != nil {
		t.Fatalf("write scenario.py: %v", err)
	}
	cmd := exec.Command(python, scenarioPath)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Python runtime scenario failed: %v\n%s", err, output)
	}
}

func requirePythonSyntax(t *testing.T, source []byte) {
	t.Helper()
	python, err := exec.LookPath("python")
	if err != nil {
		t.Skip("python executable is not available")
	}
	path := filepath.Join(t.TempDir(), "models.py")
	if err := os.WriteFile(path, source, 0o600); err != nil {
		t.Fatalf("write models.py: %v", err)
	}
	cmd := exec.Command(python, "-m", "py_compile", path)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python -m py_compile %s: %v\n%s", path, err, output)
	}
}

func stringPointer(value string) *string { return &value }

func mapperFromRegistry(t *testing.T, registry *types.Registry) *Mapper {
	t.Helper()
	return NewMapper(mustSchema(t, registry.GetAllClasses(), registry))
}

func mustSchema(t *testing.T, classes []*types.ClassInfo, registry *types.Registry) *types.Schema {
	t.Helper()
	schema, err := types.BuildSchema(classes, registry)
	if err != nil {
		t.Fatalf("BuildSchema() error = %v", err)
	}
	return schema
}

func generateClasses(classes []*types.ClassInfo, registry *types.Registry) ([]generator.Artifact, error) {
	schema, err := types.BuildSchema(classes, registry)
	if err != nil {
		return nil, err
	}
	return New().Generate(schema)
}

func artifactByPath(t *testing.T, artifacts []generator.Artifact, path string) string {
	t.Helper()
	for _, artifact := range artifacts {
		if artifact.Path == path {
			return string(artifact.Content)
		}
	}
	t.Fatalf("artifact %q not found in %#v", path, artifacts)
	return ""
}
