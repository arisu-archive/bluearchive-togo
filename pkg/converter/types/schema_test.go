package types

import (
	"reflect"
	"strings"
	"testing"
)

func TestBuildSchemaNormalizesMembersAndPolymorphismWithoutMutation(t *testing.T) {
	t.Parallel()

	alias := "reward_ids"
	base := &ClassInfo{
		Name:          "TBGEncounterDB",
		Namespace:     "MX.TableBoard",
		IsAbstract:    true,
		JsonConverter: "TBGEncounterDBConverter",
		Properties: []PropertyInfo{
			{
				Name:                "RewardUniqueIdByIndex",
				Type:                "Dictionary<int, long>",
				Modifiers:           []string{"public"},
				HasGetter:           true,
				JsonName:            &alias,
				JsonNullHandling:    "Ignore",
				JsonDefaultHandling: "IgnoreAndPopulate",
			},
		},
	}
	battle := &ClassInfo{
		Name:      "TBGBattleEncounterDB",
		Namespace: "MX.TableBoard",
		BaseTypes: []string{"TBGEncounterDB"},
	}
	random := &ClassInfo{
		Name:      "TBGRandomEncounterDB",
		Namespace: "MX.TableBoard",
		BaseTypes: []string{"TBGEncounterDB"},
	}
	registry := NewRegistry()
	for _, class := range []*ClassInfo{random, battle, base} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	schema, err := BuildSchema([]*ClassInfo{random, battle, base}, registry)
	if err != nil {
		t.Fatalf("BuildSchema() error = %v", err)
	}

	gotNames := make([]string, len(schema.Declarations))
	for i := range schema.Declarations {
		gotNames[i] = schema.Declarations[i].Name
	}
	wantNames := []string{"TBGEncounterDB", "TBGBattleEncounterDB", "TBGRandomEncounterDB"}
	if !reflect.DeepEqual(gotNames, wantNames) {
		t.Errorf("BuildSchema() declaration order = %v, want %v", gotNames, wantNames)
	}

	declaration := schema.Declarations[0]
	if got, want := declaration.Converter, ConverterTBGEncounterDB; got != want {
		t.Errorf("BuildSchema() converter = %v, want %v", got, want)
	}
	if got, want := len(declaration.Members), 1; got != want {
		t.Fatalf("BuildSchema() member count = %d, want %d", got, want)
	}
	member := declaration.Members[0]
	if got, want := member.Converter, ConverterJSONString; got != want {
		t.Errorf("BuildSchema() reward converter = %v, want %v", got, want)
	}
	if got, want := member.WireName, alias; got != want {
		t.Errorf("BuildSchema() reward wire name = %q, want %q", got, want)
	}
	if !member.OmitNull || !member.OmitDefault || !member.PopulateDefault {
		t.Errorf("BuildSchema() reward JSON behavior = %#v, want all omission/population flags", member)
	}

	wantCases := []PolymorphicCase{
		{ClassName: "TBGBattleEncounterDB", Discriminators: []int{1, 2}},
		{ClassName: "TBGRandomEncounterDB", Discriminators: []int{3}},
	}
	if declaration.Polymorphic == nil {
		t.Fatal("BuildSchema() polymorphic spec = nil, want non-nil")
	}
	if !reflect.DeepEqual(declaration.Polymorphic.Cases, wantCases) {
		t.Errorf("BuildSchema() polymorphic cases = %#v, want %#v", declaration.Polymorphic.Cases, wantCases)
	}
	if got := base.Properties[0].JsonConverter; got != "" {
		t.Errorf("BuildSchema() mutated source converter to %q, want empty", got)
	}
}

func TestBuildSchemaRejectsUnknownConverterWithMemberContext(t *testing.T) {
	t.Parallel()

	class := &ClassInfo{
		Name:      "Holder",
		Namespace: "MX",
		Fields: []FieldInfo{
			{Name: "Payload", Type: "string", Modifiers: []string{"public"}, JsonConverter: "MysteryConverter"},
		},
	}
	registry := NewRegistry()
	if err := registry.Register(class); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	_, err := BuildSchema([]*ClassInfo{class}, registry)
	if err == nil {
		t.Fatal("BuildSchema() error = nil, want non-nil")
	}
	for _, fragment := range []string{"MX.Holder", "Payload", "MysteryConverter"} {
		if !strings.Contains(err.Error(), fragment) {
			t.Errorf("BuildSchema() error = %q, want fragment %q", err, fragment)
		}
	}
}

func TestBuildSchemaRejectsInheritanceCycle(t *testing.T) {
	t.Parallel()

	a := &ClassInfo{Name: "A", Namespace: "MX", BaseTypes: []string{"B"}}
	b := &ClassInfo{Name: "B", Namespace: "MX", BaseTypes: []string{"A"}}
	registry := NewRegistry()
	for _, class := range []*ClassInfo{a, b} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	_, err := BuildSchema([]*ClassInfo{a, b}, registry)
	if err == nil || !strings.Contains(err.Error(), "MX.A -> MX.B -> MX.A") {
		t.Fatalf("BuildSchema() error = %v, want inheritance cycle", err)
	}
}

func TestRegistryPartialMergePreservesGenerationMetadata(t *testing.T) {
	t.Parallel()

	registry := NewRegistry()
	first := &ClassInfo{
		Name:          "Encounter",
		Namespace:     "MX",
		BaseTypes:     []string{"BaseEncounter"},
		EnumValues:    []EnumValue{{Name: "First", Value: "1"}},
		IsEnum:        true,
		JsonConverter: "EncounterConverter",
		IsAbstract:    true,
	}
	second := &ClassInfo{
		Name:       "Encounter",
		Namespace:  "MX",
		BaseTypes:  []string{"IEncounter"},
		EnumValues: []EnumValue{{Name: "Second", Value: "2"}},
	}
	if err := registry.Register(first); err != nil {
		t.Fatalf("Register(first) error = %v", err)
	}
	if err := registry.Register(second); err != nil {
		t.Fatalf("Register(second) error = %v", err)
	}

	merged, ok := registry.Lookup("MX.Encounter")
	if !ok {
		t.Fatal("Lookup(MX.Encounter) found = false, want true")
	}
	if !merged.IsEnum || !merged.IsAbstract {
		t.Errorf("merged flags = enum %t, abstract %t; want both true", merged.IsEnum, merged.IsAbstract)
	}
	if got, want := merged.JsonConverter, "EncounterConverter"; got != want {
		t.Errorf("merged converter = %q, want %q", got, want)
	}
	if got, want := len(merged.EnumValues), 2; got != want {
		t.Errorf("merged enum value count = %d, want %d", got, want)
	}
	if got, want := len(merged.BaseTypes), 2; got != want {
		t.Errorf("merged base type count = %d, want %d", got, want)
	}
}

func TestSchemaTypeLookupReturnsNormalizedSnapshot(t *testing.T) {
	t.Parallel()

	class := &ClassInfo{
		Name:        "IAccount",
		Namespace:   "MX",
		IsInterface: true,
		Properties: []PropertyInfo{
			{Name: "Id", Type: "long", Modifiers: []string{"public"}, HasGetter: true},
		},
	}
	registry := NewRegistry()
	if err := registry.Register(class); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	schema, err := BuildSchema([]*ClassInfo{class}, registry)
	if err != nil {
		t.Fatalf("BuildSchema() error = %v", err)
	}

	class.IsInterface = false
	class.Name = "MutatedAfterNormalization"
	class.Properties = nil
	definition, err := schema.LookupByNameWithMappings("IAccount", "MX", nil)
	if err != nil {
		t.Fatalf("LookupByNameWithMappings() error = %v", err)
	}
	if !definition.IsInterface || !definition.HasSerializableMembers {
		t.Errorf("type definition = %#v, want immutable interface metadata", definition)
	}
	if got, want := definition.QualifiedName(), "MX.IAccount"; got != want {
		t.Errorf("QualifiedName() = %q, want %q", got, want)
	}
	definition.Name = "CallerMutation"
	again, err := schema.LookupByNameWithMappings("IAccount", "MX", nil)
	if err != nil {
		t.Fatalf("second LookupByNameWithMappings() error = %v", err)
	}
	if got, want := again.Name, "IAccount"; got != want {
		t.Errorf("second lookup name = %q, want %q", got, want)
	}
}

func TestBuildSchemaOrdersEnumDefaultBeforeConsumer(t *testing.T) {
	t.Parallel()

	defaultValue := "ZMode.Active"
	mode := &ClassInfo{
		Name:       "ZMode",
		Namespace:  "MX",
		IsEnum:     true,
		EnumValues: []EnumValue{{Name: "Active", Value: "1"}},
	}
	holder := &ClassInfo{
		Name:      "AHolder",
		Namespace: "MX",
		Fields: []FieldInfo{
			{Name: "Mode", Type: "ZMode", Modifiers: []string{"public"}, DefaultValue: &defaultValue},
		},
	}
	registry := NewRegistry()
	for _, class := range []*ClassInfo{holder, mode} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}
	schema, err := BuildSchema([]*ClassInfo{holder, mode}, registry)
	if err != nil {
		t.Fatalf("BuildSchema() error = %v", err)
	}
	if got, want := []string{schema.Declarations[0].Name, schema.Declarations[1].Name}, []string{"ZMode", "AHolder"}; !reflect.DeepEqual(got, want) {
		t.Errorf("declaration order = %v, want %v", got, want)
	}
}

func TestBuildSchemaExcludesStaticAndEventMembers(t *testing.T) {
	t.Parallel()

	class := &ClassInfo{
		Name:      "Signals",
		Namespace: "MX",
		Fields: []FieldInfo{
			{Name: "Instance", Type: "int", Modifiers: []string{"public"}},
			{Name: "Global", Type: "int", Modifiers: []string{"public", "static"}},
			{Name: "Changed", Type: "object", Modifiers: []string{"public", "event"}},
		},
	}
	registry := NewRegistry()
	if err := registry.Register(class); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	schema, err := BuildSchema([]*ClassInfo{class}, registry)
	if err != nil {
		t.Fatalf("BuildSchema() error = %v", err)
	}
	if got, want := len(schema.Declarations[0].Members), 1; got != want {
		t.Fatalf("member count = %d, want %d", got, want)
	}
	if got, want := schema.Declarations[0].Members[0].Name, "Instance"; got != want {
		t.Errorf("member name = %q, want %q", got, want)
	}
}
