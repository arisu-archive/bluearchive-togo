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
	definition, err := schema.Resolve("IAccount", Scope{Namespace: "MX"}, nil)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if !definition.IsInterface || !definition.HasSerializableMembers {
		t.Errorf("type definition = %#v, want immutable interface metadata", definition)
	}
	if got, want := definition.QualifiedName(), "MX.IAccount"; got != want {
		t.Errorf("QualifiedName() = %q, want %q", got, want)
	}
	definition.Name = "CallerMutation"
	again, err := schema.Resolve("IAccount", Scope{Namespace: "MX"}, nil)
	if err != nil {
		t.Fatalf("second Resolve() error = %v", err)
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

func TestBuildSchemaMemoryPackUnmanagedPhysicalLayout(t *testing.T) {
	t.Parallel()

	tagEnum := &ClassInfo{
		Name:               "TagKind",
		Namespace:          "MX.Stage",
		IsEnum:             true,
		EnumUnderlyingType: "byte",
		EnumValues:         []EnumValue{{Name: "None", Value: "0"}, {Name: "Primary", Value: "7"}},
	}
	unmanagedStruct := &ClassInfo{
		Name:                   "PhysicalKey",
		Namespace:              "MX.Stage",
		IsStruct:               true,
		IsMemoryPackable:       true,
		MemoryPackGenerateType: "Object",
		Fields: []FieldInfo{
			{Name: "Empty", Type: "PhysicalKey", Modifiers: []string{"public", "static"}, DeclOrder: 0},
			{Name: "tag", Type: "TagKind", Modifiers: []string{"private"}, DeclOrder: 1},
			{Name: "hidden", Type: "int", Modifiers: []string{"public"}, MemoryPackIgnore: true, DeclOrder: 2},
			{Name: "_AutoVal_k__BackingField", Type: "long", Modifiers: []string{"private"}, IsBackingField: true, BackingPropertyName: "AutoVal", DeclOrder: 3},
			{Name: "rank", Type: "short", Modifiers: []string{"private"}, DeclOrder: 4},
		},
		Properties: []PropertyInfo{
			{Name: "AutoVal", Type: "long", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true, MemoryPackIgnore: true, DeclOrder: 5},
			{Name: "Computed", Type: "bool", Modifiers: []string{"public"}, HasGetter: true, DeclOrder: 6},
		},
	}

	registry := NewRegistry()
	for _, class := range []*ClassInfo{tagEnum, unmanagedStruct} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	for _, tc := range []struct {
		name string
		opts []SchemaOption
	}{
		{
			name: "standalone WithMemoryPackSchema",
			opts: []SchemaOption{WithMemoryPackSchema()},
		},
		{
			name: "precomputed WithSchemaUnmanagedStructs",
			opts: []SchemaOption{
				WithMemoryPackSchema(),
				WithSchemaUnmanagedStructs(map[string]bool{"MX.Stage.PhysicalKey": true}),
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			schema, err := BuildSchemaWithOptions([]*ClassInfo{tagEnum, unmanagedStruct}, registry, tc.opts...)
			if err != nil {
				t.Fatalf("BuildSchemaWithOptions() error = %v", err)
			}
			var decl *Declaration
			for _, d := range schema.Declarations {
				if d.Name == "PhysicalKey" {
					decl = d
					break
				}
			}
			if decl == nil {
				t.Fatal("PhysicalKey declaration missing")
			}
			if !decl.IsUnmanaged {
				t.Fatalf("PhysicalKey.IsUnmanaged = false, want true")
			}
			gotMembers := make([]string, len(decl.Members))
			for i, m := range decl.Members {
				gotMembers[i] = m.Name
			}
			wantMembers := []string{"tag", "hidden", "AutoVal", "rank"}
			if !reflect.DeepEqual(gotMembers, wantMembers) {
				t.Errorf("PhysicalKey members = %v, want %v", gotMembers, wantMembers)
			}
		})
	}
}

func TestBuildSchemaMemoryPackRejectsInvalidUnmanagedStructs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		class   *ClassInfo
		wantErr string
	}{
		{
			name: "zero-field unmanaged struct rejected",
			class: &ClassInfo{
				Name:                   "EmptyStruct",
				Namespace:              "MX.Stage",
				IsStruct:               true,
				IsMemoryPackable:       true,
				MemoryPackGenerateType: "Object",
				Fields: []FieldInfo{
					{Name: "Default", Type: "EmptyStruct", Modifiers: []string{"public", "static"}, DeclOrder: 0},
				},
				Properties: []PropertyInfo{
					{Name: "IsValid", Type: "bool", Modifiers: []string{"public"}, HasGetter: true, DeclOrder: 1},
				},
			},
			wantErr: "zero-field unmanaged struct",
		},
		{
			name: "unmanaged struct with int? field rejected",
			class: &ClassInfo{
				Name:                   "NullableShortStruct",
				Namespace:              "MX.Stage",
				IsStruct:               true,
				IsMemoryPackable:       true,
				MemoryPackGenerateType: "Object",
				Fields: []FieldInfo{
					{Name: "Id", Type: "int", Modifiers: []string{"public"}, DeclOrder: 0},
					{Name: "Maybe", Type: "int?", Modifiers: []string{"private"}, DeclOrder: 1},
				},
			},
			wantErr: "unsupported nullable field",
		},
		{
			name: "unmanaged struct with ignored Nullable<long> rejected",
			class: &ClassInfo{
				Name:                   "NullableGenericStruct",
				Namespace:              "MX.Stage",
				IsStruct:               true,
				IsMemoryPackable:       true,
				MemoryPackGenerateType: "Object",
				Fields: []FieldInfo{
					{Name: "Id", Type: "int", Modifiers: []string{"public"}, DeclOrder: 0},
					{Name: "Maybe", Type: "Nullable<long>", Modifiers: []string{"public"}, MemoryPackIgnore: true, DeclOrder: 1},
				},
			},
			wantErr: "unsupported nullable field",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			reg := NewRegistry()
			if err := reg.Register(tt.class); err != nil {
				t.Fatalf("Register() error = %v", err)
			}
			_, err := BuildSchemaWithOptions([]*ClassInfo{tt.class}, reg, WithMemoryPackSchema())
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("BuildSchemaWithOptions() error = %v, want substring %q", err, tt.wantErr)
			}
		})
	}

	t.Run("control managed struct with nullable string allowed", func(t *testing.T) {
		t.Parallel()
		managed := &ClassInfo{
			Name:                   "ManagedNullableStr",
			Namespace:              "MX.Stage",
			IsStruct:               true,
			IsMemoryPackable:       true,
			MemoryPackGenerateType: "Object",
			Fields: []FieldInfo{
				{Name: "Label", Type: "string?", Modifiers: []string{"public"}, DeclOrder: 0},
			},
		}
		reg := NewRegistry()
		if err := reg.Register(managed); err != nil {
			t.Fatalf("Register() error = %v", err)
		}
		schema, err := BuildSchemaWithOptions([]*ClassInfo{managed}, reg, WithMemoryPackSchema())
		if err != nil {
			t.Fatalf("BuildSchemaWithOptions() unexpected error = %v", err)
		}
		if schema.Declarations[0].IsUnmanaged {
			t.Fatalf("ManagedNullableStr.IsUnmanaged = true, want false")
		}
	})
}

func TestSchemaTypeDefinitionIsMemoryPackOpaque(t *testing.T) {
	t.Parallel()

	classes := []*ClassInfo{
		{Name: "OpaqueAbstract", Namespace: "MX", IsAbstract: true},
		{Name: "OpaqueInterface", Namespace: "MX", IsInterface: true},
		{Name: "PackableAbstract", Namespace: "MX", IsAbstract: true, IsMemoryPackable: true},
		{Name: "UnionAbstract", Namespace: "MX", IsAbstract: true, MemoryPackUnions: []MemoryPackUnion{{Tag: 0, Type: "Concrete"}}},
		{Name: "UnionInterface", Namespace: "MX", IsInterface: true, MemoryPackUnions: []MemoryPackUnion{{Tag: 0, Type: "Concrete"}}},
		{Name: "AbstractCol", Namespace: "MX", IsAbstract: true, BaseTypes: []string{"Collection<int>"}},
		{Name: "Concrete", Namespace: "MX"},
		{Name: "ValueStruct", Namespace: "MX", IsStruct: true, Fields: []FieldInfo{{Name: "X", Type: "int", Modifiers: []string{"public"}}}},
		{Name: "KindEnum", Namespace: "MX", IsEnum: true},
	}

	reg := NewRegistry()
	for _, c := range classes {
		if err := reg.Register(c); err != nil {
			t.Fatalf("Register(%s) error = %v", c.Name, err)
		}
	}
	schema, err := BuildSchemaWithOptions([]*ClassInfo{classes[6]}, reg, WithMemoryPackSchema())
	if err != nil {
		t.Fatalf("BuildSchemaWithOptions() error = %v", err)
	}

	wantOpaque := map[string]bool{
		"MX.OpaqueAbstract":   true,
		"MX.OpaqueInterface":  true,
		"MX.PackableAbstract": false,
		"MX.UnionAbstract":    false,
		"MX.UnionInterface":   false,
		"MX.AbstractCol":      false,
		"MX.Concrete":         false,
		"MX.ValueStruct":      false,
		"MX.KindEnum":         false,
	}
	for key, want := range wantOpaque {
		def, ok := schema.Lookup(key)
		if !ok {
			t.Fatalf("Lookup(%s) not found", key)
		}
		if def.IsMemoryPackOpaque != want {
			t.Errorf("%s.IsMemoryPackOpaque = %v, want %v", key, def.IsMemoryPackOpaque, want)
		}
	}
}

func TestBuildSchemaMemoryPackUnmanagedIgnoresMemberOrderAndFormatterAnnotations(t *testing.T) {
	t.Parallel()

	orderedUnmanaged := &ClassInfo{
		Name:                   "OrderedUnmanaged",
		Namespace:              "MX.Stage",
		IsStruct:               true,
		IsMemoryPackable:       true,
		MemoryPackGenerateType: "Object",
		Fields: []FieldInfo{
			{Name: "First", Type: "int", Modifiers: []string{"public"}, HasMemoryPackOrder: true, MemoryPackOrder: 1, DeclOrder: 0},
			{Name: "Second", Type: "int", Modifiers: []string{"public"}, HasMemoryPackOrder: true, MemoryPackOrder: 0, DeclOrder: 1},
			{Name: "_Third_k__BackingField", Type: "int", Modifiers: []string{"private"}, IsBackingField: true, BackingPropertyName: "Third", DeclOrder: 2},
		},
		Properties: []PropertyInfo{
			{Name: "Third", Type: "int", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true, HasMemoryPackOrder: true, MemoryPackOrder: 0, DeclOrder: 3},
		},
	}
	reg := NewRegistry()
	if err := reg.Register(orderedUnmanaged); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	schema, err := BuildSchemaWithOptions([]*ClassInfo{orderedUnmanaged}, reg, WithMemoryPackSchema())
	if err != nil {
		t.Fatalf("BuildSchemaWithOptions() unexpected error for ordered unmanaged struct: %v", err)
	}
	decl := schema.Declarations[0]
	if !decl.IsUnmanaged {
		t.Fatalf("OrderedUnmanaged.IsUnmanaged = false, want true")
	}
	got := make([]string, len(decl.Members))
	for i, m := range decl.Members {
		got[i] = m.Name
	}
	want := []string{"First", "Second", "Third"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("OrderedUnmanaged members = %v, want physical order %v", got, want)
	}

	// Control: managed struct with [MemoryPackOrder] must still fail.
	orderedManaged := &ClassInfo{
		Name:                   "OrderedManaged",
		Namespace:              "MX.Stage",
		IsStruct:               true,
		IsMemoryPackable:       true,
		MemoryPackGenerateType: "Object",
		Fields: []FieldInfo{
			{Name: "Label", Type: "string", Modifiers: []string{"public"}, HasMemoryPackOrder: true, MemoryPackOrder: 0, DeclOrder: 0},
		},
	}
	regManaged := NewRegistry()
	if err := regManaged.Register(orderedManaged); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	if _, err := BuildSchemaWithOptions([]*ClassInfo{orderedManaged}, regManaged, WithMemoryPackSchema()); err == nil || !strings.Contains(err.Error(), "unsupported [MemoryPackOrder(0)]") {
		t.Fatalf("managed ordered struct error = %v, want unsupported [MemoryPackOrder(0)]", err)
	}
}

func TestSchemaOpaqueExcludesCustomFormattersAndIndirectCollectionSubclasses(t *testing.T) {
	t.Parallel()

	classes := []*ClassInfo{
		{
			Name:      "PackedAttr",
			Namespace: "MX",
			BaseTypes: []string{"MemoryPackCustomFormatterAttribute<Fmt, int>"},
		},
		{
			Name:                       "DirectFmtAbstract",
			Namespace:                  "MX",
			IsAbstract:                 true,
			MemoryPackCustomFormatters: []string{"MemoryPackCustomFormatter"},
		},
		{
			Name:        "AttrFmtInterface",
			Namespace:   "MX",
			IsInterface: true,
			Attributes:  []string{"PackedAttr"},
		},
		{
			Name:       "WhitespaceCol",
			Namespace:  "MX",
			IsAbstract: true,
			BaseTypes:  []string{"Collection <int>"},
		},
		{
			Name:       "QualifiedCol",
			Namespace:  "MX",
			IsAbstract: true,
			BaseTypes:  []string{"System.Collections.ObjectModel.Collection<int>"},
		},
		{
			Name:       "MidBag",
			Namespace:  "MX",
			IsAbstract: true,
			BaseTypes:  []string{"Collection<int>"},
		},
		{
			Name:       "IndirectCol",
			Namespace:  "MX",
			IsAbstract: true,
			BaseTypes:  []string{"MidBag"},
		},
		{
			Name:        "IBase",
			Namespace:   "MX",
			IsInterface: true,
		},
		{
			Name:        "ISub",
			Namespace:   "MX",
			IsInterface: true,
			BaseTypes:   []string{"IBase"},
		},
		{
			Name:      "Child",
			Namespace: "MX",
			BaseTypes: []string{"ISub"},
		},
	}

	reg := NewRegistry()
	for _, c := range classes {
		if err := reg.Register(c); err != nil {
			t.Fatalf("Register(%s) error = %v", c.Name, err)
		}
	}
	schema, err := BuildSchemaWithOptions([]*ClassInfo{classes[9]}, reg, WithMemoryPackSchema())
	if err != nil {
		t.Fatalf("BuildSchemaWithOptions() error = %v", err)
	}

	for _, key := range []string{
		"MX.DirectFmtAbstract",
		"MX.AttrFmtInterface",
		"MX.WhitespaceCol",
		"MX.QualifiedCol",
		"MX.MidBag",
		"MX.IndirectCol",
	} {
		def, ok := schema.Lookup(key)
		if !ok {
			t.Fatalf("Lookup(%s) not found", key)
		}
		if def.IsMemoryPackOpaque {
			t.Errorf("%s.IsMemoryPackOpaque = true, want false", key)
		}
	}

	for _, baseKey := range []string{"MX.ISub", "MX.IBase"} {
		ref, ok := schema.SelectedBaseReferrer(baseKey)
		if !ok || ref != "MX.Child" {
			t.Errorf("SelectedBaseReferrer(%s) = (%q, %v), want (MX.Child, true)", baseKey, ref, ok)
		}
	}
}

func TestSchemaNestedBaseScopeAndGenericCollectionBaseDetection(t *testing.T) {
	t.Parallel()

	classes := []*ClassInfo{
		{Name: "IBase", Namespace: "Check", IsInterface: true},
		{Name: "Outer_IBase", Namespace: "Check", IsInterface: true},
		{Name: "Outer_ISub", Namespace: "Check", IsInterface: true, BaseTypes: []string{"IBase"}},
		{Name: "Child", Namespace: "Check", BaseTypes: []string{"Outer.ISub"}},
		{Name: "Bag", Namespace: "Check", IsAbstract: true},
		{Name: "Outer_Bag", Namespace: "Check", IsAbstract: true, BaseTypes: []string{"Collection<int>"}},
		{Name: "Outer_Shape", Namespace: "Check", IsAbstract: true, BaseTypes: []string{"Bag"}},
		{Name: "GenericBag", Namespace: "Check", IsAbstract: true, BaseTypes: []string{"Collection<T>"}},
		{Name: "GenericBagSub", Namespace: "Check", IsAbstract: true, BaseTypes: []string{"GenericBag<int>"}},
	}

	reg := NewRegistry()
	for _, c := range classes {
		if err := reg.Register(c); err != nil {
			t.Fatalf("Register(%s) error = %v", c.Name, err)
		}
	}
	schema, err := BuildSchemaWithOptions([]*ClassInfo{classes[3]}, reg, WithMemoryPackSchema())
	if err != nil {
		t.Fatalf("BuildSchemaWithOptions() error = %v", err)
	}

	// Outer_ISub : IBase must resolve to Check.Outer_IBase (enclosing class), not Check.IBase.
	if ref, ok := schema.SelectedBaseReferrer("Check.Outer_IBase"); !ok || ref != "Check.Child" {
		t.Errorf("SelectedBaseReferrer(Check.Outer_IBase) = (%q, %v), want (Check.Child, true)", ref, ok)
	}
	if ref, ok := schema.SelectedBaseReferrer("Check.IBase"); ok {
		t.Errorf("SelectedBaseReferrer(Check.IBase) = (%q, true), want false (unrelated top-level IBase)", ref)
	}

	// Outer_Shape : Bag (where Outer_Bag : Collection<int>) and GenericBagSub : GenericBag<int> are collection subclasses, not opaque.
	for _, key := range []string{"Check.Outer_Shape", "Check.GenericBagSub"} {
		def, ok := schema.Lookup(key)
		if !ok {
			t.Fatalf("Lookup(%s) not found", key)
		}
		if def.IsMemoryPackOpaque {
			t.Errorf("%s.IsMemoryPackOpaque = true, want false", key)
		}
	}
}
