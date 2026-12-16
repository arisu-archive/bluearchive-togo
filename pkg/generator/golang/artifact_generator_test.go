package golang

import (
	"reflect"
	"strings"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

func TestGoGeneratorProducesExistingArtifacts(t *testing.T) {
	t.Parallel()

	registry := types.NewRegistry()
	account := &types.ClassInfo{
		Name:      "AccountInfo",
		Namespace: "MX.NetworkProtocol",
		Properties: []types.PropertyInfo{
			{Name: "UserId", Type: "long", Modifiers: []string{"public"}, HasGetter: true},
		},
	}
	zeta := &types.ClassInfo{
		Name:      "ZetaInfo",
		Namespace: "MX.NetworkProtocol",
		Properties: []types.PropertyInfo{
			{Name: "UserId", Type: "long", Modifiers: []string{"public"}, HasGetter: true},
		},
	}
	empty := &types.ClassInfo{Name: "EmptyInfo", Namespace: "MX.NetworkProtocol"}
	for _, class := range []*types.ClassInfo{account, zeta, empty} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("register %s: %v", class.Name, err)
		}
	}

	schema, err := types.BuildSchema([]*types.ClassInfo{zeta, empty, account}, registry)
	if err != nil {
		t.Fatalf("BuildSchema() error = %v", err)
	}
	b := New(Config{PackageName: "networkprotocol"})
	artifacts, err := b.Generate(schema)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if got, want := b.Name(), "go"; got != want {
		t.Fatalf("Name() = %q, want %q", got, want)
	}
	if got, want := len(artifacts), 4; got != want {
		t.Fatalf("len(artifacts) = %d, want %d", got, want)
	}

	paths := []string{"unity_types.go", "mx_types.go", "AccountInfo.go", "ZetaInfo.go"}
	for i, want := range paths {
		if got := artifacts[i].Path; got != want {
			t.Errorf("artifacts[%d].Path = %q, want %q", i, got, want)
		}
	}

	if got, want := string(artifacts[0].Content), GetUnityTypesFile("networkprotocol"); got != want {
		t.Error("unity_types.go content differs from helper output")
	}
	if got, want := string(artifacts[1].Content), GetMxTypesFile("networkprotocol"); got != want {
		t.Error("mx_types.go content differs from helper output")
	}
	for _, artifact := range artifacts[2:] {
		if !strings.Contains(string(artifact.Content), "UserId int64") {
			t.Errorf("%s does not contain mapped UserId field", artifact.Path)
		}
	}
}

func TestGoGeneratorDoesNotMutateSharedClassMetadata(t *testing.T) {
	t.Parallel()

	newBase := func() *types.ClassInfo {
		return &types.ClassInfo{
			Name: "TBGEncounterDB", Namespace: "MX.TableBoard",
			IsAbstract: true, JsonConverter: "TBGEncounterDBConverter",
			Properties: []types.PropertyInfo{
				{Name: "RewardUniqueIdByIndex", Type: "Dictionary<int, long>", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true},
				{Name: "EncounterId", Type: "long", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true},
			},
		}
	}
	newBattle := func() *types.ClassInfo {
		return &types.ClassInfo{Name: "TBGBattleEncounterDB", Namespace: "MX.TableBoard", BaseTypes: []string{"TBGEncounterDB"}}
	}

	base := newBase()
	battle := newBattle()
	registry := types.NewRegistry()
	for _, class := range []*types.ClassInfo{base, battle} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("register generator class %s: %v", class.Name, err)
		}
	}
	schema, err := types.BuildSchema([]*types.ClassInfo{base, battle}, registry)
	if err != nil {
		t.Fatalf("BuildSchema() error = %v", err)
	}
	artifacts, err := New(Config{PackageName: "tableboard"}).Generate(schema)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	if !reflect.DeepEqual(base, newBase()) {
		t.Errorf("Generate() mutated caller class metadata\ngot:  %#v\nwant: %#v", base, newBase())
	}
	registered, ok := registry.Lookup("MX.TableBoard.TBGEncounterDB")
	if !ok {
		t.Fatal("registry no longer contains MX.TableBoard.TBGEncounterDB")
	}
	if !reflect.DeepEqual(registered, newBase()) {
		t.Errorf("Generate() mutated registry class metadata\ngot:  %#v\nwant: %#v", registered, newBase())
	}

	for _, artifact := range artifacts {
		if artifact.Path == "TBGEncounterDB.go" {
			if got := string(artifact.Content); !strings.Contains(got, "type TBGEncounterDB struct") ||
				!strings.Contains(got, "type TBGEncounterDBPoly struct") {
				t.Errorf("TBGEncounterDB.go is missing normalized base or polymorphic wrapper\n%s", got)
			}
			return
		}
	}
	t.Fatal("Generate() did not emit TBGEncounterDB.go")
}

func TestGoGeneratorConsumesSharedPolymorphicSpec(t *testing.T) {
	t.Parallel()

	base := &types.ClassInfo{
		Name:          "TBGEncounterDB",
		Namespace:     "MX.TableBoard",
		IsAbstract:    true,
		JsonConverter: "TBGEncounterDBConverter",
		Fields: []types.FieldInfo{
			{Name: "EncounterId", Type: "long", Modifiers: []string{"public"}},
		},
	}
	battle := &types.ClassInfo{
		Name:      "TBGBattleEncounterDB",
		Namespace: "MX.TableBoard",
		BaseTypes: []string{"TBGEncounterDB"},
	}
	registry := types.NewRegistry()
	for _, class := range []*types.ClassInfo{base, battle} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}
	schema, err := types.BuildSchema([]*types.ClassInfo{base, battle}, registry)
	if err != nil {
		t.Fatalf("BuildSchema() error = %v", err)
	}
	for _, declaration := range schema.Declarations {
		if declaration.Name == base.Name {
			declaration.Polymorphic = &types.PolymorphicSpec{Cases: []types.PolymorphicCase{
				{ClassName: battle.Name, Discriminators: []int{42}},
			}}
		}
	}
	artifacts, err := New(Config{PackageName: "tableboard"}).Generate(schema)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	content := artifactContent(t, artifacts, "TBGEncounterDB.go")
	if !strings.Contains(content, "case 42:") {
		t.Errorf("TBGEncounterDB.go does not use the shared discriminator\n%s", content)
	}
	if strings.Contains(content, "case 1, 2:") {
		t.Errorf("TBGEncounterDB.go recomputed legacy discriminators\n%s", content)
	}
}

func TestGeneratorPreservesExplicitIncludeAgainstGlobalOmit(t *testing.T) {
	t.Parallel()

	defaultValue := "0"
	class := &types.ClassInfo{
		Name: "Counter",
		Fields: []types.FieldInfo{
			{
				Name:                "Count",
				Type:                "int",
				Modifiers:           []string{"public"},
				DefaultValue:        &defaultValue,
				JsonDefaultHandling: "Include",
			},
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
	artifacts, err := New(Config{PackageName: "models", OmitEmpty: true, OmitZero: true}).Generate(schema)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	content := artifactContent(t, artifacts, "Counter.go")
	if !strings.Contains(content, "Count int32\n") {
		t.Errorf("Counter.go does not preserve explicit Include\n%s", content)
	}
	if strings.Contains(content, "CounterCountDefault") || strings.Contains(content, "omitempty") || strings.Contains(content, "omitzero") {
		t.Errorf("Counter.go applies omission/default wrappers despite explicit Include\n%s", content)
	}
}

func TestGeneratorPreservesPrivateJsonPropertyWireName(t *testing.T) {
	t.Parallel()

	class := &types.ClassInfo{
		Name: "Payload",
		Fields: []types.FieldInfo{
			{
				Name:      "RawValue",
				Type:      "long",
				Modifiers: []string{"private"},
				Tags:      []string{"JsonProperty"},
			},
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
	artifacts, err := New(Config{PackageName: "models"}).Generate(schema)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	content := artifactContent(t, artifacts, "Payload.go")
	if !strings.Contains(content, "RawValue int64 `json:\"rawValue\"`") {
		t.Errorf("Payload.go does not preserve the private member's wire name\n%s", content)
	}
}

func TestGeneratorPreservesMappedStringEnumMetadata(t *testing.T) {
	t.Parallel()

	mode := &types.ClassInfo{
		Name:          "Mode",
		Namespace:     "External",
		IsEnum:        true,
		JsonConverter: "StringEnumConverter",
		EnumValues:    []types.EnumValue{{Name: "Idle"}, {Name: "Active"}},
	}
	holder := &types.ClassInfo{
		Name:      "Holder",
		Namespace: "Root",
		Fields: []types.FieldInfo{
			{Name: "Mode", Type: "Mode", Modifiers: []string{"public"}},
		},
	}
	registry := types.NewRegistry()
	for _, class := range []*types.ClassInfo{mode, holder} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}
	schema, err := types.BuildSchema([]*types.ClassInfo{holder}, registry)
	if err != nil {
		t.Fatalf("BuildSchema() error = %v", err)
	}
	artifacts, err := New(Config{
		PackageName:       "models",
		NamespaceMappings: map[string]string{"External": "example/external"},
		OmitZero:          true,
	}).Generate(schema)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	content := artifactContent(t, artifacts, "Holder.go")
	for _, want := range []string{
		"Mode HolderModeDefault `json:\",omitzero\"`",
		"type HolderModeDefault external.Mode",
		"return s == HolderModeDefault(\"Idle\")",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("Holder.go does not contain %q\n%s", want, content)
		}
	}
}

func TestGeneratorUsesNormalizedGenericTypeExpressions(t *testing.T) {
	t.Parallel()

	role := &types.ClassInfo{Name: "角色", Namespace: "Root"}
	container := &types.ClassInfo{Name: "容器", Namespace: "Root"}
	holder := &types.ClassInfo{
		Name:      "Holder",
		Namespace: "Root",
		Fields: []types.FieldInfo{
			{Name: "Roles", Type: "List < 角色 >", Modifiers: []string{"public"}},
			{Name: "Box", Type: "容器 < 角色 >", Modifiers: []string{"public"}},
		},
	}
	registry := types.NewRegistry()
	for _, class := range []*types.ClassInfo{role, container, holder} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}
	schema, err := types.BuildSchema([]*types.ClassInfo{holder}, registry)
	if err != nil {
		t.Fatalf("BuildSchema() error = %v", err)
	}
	artifacts, err := New(Config{PackageName: "models"}).Generate(schema)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	content := artifactContent(t, artifacts, "Holder.go")
	for _, want := range []string{"Roles []*角色", "Box *容器"} {
		if !strings.Contains(content, want) {
			t.Errorf("Holder.go does not contain %q\n%s", want, content)
		}
	}
}
