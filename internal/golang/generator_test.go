package golang_test

import (
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/internal/artifact"
	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/golang"
	"github.com/arisu-archive/bluearchive-togo/internal/schema"
)

func TestGoGeneratorProducesExistingArtifacts(t *testing.T) {
	t.Parallel()

	registry := csharp.NewRegistry()
	account := &csharp.ClassInfo{
		Name:      "AccountInfo",
		Namespace: "MX.NetworkProtocol",
		Properties: []csharp.PropertyInfo{
			{Name: "UserId", Type: "long", Modifiers: []string{"public"}, HasGetter: true},
		},
	}
	zeta := &csharp.ClassInfo{
		Name:      "ZetaInfo",
		Namespace: "MX.NetworkProtocol",
		Properties: []csharp.PropertyInfo{
			{Name: "UserId", Type: "long", Modifiers: []string{"public"}, HasGetter: true},
		},
	}
	empty := &csharp.ClassInfo{Name: "EmptyInfo", Namespace: "MX.NetworkProtocol"}
	for _, class := range []*csharp.ClassInfo{account, zeta, empty} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("register %s: %v", class.Name, err)
		}
	}

	built, err := schema.Build([]*csharp.ClassInfo{zeta, empty, account}, registry)
	if err != nil {
		t.Fatalf("schema.Build() error = %v", err)
	}
	gen := golang.New(golang.Config{PackageName: "networkprotocol"})
	artifacts, err := gen.Generate(built)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if got, want := gen.Name(), "go"; got != want {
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

	if got, want := string(artifacts[0].Content), golang.GetUnityTypesFile("networkprotocol"); got != want {
		t.Error("unity_types.go content differs from helper output")
	}
	if got, want := string(artifacts[1].Content), golang.GetMxTypesFile("networkprotocol"); got != want {
		t.Error("mx_types.go content differs from helper output")
	}
	for _, item := range artifacts[2:] {
		if !strings.Contains(string(item.Content), "UserId int64") {
			t.Errorf("%s does not contain mapped UserId field", item.Path)
		}
	}
}

func TestGoGeneratorDoesNotMutateSharedClassMetadata(t *testing.T) {
	t.Parallel()

	newBase := func() *csharp.ClassInfo {
		return &csharp.ClassInfo{
			Name: "TBGEncounterDB", Namespace: "MX.TableBoard",
			IsAbstract: true, JsonConverter: "TBGEncounterDBConverter",
			Properties: []csharp.PropertyInfo{
				{Name: "RewardUniqueIdByIndex", Type: "Dictionary<int, long>", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true},
				{Name: "EncounterId", Type: "long", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true},
			},
		}
	}
	newBattle := func() *csharp.ClassInfo {
		return &csharp.ClassInfo{Name: "TBGBattleEncounterDB", Namespace: "MX.TableBoard", BaseTypes: []string{"TBGEncounterDB"}}
	}

	base := newBase()
	battle := newBattle()
	registry := csharp.NewRegistry()
	for _, class := range []*csharp.ClassInfo{base, battle} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("register generator class %s: %v", class.Name, err)
		}
	}
	built, err := schema.Build([]*csharp.ClassInfo{base, battle}, registry)
	if err != nil {
		t.Fatalf("schema.Build() error = %v", err)
	}
	artifacts, err := golang.New(golang.Config{PackageName: "tableboard"}).Generate(built)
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

	content := artifactContent(t, artifacts, "TBGEncounterDB.go")
	if !strings.Contains(content, "type TBGEncounterDB struct") || !strings.Contains(content, "type TBGEncounterDBPoly struct") {
		t.Errorf("TBGEncounterDB.go is missing normalized base or polymorphic wrapper\n%s", content)
	}
}

func TestGoGeneratorConsumesSharedPolymorphicSpec(t *testing.T) {
	t.Parallel()

	base := &csharp.ClassInfo{
		Name:          "TBGEncounterDB",
		Namespace:     "MX.TableBoard",
		IsAbstract:    true,
		JsonConverter: "TBGEncounterDBConverter",
		Fields: []csharp.FieldInfo{
			{Name: "EncounterId", Type: "long", Modifiers: []string{"public"}},
		},
	}
	battle := &csharp.ClassInfo{
		Name:      "TBGBattleEncounterDB",
		Namespace: "MX.TableBoard",
		BaseTypes: []string{"TBGEncounterDB"},
	}
	registry := csharp.NewRegistry()
	for _, class := range []*csharp.ClassInfo{base, battle} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}
	built, err := schema.Build([]*csharp.ClassInfo{base, battle}, registry)
	if err != nil {
		t.Fatalf("schema.Build() error = %v", err)
	}
	for _, declaration := range built.Declarations {
		if declaration.Name == base.Name {
			declaration.Polymorphic = &schema.PolymorphicSpec{Cases: []schema.PolymorphicCase{
				{ClassName: battle.Name, Discriminators: []int{42}},
			}}
		}
	}
	artifacts, err := golang.New(golang.Config{PackageName: "tableboard"}).Generate(built)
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
	class := &csharp.ClassInfo{
		Name: "Counter",
		Fields: []csharp.FieldInfo{
			{
				Name:                "Count",
				Type:                "int",
				Modifiers:           []string{"public"},
				DefaultValue:        &defaultValue,
				JsonDefaultHandling: "Include",
			},
		},
	}
	built := buildGeneratorTestSchema(t, []*csharp.ClassInfo{class}, []string{"Counter"})
	artifacts, err := golang.New(golang.Config{PackageName: "models", OmitEmpty: true, OmitZero: true}).Generate(built)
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

	class := &csharp.ClassInfo{
		Name: "Payload",
		Fields: []csharp.FieldInfo{
			{
				Name:      "RawValue",
				Type:      "long",
				Modifiers: []string{"private"},
				Tags:      []string{"JsonProperty"},
			},
		},
	}
	built := buildGeneratorTestSchema(t, []*csharp.ClassInfo{class}, []string{"Payload"})
	artifacts, err := golang.New(golang.Config{PackageName: "models"}).Generate(built)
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

	mode := &csharp.ClassInfo{
		Name:          "Mode",
		Namespace:     "External",
		IsEnum:        true,
		JsonConverter: "StringEnumConverter",
		EnumValues:    []csharp.EnumValue{{Name: "Idle"}, {Name: "Active"}},
	}
	holder := &csharp.ClassInfo{
		Name:      "Holder",
		Namespace: "Root",
		Fields: []csharp.FieldInfo{
			{Name: "Mode", Type: "Mode", Modifiers: []string{"public"}},
		},
	}
	built := buildGeneratorTestSchema(t, []*csharp.ClassInfo{mode, holder}, []string{"Holder"})
	artifacts, err := golang.New(golang.Config{
		PackageName:       "models",
		NamespaceMappings: map[string]string{"External": "example/external"},
		OmitZero:          true,
	}).Generate(built)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	content := artifactContent(t, artifacts, "Holder.go")
	for _, want := range []string{
		"Mode HolderModeDefault `json:\",omitzero\"`",
		"type HolderModeDefault external.Mode",
		`return s == HolderModeDefault("Idle")`,
	} {
		if !strings.Contains(content, want) {
			t.Errorf("Holder.go does not contain %q\n%s", want, content)
		}
	}
}

func TestGeneratorUsesNormalizedGenericTypeExpressions(t *testing.T) {
	t.Parallel()

	role := &csharp.ClassInfo{Name: "角色", Namespace: "Root"}
	container := &csharp.ClassInfo{Name: "容器", Namespace: "Root"}
	holder := &csharp.ClassInfo{
		Name:      "Holder",
		Namespace: "Root",
		Fields: []csharp.FieldInfo{
			{Name: "Roles", Type: "List < 角色 >", Modifiers: []string{"public"}},
			{Name: "Box", Type: "容器 < 角色 >", Modifiers: []string{"public"}},
		},
	}
	built := buildGeneratorTestSchema(t, []*csharp.ClassInfo{role, container, holder}, []string{"Holder"})
	artifacts, err := golang.New(golang.Config{PackageName: "models"}).Generate(built)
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

	// Prove generation reads the normalized snapshot, not mutable parser metadata.
	class.Fields[0].Name = "MutatedAfterNormalization"
	artifacts, err := golang.New(golang.Config{PackageName: "models"}).Generate(built)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if got, want := golang.New(golang.Config{}).Name(), "go"; got != want {
		t.Errorf("Name() = %q, want %q", got, want)
	}

	content := artifactContent(t, artifacts, "Account.go")
	for _, want := range []string{"package models", "type Account struct", "DisplayName string"} {
		if !strings.Contains(content, want) {
			t.Errorf("Account.go does not contain %q\n%s", want, content)
		}
	}
	if strings.Contains(content, "MutatedAfterNormalization") {
		t.Errorf("Account.go used parser metadata mutated after schema.Build()\n%s", content)
	}
}

func TestGeneratorRejectsNilSchema(t *testing.T) {
	t.Parallel()

	if _, err := golang.New(golang.Config{PackageName: "models"}).Generate(nil); err == nil {
		t.Fatal("Generate(nil) error = nil, want non-nil")
	}
	if _, err := golang.NewMemoryPack(golang.Config{PackageName: "models"}).Generate(nil); err == nil {
		t.Fatal("MemoryPackGenerator.Generate(nil) error = nil, want non-nil")
	}
}

func TestGeneratorConsumesNormalizedLiteralWithoutSourceText(t *testing.T) {
	t.Parallel()

	built := &schema.Schema{Declarations: []*schema.Declaration{
		{
			Name: "Counter",
			Members: []schema.Member{
				{
					Name: "Count",
					Type: csharp.TypeExpr{Kind: csharp.TypeNamed, Name: "int"},
					Default: &csharp.Literal{
						Kind:  csharp.LiteralInteger,
						Value: "8",
					},
				},
			},
		},
	}}

	artifacts, err := golang.New(golang.Config{PackageName: "models"}).Generate(built)
	if err != nil {
		t.Fatalf("Generate(normalized literal) error = %v", err)
	}
	content := artifactContent(t, artifacts, "Counter.go")
	for _, want := range []string{
		"Count CounterCountDefault `json:\",omitzero\"`",
		"return s == CounterCountDefault(8)",
		"Count: CounterCountDefault(8)",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("Generate(normalized literal) output does not contain %q\n%s", want, content)
		}
	}
}

func TestGeneratedPackageCompilesAndConvertersRoundTrip(t *testing.T) {
	t.Parallel()

	classes := generatedPackageTestClasses()
	selected := make([]string, len(classes))
	for i, class := range classes {
		selected[i] = class.Name
	}
	built := buildGeneratorTestSchema(t, classes, selected)
	artifacts, err := golang.New(golang.Config{PackageName: "generated"}).Generate(built)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	directory := t.TempDir()
	for _, item := range artifacts {
		writeGeneratedTestFile(t, directory, item.Path, item.Content)
	}
	writeGeneratedTestFile(t, directory, "generated_test.go", []byte(generatedRuntimeTest))

	command := exec.CommandContext(t.Context(), "go", "test", ".")
	command.Dir = directory
	command.Env = append(os.Environ(), "GO111MODULE=off")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("generated package does not compile or round-trip: %v\n%s", err, output)
	}
}

func generatedPackageTestClasses() []*csharp.ClassInfo {
	wireType := "type"
	modeDefault := "Mode.Ready"
	nullDefault := "null"
	return []*csharp.ClassInfo{
		{Name: "ResponsePacket", Fields: []csharp.FieldInfo{{Name: "Code", Type: "int", Modifiers: []string{"public"}}}},
		{Name: "EntityId", Fields: []csharp.FieldInfo{{Name: "UniqueId", Type: "int", Modifiers: []string{"public"}}}},
		{Name: "KillLog", Fields: []csharp.FieldInfo{
			{Name: "Frame", Type: "int", Modifiers: []string{"public"}},
			{Name: "EntityId", Type: "EntityId", Modifiers: []string{"public"}},
		}},
		{Name: "KillLogCollection", JsonConverter: "KillLogCollectionConverter"},
		{Name: "HexLocation", Fields: []csharp.FieldInfo{
			{Name: "X", Type: "int", Modifiers: []string{"public"}},
			{Name: "Y", Type: "int", Modifiers: []string{"public"}},
			{Name: "Z", Type: "int", Modifiers: []string{"public"}},
		}},
		{Name: "Payload", Fields: []csharp.FieldInfo{{Name: "Value", Type: "int", Modifiers: []string{"public"}}}},
		{Name: "Mode", IsEnum: true, EnumValues: []csharp.EnumValue{{Name: "Ready"}, {Name: "Active"}}},
		{Name: "Item", Fields: []csharp.FieldInfo{{Name: "ID", Type: "int", Modifiers: []string{"public"}}}},
		{
			Name: "TBGEncounterDB", IsAbstract: true, JsonConverter: "TBGEncounterDBConverter",
			Fields: []csharp.FieldInfo{
				{Name: "Type", Type: "int", Modifiers: []string{"public"}, JsonName: &wireType},
				{Name: "RewardUniqueIdByIndex", Type: "string", Modifiers: []string{"public"}},
			},
		},
		{
			Name: "TBGBattleEncounterDB", BaseTypes: []string{"TBGEncounterDB"},
			Fields: []csharp.FieldInfo{{Name: "Damage", Type: "int", Modifiers: []string{"public"}}},
		},
		{
			Name: "Envelope",
			Fields: []csharp.FieldInfo{
				{Name: "V2", Type: "Vector2", Modifiers: []string{"public"}, JsonConverter: "VectorConverter"},
				{Name: "V4", Type: "Vector4", Modifiers: []string{"public"}, JsonConverter: "VectorConverter"},
				{Name: "Hex", Type: "HexLocation", Modifiers: []string{"public"}, JsonConverter: "TBGHexLocationConverter"},
				{Name: "Payload", Type: "Payload", Modifiers: []string{"public"}, JsonConverter: "JsonStringConverter"},
				{Name: "Encounter", Type: "TBGEncounterDB", Modifiers: []string{"public"}, JsonConverter: "TBGEncounterDBConverter"},
				{Name: "Mode", Type: "Mode", Modifiers: []string{"public"}, DefaultValue: &modeDefault},
				{Name: "Item", Type: "Item", Modifiers: []string{"public"}, DefaultValue: &nullDefault},
			},
		},
	}
}

func buildGeneratorTestSchema(
	t *testing.T,
	classes []*csharp.ClassInfo,
	selectedNames []string,
) *schema.Schema {
	t.Helper()

	registry := csharp.NewRegistry()
	byName := make(map[string]*csharp.ClassInfo, len(classes))
	for _, class := range classes {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
		byName[class.Name] = class
	}
	selected := make([]*csharp.ClassInfo, len(selectedNames))
	for i, name := range selectedNames {
		selected[i] = byName[name]
	}
	built, err := schema.Build(selected, registry)
	if err != nil {
		t.Fatalf("schema.Build() error = %v", err)
	}
	return built
}

func artifactContent(t *testing.T, artifacts []artifact.Artifact, path string) string {
	t.Helper()
	for _, item := range artifacts {
		if item.Path == path {
			content := string(item.Content)
			if _, err := parser.ParseFile(token.NewFileSet(), path, content, parser.AllErrors); err != nil {
				t.Fatalf("artifact %q is not valid Go: %v\n%s", path, err, content)
			}
			return content
		}
	}
	t.Fatalf("artifact %q not found in %#v", path, artifacts)
	return ""
}

func writeGeneratedTestFile(t *testing.T, directory, name string, content []byte) {
	t.Helper()
	path := filepath.Join(directory, name)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

const generatedRuntimeTest = `package generated

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGeneratedConverters(t *testing.T) {
	v2 := EnvelopeV2Vec{X: 1, Y: 2}
	v4 := EnvelopeV4Vec{X: 3, Y: 4, Z: 5, W: 6}
	hex := EnvelopeHexHex{X: 7, Y: 8, Z: 9}
	payload := EnvelopePayloadStr{Value: 10}
	reward := TBGEncounterDBRewardUniqueIdByIndexStr("gift")
	item := Item{ID: 11}
	value := Envelope{
		V2: v2,
		V4: v4,
		Hex: &hex,
		Payload: &payload,
		Encounter: TBGEncounterDBPoly{Battle: &TBGBattleEncounterDB{
			TBGEncounterDB: TBGEncounterDB{Type: 1, RewardUniqueIdByIndex: reward},
			Damage: 12,
		}},
		Mode: EnvelopeModeDefault(Mode_Ready),
		Item: &item,
	}

	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	wire := string(data)
	for _, want := range []string{"\"V2\":[1,2]", "\"V4\":[3,4,5,6]", "\"Hex\":\"7,8,9\"", "\\\"Value\\\":10", "\\\"gift\\\""} {
		if !strings.Contains(wire, want) {
			t.Errorf("wire output does not contain %q: %s", want, wire)
		}
	}

	var decoded Envelope
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal() error = %v\n%s", err, data)
	}
	if decoded.V2.X != 1 || decoded.V2.Y != 2 || decoded.V4.W != 6 {
		t.Errorf("vector round-trip failed: %#v %#v", decoded.V2, decoded.V4)
	}
	if decoded.Hex == nil || decoded.Hex.X != 7 || decoded.Hex.Z != 9 {
		t.Errorf("hex round-trip failed: %#v", decoded.Hex)
	}
	if decoded.Payload == nil || decoded.Payload.Value != 10 {
		t.Errorf("JSON-string pointer round-trip failed: %#v", decoded.Payload)
	}
	if decoded.Encounter.Battle == nil || decoded.Encounter.Battle.Damage != 12 || decoded.Encounter.Battle.RewardUniqueIdByIndex != "gift" {
		t.Errorf("polymorphic/reward round-trip failed: %#v", decoded.Encounter)
	}
	if decoded.Mode != EnvelopeModeDefault(Mode_Ready) {
		t.Errorf("default round-trip failed: %v", decoded.Mode)
	}
	if decoded.Item == nil || decoded.Item.ID != 11 {
		t.Errorf("pointer round-trip failed: %#v", decoded.Item)
	}

	kills := KillLogCollection{{Frame: 14, EntityId: &EntityId{UniqueId: 13}}}
	killData, err := json.Marshal(kills)
	if err != nil {
		t.Fatalf("KillLog Marshal() error = %v", err)
	}
	if string(killData) != "{\"13\":14}" {
		t.Errorf("KillLog wire = %s", killData)
	}
	var decodedKills KillLogCollection
	if err := json.Unmarshal(killData, &decodedKills); err != nil {
		t.Fatalf("KillLog Unmarshal() error = %v", err)
	}
	if len(decodedKills) != 1 || decodedKills[0].Frame != 14 || decodedKills[0].EntityId.UniqueId != 13 {
		t.Errorf("KillLog round-trip failed: %#v", decodedKills)
	}
}
`
