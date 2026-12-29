package python_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/internal/artifact"
	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/python"
	"github.com/arisu-archive/bluearchive-togo/internal/schema"
)

func TestGeneratorNormalizesIdentifiersAndEnumMembers(t *testing.T) {
	t.Parallel()

	registry := csharp.NewRegistry()
	enumClass := &csharp.ClassInfo{
		Name: "SampleEnum", Namespace: "MX", IsEnum: true,
		EnumValues: []csharp.EnumValue{
			{Name: "None"},
			{Name: "Active"},
			{Name: "9-Lives"},
			{Name: "@@@"},
		},
	}
	modelClass := &csharp.ClassInfo{
		Name: "SampleModel", Namespace: "MX",
		Fields: []csharp.FieldInfo{
			{Name: "UserId", Type: "int", Modifiers: []string{"public"}},
			{Name: "TBGObjectType", Type: "int", Modifiers: []string{"public"}},
			{Name: "class", Type: "int", Modifiers: []string{"public"}},
			{Name: "9-lives", Type: "int", Modifiers: []string{"public"}},
			{Name: "@@@", Type: "int", Modifiers: []string{"public"}},
		},
	}
	for _, class := range []*csharp.ClassInfo{enumClass, modelClass} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	artifacts, err := generateClasses([]*csharp.ClassInfo{enumClass, modelClass}, registry)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	models := artifactByPath(t, artifacts, "models.py")
	for _, want := range []string{
		"    None_ = 0",
		"    Active = 1",
		"    Value_9_Lives = 2",
		"    ___ = 3",
		`    user_id: int = Field(alias="UserId")`,
		`    tbg_object_type: int = Field(alias="TBGObjectType")`,
		`    class_: int = Field(alias="class")`,
		`    field_9_lives: int = Field(alias="9-lives")`,
		`    field: int = Field(alias="@@@")`,
	} {
		if !strings.Contains(models, want) {
			t.Errorf("models.py does not contain %q\n%s", want, models)
		}
	}
}

func TestGeneratorConsumesNormalizedSchema(t *testing.T) {
	t.Parallel()

	class := &csharp.ClassInfo{
		Name:      "Account",
		Namespace: "MX",
		Fields: []csharp.FieldInfo{
			{Name: "DisplayName", Type: "string", Modifiers: []string{"public"}},
		},
	}
	registry := csharp.NewRegistry()
	if err := registry.Register(class); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	built, err := schema.Build([]*csharp.ClassInfo{class}, registry)
	if err != nil {
		t.Fatalf("schema.Build() error = %v", err)
	}

	class.Fields[0].Name = "MutatedAfterNormalization"
	artifacts, err := python.New().Generate(built)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	models := artifactByPath(t, artifacts, "models.py")
	if !strings.Contains(models, "display_name: str") {
		t.Errorf("models.py does not contain normalized field\n%s", models)
	}
	if strings.Contains(models, "mutated_after_normalization") {
		t.Errorf("models.py used parser metadata mutated after schema.Build()\n%s", models)
	}
}

func TestGeneratorRejectsNilSchemaAndHandlesEmptySchema(t *testing.T) {
	t.Parallel()

	if _, err := python.New().Generate(nil); err == nil {
		t.Fatal("Generate(nil) error = nil, want non-nil")
	}
	artifacts, err := python.New().Generate(&schema.Schema{})
	if err != nil {
		t.Fatalf("Generate(empty) error = %v", err)
	}
	if got, want := artifactByPath(t, artifacts, "__init__.py"), "__all__ = []\n"; got != want {
		t.Errorf("__init__.py = %q, want %q", got, want)
	}
}

func TestMapperMapsCSharpTypesRecursively(t *testing.T) {
	t.Parallel()

	registry := csharp.NewRegistry()
	if err := registry.Register(&csharp.ClassInfo{Name: "AccountInfo", Namespace: "MX"}); err != nil {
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
			t.Parallel()
			got, err := mapper.MapType(tc.input, csharp.Scope{Namespace: "MX", Class: "Holder"})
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

	mapper := mapperFromRegistry(t, csharp.NewRegistry())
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
			t.Parallel()
			_, err := mapper.MapType(tc.input, csharp.Scope{Namespace: "MX", Class: "Holder"})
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

	mapper := mapperFromRegistry(t, csharp.NewRegistry())
	cases := map[string]string{
		"null":        "None",
		"true":        "True",
		"false":       "False",
		"42":          "42",
		"1.5f":        "1.5",
		`"hello"`:     `"hello"`,
		"Mode.Active": "Mode.Active",
		"Mode.None":   "Mode.None_",
	}

	for input, want := range cases {
		t.Run(input, func(t *testing.T) {
			t.Parallel()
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

	mapper := mapperFromRegistry(t, csharp.NewRegistry())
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
			t.Parallel()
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

func TestMapperRejectsUnsupportedAndInvalidDefaultLiterals(t *testing.T) {
	t.Parallel()

	mapper := mapperFromRegistry(t, csharp.NewRegistry())
	for _, input := range []string{"typeof(int)", "1.0u", "1e3ul", "0x", "0b2", "1__0", "1e9999"} {
		t.Run(input, func(t *testing.T) {
			t.Parallel()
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

	registry, selected := buildPydanticAccountFixtures(t)
	gen := python.New()
	if got, want := gen.Name(), "python"; got != want {
		t.Fatalf("Name() = %q, want %q", got, want)
	}
	artifacts, err := gen.Generate(mustSchema(t, selected, registry))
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

	assertPydanticAccountModels(t, string(artifacts[0].Content))
	if want := "from .models import AccountInfo, DisplayMode, Mode"; !strings.Contains(string(artifacts[1].Content), want) {
		t.Errorf("__init__.py does not contain %q\n%s", want, string(artifacts[1].Content))
	}
}

func buildPydanticAccountFixtures(t *testing.T) (*csharp.Registry, []*csharp.ClassInfo) {
	t.Helper()
	registry := csharp.NewRegistry()
	mode := &csharp.ClassInfo{
		Name: "Mode", Namespace: "MX", IsEnum: true,
		EnumValues: []csharp.EnumValue{{Name: "None"}, {Name: "Active"}},
	}
	displayMode := &csharp.ClassInfo{
		Name: "DisplayMode", Namespace: "MX", IsEnum: true, JsonConverter: "StringEnumConverter",
		EnumValues: []csharp.EnumValue{{Name: "None"}, {Name: "Active"}},
	}
	defaultMode := "Mode.None"
	defaultZero := "0"
	account := &csharp.ClassInfo{
		Name: "AccountInfo", Namespace: "MX",
		Properties: []csharp.PropertyInfo{
			{Name: "UserId", Type: "long", Modifiers: []string{"public"}, HasGetter: true, JsonName: stringPointer("user_id")},
			{Name: "Nickname", Type: "string?", Modifiers: []string{"public"}, HasGetter: true},
			{Name: "Mode", Type: "Mode", Modifiers: []string{"public"}, HasGetter: true},
			{Name: "DefaultMode", Type: "Mode", Modifiers: []string{"public"}, HasGetter: true, DefaultValue: &defaultMode},
			{Name: "ModeName", Type: "Mode", Modifiers: []string{"public"}, HasGetter: true, DefaultValue: &defaultMode, JsonConverter: "StringEnumConverter"},
			{Name: "Score", Type: "int", Modifiers: []string{"public"}, HasGetter: true, DefaultValue: &defaultZero, JsonNullHandling: "Ignore", JsonDefaultHandling: "IgnoreAndPopulate"},
		},
	}
	for _, class := range []*csharp.ClassInfo{mode, displayMode, account} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}
	return registry, []*csharp.ClassInfo{account, mode, displayMode}
}

func assertPydanticAccountModels(t *testing.T, models string) {
	t.Helper()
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
		t.Errorf("declaration indexes Mode=%d, AccountInfo=%d; want enum before model\n%s", modeIndex, accountIndex, models)
	}
}

func TestGeneratorOrdersBaseBeforeDerived(t *testing.T) {
	t.Parallel()

	registry := csharp.NewRegistry()
	base := &csharp.ClassInfo{Name: "ZBase", Namespace: "MX"}
	child := &csharp.ClassInfo{Name: "AChild", Namespace: "MX", BaseTypes: []string{"ZBase"}}
	registerAll(t, registry, base, child)

	artifacts, err := generateClasses([]*csharp.ClassInfo{child, base}, registry)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	models := string(artifacts[0].Content)
	baseIndex := strings.Index(models, "class ZBase(")
	childIndex := strings.Index(models, "class AChild(ZBase):")
	if baseIndex == -1 || childIndex == -1 || baseIndex >= childIndex {
		t.Errorf("ZBase index = %d, AChild index = %d; want base first\n%s", baseIndex, childIndex, models)
	}
}

func TestGeneratorPreservesMultipleInheritanceOrder(t *testing.T) {
	t.Parallel()

	registry := csharp.NewRegistry()
	zebra := &csharp.ClassInfo{Name: "ZebraBase", Namespace: "MX"}
	yankee := &csharp.ClassInfo{Name: "YankeeBase", Namespace: "MX"}
	child := &csharp.ClassInfo{Name: "AChild", Namespace: "MX", BaseTypes: []string{"ZebraBase", "YankeeBase"}}
	registerAll(t, registry, zebra, yankee, child)

	artifacts, err := generateClasses([]*csharp.ClassInfo{child, zebra, yankee}, registry)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	models := string(artifacts[0].Content)
	yankeeIndex := strings.Index(models, "class YankeeBase(")
	zebraIndex := strings.Index(models, "class ZebraBase(")
	childIndex := strings.Index(models, "class AChild(ZebraBase, YankeeBase):")
	if yankeeIndex == -1 || zebraIndex == -1 || childIndex == -1 || yankeeIndex >= zebraIndex || zebraIndex >= childIndex {
		t.Errorf("declaration indexes YankeeBase=%d, ZebraBase=%d, AChild=%d\n%s", yankeeIndex, zebraIndex, childIndex, models)
	}
}

func TestGeneratorSortsDynamicImportsAndDeclarations(t *testing.T) {
	t.Parallel()

	registry := csharp.NewRegistry()
	zeta := &csharp.ClassInfo{
		Name: "Zeta", Namespace: "MX",
		Fields: []csharp.FieldInfo{{Name: "When", Type: "DateTime", Modifiers: []string{"public"}}},
	}
	alpha := &csharp.ClassInfo{
		Name: "Alpha", Namespace: "MX",
		Fields: []csharp.FieldInfo{{Name: "Duration", Type: "TimeSpan", Modifiers: []string{"public"}}},
	}
	registerAll(t, registry, zeta, alpha)

	artifacts, err := generateClasses([]*csharp.ClassInfo{zeta, alpha}, registry)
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

	registry := csharp.NewRegistry()
	alpha := &csharp.ClassInfo{Name: "Alpha", Namespace: "MX", BaseTypes: []string{"Beta"}}
	beta := &csharp.ClassInfo{Name: "Beta", Namespace: "MX", BaseTypes: []string{"Alpha"}}
	registerAll(t, registry, alpha, beta)

	_, err := generateClasses([]*csharp.ClassInfo{beta, alpha}, registry)
	assertErrorContains(t, err, "inheritance cycle", "MX.Alpha", "MX.Beta")
}

func TestGeneratorRejectsNameCollisions(t *testing.T) {
	t.Parallel()

	t.Run("exported classes", func(t *testing.T) {
		t.Parallel()
		registry := csharp.NewRegistry()
		left := &csharp.ClassInfo{Name: "Shared", Namespace: "Left"}
		right := &csharp.ClassInfo{Name: "Shared", Namespace: "Right"}
		registerAll(t, registry, left, right)
		_, err := generateClasses([]*csharp.ClassInfo{left, right}, registry)
		assertErrorContains(t, err, "Shared", "Left.Shared", "Right.Shared")
	})

	t.Run("model members", func(t *testing.T) {
		t.Parallel()
		registry := csharp.NewRegistry()
		class := &csharp.ClassInfo{
			Name: "Collision", Namespace: "MX",
			Fields: []csharp.FieldInfo{
				{Name: "UserId", Type: "long", Modifiers: []string{"public"}},
				{Name: "user_id", Type: "long", Modifiers: []string{"public"}},
			},
		}
		registerAll(t, registry, class)
		_, err := generateClasses([]*csharp.ClassInfo{class}, registry)
		assertErrorContains(t, err, "Collision", "UserId", "user_id")
	})

	t.Run("enum members", func(t *testing.T) {
		t.Parallel()
		registry := csharp.NewRegistry()
		class := &csharp.ClassInfo{
			Name: "CollisionEnum", Namespace: "MX", IsEnum: true,
			EnumValues: []csharp.EnumValue{{Name: "None"}, {Name: "None_"}},
		}
		registerAll(t, registry, class)
		_, err := generateClasses([]*csharp.ClassInfo{class}, registry)
		assertErrorContains(t, err, "CollisionEnum", "None", "None_")
	})
}

func TestGeneratorRejectsReservedBindings(t *testing.T) {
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
			t.Parallel()
			registry := csharp.NewRegistry()
			class := &csharp.ClassInfo{Name: binding, Namespace: "MX"}
			registerAll(t, registry, class)
			_, err := generateClasses([]*csharp.ClassInfo{class}, registry)
			assertErrorContains(t, err, "reserved Python module binding", "MX."+binding, binding)
		})
	}
}

func TestGeneratorRejectsInvalidDeclarationNames(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"None", "9Lives", "Bad-Name"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			registry := csharp.NewRegistry()
			class := &csharp.ClassInfo{Name: name, Namespace: "MX"}
			registerAll(t, registry, class)
			_, err := generateClasses([]*csharp.ClassInfo{class}, registry)
			assertErrorContains(t, err, "invalid Python declaration identifier", "MX."+name, name)
		})
	}
}

func TestGeneratorAliasesJSONImportWhenClassNamedJSON(t *testing.T) {
	t.Parallel()

	registry := csharp.NewRegistry()
	class := &csharp.ClassInfo{
		Name: "json", Namespace: "MX",
		Fields: []csharp.FieldInfo{{
			Name: "Payload", Type: "Dictionary<string, int>", Modifiers: []string{"public"}, JsonConverter: "JsonStringConverter",
		}},
	}
	registerAll(t, registry, class)
	artifacts, err := generateClasses([]*csharp.ClassInfo{class}, registry)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	assertContainsAll(t, string(artifacts[0].Content),
		"import json as _json",
		"return _json.loads(value) if isinstance(value, str) else value",
		`return _json.dumps(payload, separators=(",", ":"))`,
		"class json(_ArchiveModel):",
	)
}

func TestGeneratorNumericEnumAutoIncrementAndInvalidRejection(t *testing.T) {
	t.Parallel()

	registry := csharp.NewRegistry()
	valid := &csharp.ClassInfo{
		Name: "Numbered", Namespace: "MX", IsEnum: true,
		EnumValues: []csharp.EnumValue{{Name: "First", Value: "0x10"}, {Name: "Second"}, {Name: "Third", Value: "20"}, {Name: "Fourth"}},
	}
	invalid := &csharp.ClassInfo{
		Name: "Broken", Namespace: "MX", IsEnum: true,
		EnumValues: []csharp.EnumValue{{Name: "Bad", Value: "Success"}},
	}
	registerAll(t, registry, valid, invalid)

	artifacts, err := generateClasses([]*csharp.ClassInfo{valid}, registry)
	if err != nil {
		t.Fatalf("Generate(Numbered) error = %v", err)
	}
	assertContainsAll(t, string(artifacts[0].Content),
		"    First = 16", "    Second = 17", "    Third = 20", "    Fourth = 21",
	)
	_, err = generateClasses([]*csharp.ClassInfo{invalid}, registry)
	assertErrorContains(t, err, "Broken", "Bad", "Success")
}

func TestGeneratorSpecialFieldMethodsUseSafePythonNames(t *testing.T) {
	t.Parallel()

	registry := csharp.NewRegistry()
	hexLocation := &csharp.ClassInfo{Name: "HexLocation"}
	holder := &csharp.ClassInfo{
		Name: "Holder",
		Fields: []csharp.FieldInfo{
			{Name: "class", Type: "Vector2", Modifiers: []string{"public"}, JsonConverter: "VectorConverter"},
			{Name: "from", Type: "HexLocation", Modifiers: []string{"public"}, JsonConverter: "TBGHexLocationConverter"},
			{Name: "yield", Type: "Dictionary<string, int>", Modifiers: []string{"public"}, JsonConverter: "JsonStringConverter"},
		},
	}
	registerAll(t, registry, hexLocation, holder)
	artifacts, err := generateClasses([]*csharp.ClassInfo{hexLocation, holder}, registry)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	assertContainsAll(t, string(artifacts[0].Content),
		`class_: Vector2 = Field(alias="class")`,
		`@field_validator("class_", mode="before")`,
		`from_: HexLocation = Field(alias="from")`,
		`@field_serializer("from_")`,
		`yield_: dict[str, int] = Field(alias="yield")`,
		`@field_serializer("yield_")`,
	)
}

func TestGeneratorEmitsSpecialConverters(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		classes  []*csharp.ClassInfo
		contains []string
	}{
		{
			name:    "kill log collection",
			classes: []*csharp.ClassInfo{{Name: "KillLogCollection", JsonConverter: "KillLogCollectionConverter"}},
			contains: []string{
				"class KillLogCollection(RootModel[list[KillLog]]):",
				`return [{"Frame": frame, "EntityId": {"UniqueId": int(key)}} for key, frame in value.items()]`,
				"str(item.entity_id.unique_id): item.frame",
				"if item.entity_id is not None",
			},
		},
		{
			name: "vector3 field",
			classes: []*csharp.ClassInfo{{
				Name:   "Holder",
				Fields: []csharp.FieldInfo{{Name: "Rotate", Type: "Vector3", Modifiers: []string{"public"}, JsonConverter: "VectorConverter"}},
			}},
			contains: []string{
				`@field_validator("rotate", mode="before")`,
				`return {"X": value[0], "Y": value[1], "Z": value[2]}`,
				"return [value.x, value.y, value.z]",
			},
		},
		{
			name: "vector4 field",
			classes: []*csharp.ClassInfo{{
				Name:   "Holder",
				Fields: []csharp.FieldInfo{{Name: "Bounds", Type: "Vector4", Modifiers: []string{"public"}, JsonConverter: "VectorConverter"}},
			}},
			contains: []string{
				"if isinstance(value, (list, tuple)) and len(value) == 4:",
				`return {"X": value[0], "Y": value[1], "Z": value[2], "W": value[3]}`,
				"return [value.x, value.y, value.z, value.w]",
			},
		},
		{
			name: "hex location field",
			classes: []*csharp.ClassInfo{
				{Name: "HexLocation", Fields: []csharp.FieldInfo{
					{Name: "X", Type: "int", Modifiers: []string{"public"}},
					{Name: "Y", Type: "int", Modifiers: []string{"public"}},
					{Name: "Z", Type: "int", Modifiers: []string{"public"}},
				}},
				{Name: "Holder", Fields: []csharp.FieldInfo{{Name: "Location", Type: "HexLocation", Modifiers: []string{"public"}, JsonConverter: "TBGHexLocationConverter"}}},
			},
			contains: []string{
				"def _validate_location",
				`parts = [part.strip() for part in value.split(",")]`,
				`return f"{value.x},{value.y},{value.z}"`,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			registry := csharp.NewRegistry()
			registerAll(t, registry, test.classes...)
			artifacts, err := generateClasses(test.classes, registry)
			if err != nil {
				t.Fatalf("Generate() error = %v", err)
			}
			assertContainsAll(t, string(artifacts[0].Content), test.contains...)
		})
	}
}

func TestGeneratorEmitsTBGPolymorphism(t *testing.T) {
	t.Parallel()

	base := &csharp.ClassInfo{
		Name: "TBGEncounterDB", Namespace: "MX", JsonConverter: "TBGEncounterDBConverter",
		Fields: []csharp.FieldInfo{{Name: "RewardUniqueIdByIndex", Type: "Dictionary<string, int>", Modifiers: []string{"public"}}},
	}
	battle := &csharp.ClassInfo{Name: "TBGBattleEncounterDB", Namespace: "MX", BaseTypes: []string{"TBGEncounterDB"}}
	random := &csharp.ClassInfo{Name: "TBGRandomEncounterDB", Namespace: "MX", BaseTypes: []string{"TBGEncounterDB"}}
	facility := &csharp.ClassInfo{Name: "TBGFacilityEncounterDB", Namespace: "MX", BaseTypes: []string{"TBGEncounterDB"}}
	treasure := &csharp.ClassInfo{Name: "TBGTreasureBoxEncounterDB", Namespace: "MX", BaseTypes: []string{"TBGEncounterDB"}}
	unselected := &csharp.ClassInfo{Name: "TBGUnusedEncounterDB", Namespace: "MX", BaseTypes: []string{"TBGEncounterDB"}}
	holder := &csharp.ClassInfo{
		Name: "Holder", Namespace: "MX",
		Fields: []csharp.FieldInfo{{Name: "Encounter", Type: "TBGEncounterDB", Modifiers: []string{"public"}, JsonConverter: "TBGEncounterDBConverter"}},
	}
	selected := []*csharp.ClassInfo{holder, treasure, facility, random, battle, base}
	registry := csharp.NewRegistry()
	registerAll(t, registry, append(append([]*csharp.ClassInfo(nil), selected...), unselected)...)

	artifacts, err := generateClasses(selected, registry)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	models := string(artifacts[0].Content)
	assertContainsAll(t, models,
		"class TBGEncounterDB(_ArchiveModel):",
		`@field_validator("reward_unique_id_by_index", mode="before")`,
		"class TBGEncounterDBPoly(RootModel[TBGBattleEncounterDB | TBGFacilityEncounterDB | TBGRandomEncounterDB | TBGTreasureBoxEncounterDB]):",
		"1: TBGBattleEncounterDB,",
		"5: TBGTreasureBoxEncounterDB,",
		`encounter: TBGEncounterDBPoly = Field(alias="Encounter")`,
		"TBGEncounterDBPoly.model_rebuild()",
	)
	if strings.Contains(models, "TBGUnusedEncounterDB") {
		t.Errorf("models.py unexpectedly contains unselected direct subclass\n%s", models)
	}
	again, err := generateClasses([]*csharp.ClassInfo{base, battle, facility, random, treasure, holder}, registry)
	if err != nil {
		t.Fatalf("second Generate() error = %v", err)
	}
	if !reflect.DeepEqual(again, artifacts) {
		t.Error("special-converter artifacts are nondeterministic")
	}
}

func TestGeneratorRejectsUnsupportedClassConverter(t *testing.T) {
	t.Parallel()

	registry := csharp.NewRegistry()
	class := &csharp.ClassInfo{
		Name: "Holder", Namespace: "MX", JsonConverter: "MysteryConverter",
		Fields: []csharp.FieldInfo{{Name: "Value", Type: "int", Modifiers: []string{"public"}}},
	}
	registerAll(t, registry, class)
	_, err := generateClasses([]*csharp.ClassInfo{class}, registry)
	assertErrorContains(t, err, "unsupported JsonConverter", "MysteryConverter", "MX.Holder")
}

func TestGeneratorRejectsUnsupportedFieldConverters(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		field         csharp.FieldInfo
		extraClasses  []*csharp.ClassInfo
		wantFragments []string
	}{
		{
			name:          "vector target",
			field:         csharp.FieldInfo{Name: "Rotate", Type: "float", Modifiers: []string{"public"}, JsonConverter: "VectorConverter"},
			wantFragments: []string{"VectorConverter", "Holder.Rotate", "float", "Vector2/Vector3/Vector4"},
		},
		{
			name:          "hex target",
			field:         csharp.FieldInfo{Name: "Location", Type: "Vector3", Modifiers: []string{"public"}, JsonConverter: "TBGHexLocationConverter"},
			wantFragments: []string{"TBGHexLocationConverter", "Holder.Location", "Vector3", "HexLocation"},
		},
		{
			name:          "unknown converter",
			field:         csharp.FieldInfo{Name: "Payload", Type: "int", Modifiers: []string{"public"}, JsonConverter: "MysteryConverter"},
			wantFragments: []string{"unsupported JsonConverter", "MysteryConverter", "Holder.Payload"},
		},
		{
			name:          "polymorphic wrapper unavailable",
			field:         csharp.FieldInfo{Name: "Encounter", Type: "TBGEncounterDB", Modifiers: []string{"public"}, JsonConverter: "TBGEncounterDBConverter"},
			extraClasses:  []*csharp.ClassInfo{{Name: "TBGEncounterDB", JsonConverter: "TBGEncounterDBConverter"}},
			wantFragments: []string{"TBGEncounterDBConverter", "Holder.Encounter", "TBGEncounterDBPoly", "unavailable"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			registry := csharp.NewRegistry()
			holder := &csharp.ClassInfo{Name: "Holder", Fields: []csharp.FieldInfo{test.field}}
			registerAll(t, registry, append(test.extraClasses, holder)...)
			_, err := generateClasses([]*csharp.ClassInfo{holder}, registry)
			assertErrorContains(t, err, test.wantFragments...)
		})
	}
}

func registerAll(t *testing.T, registry *csharp.Registry, classes ...*csharp.ClassInfo) {
	t.Helper()
	for _, class := range classes {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}
}

func assertContainsAll(t *testing.T, content string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(content, want) {
			t.Errorf("content does not contain %q\n%s", want, content)
		}
	}
}

func assertErrorContains(t *testing.T, err error, wants ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error containing %v, got nil", wants)
	}
	for _, want := range wants {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want it to contain %q", err, want)
		}
	}
}

func stringPointer(value string) *string { return &value }

func mapperFromRegistry(t *testing.T, registry *csharp.Registry) *python.Mapper {
	t.Helper()
	return python.NewMapper(mustSchema(t, registry.GetAllClasses(), registry))
}

func mustSchema(t *testing.T, classes []*csharp.ClassInfo, registry *csharp.Registry) *schema.Schema {
	t.Helper()
	built, err := schema.Build(classes, registry)
	if err != nil {
		t.Fatalf("schema.Build() error = %v", err)
	}
	return built
}

func generateClasses(classes []*csharp.ClassInfo, registry *csharp.Registry) ([]artifact.Artifact, error) {
	built, err := schema.Build(classes, registry)
	if err != nil {
		return nil, err
	}
	return python.New().Generate(built)
}

func artifactByPath(t *testing.T, artifacts []artifact.Artifact, path string) string {
	t.Helper()
	for _, item := range artifacts {
		if item.Path == path {
			return string(item.Content)
		}
	}
	t.Fatalf("artifact %q not found in %#v", path, artifacts)
	return ""
}
