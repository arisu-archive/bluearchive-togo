package schema_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/memorypack"
	"github.com/arisu-archive/bluearchive-togo/internal/schema"
)

func registerAll(t *testing.T, classes ...*csharp.ClassInfo) *csharp.Registry {
	t.Helper()
	reg := csharp.NewRegistry()
	for _, class := range classes {
		if err := reg.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}
	return reg
}

func findDeclaration(t *testing.T, built *schema.Schema, name string) *schema.Declaration {
	t.Helper()
	for _, d := range built.Declarations {
		if d.Name == name {
			return d
		}
	}
	t.Fatalf("declaration %q missing", name)
	return nil
}

func TestBuildNormalizesMembersAndPolymorphismWithoutMutation(t *testing.T) {
	t.Parallel()

	alias := "reward_ids"
	base := &csharp.ClassInfo{
		Name: "TBGEncounterDB", Namespace: "MX.TableBoard", IsAbstract: true, JsonConverter: "TBGEncounterDBConverter",
		Properties: []csharp.PropertyInfo{{
			Name: "RewardUniqueIdByIndex", Type: "Dictionary<int, long>", Modifiers: []string{"public"},
			HasGetter: true, JsonName: &alias, JsonNullHandling: "Ignore", JsonDefaultHandling: "IgnoreAndPopulate",
		}},
	}
	battle := &csharp.ClassInfo{Name: "TBGBattleEncounterDB", Namespace: "MX.TableBoard", BaseTypes: []string{"TBGEncounterDB"}}
	random := &csharp.ClassInfo{Name: "TBGRandomEncounterDB", Namespace: "MX.TableBoard", BaseTypes: []string{"TBGEncounterDB"}}
	registry := registerAll(t, random, battle, base)

	built, err := schema.Build([]*csharp.ClassInfo{random, battle, base}, registry)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	gotNames := []string{built.Declarations[0].Name, built.Declarations[1].Name, built.Declarations[2].Name}
	wantNames := []string{"TBGEncounterDB", "TBGBattleEncounterDB", "TBGRandomEncounterDB"}
	if !slices.Equal(gotNames, wantNames) {
		t.Errorf("Build() declaration order = %v, want %v", gotNames, wantNames)
	}

	decl := built.Declarations[0]
	if decl.Converter != schema.ConverterTBGEncounterDB || len(decl.Members) != 1 {
		t.Fatalf("declaration = converter:%v members:%d", decl.Converter, len(decl.Members))
	}
	member := decl.Members[0]
	if member.Converter != schema.ConverterJSONString || member.WireName != alias {
		t.Errorf("member = converter:%v wire:%q", member.Converter, member.WireName)
	}
	if !member.OmitNull || !member.OmitDefault || !member.PopulateDefault {
		t.Errorf("member JSON behavior = %#v, want all omission/population flags", member)
	}

	wantCases := []schema.PolymorphicCase{
		{ClassName: "TBGBattleEncounterDB", Discriminators: []int{1, 2}},
		{ClassName: "TBGRandomEncounterDB", Discriminators: []int{3}},
	}
	if decl.Polymorphic == nil || !reflect.DeepEqual(decl.Polymorphic.Cases, wantCases) {
		t.Errorf("polymorphic = %#v, want %#v", decl.Polymorphic, wantCases)
	}
	if got := base.Properties[0].JsonConverter; got != "" {
		t.Errorf("Build() mutated source converter to %q, want empty", got)
	}
}

func TestBuildRejectsUnknownConverterWithMemberContext(t *testing.T) {
	t.Parallel()

	class := &csharp.ClassInfo{
		Name:      "Holder",
		Namespace: "MX",
		Fields: []csharp.FieldInfo{
			{Name: "Payload", Type: "string", Modifiers: []string{"public"}, JsonConverter: "MysteryConverter"},
		},
	}
	registry := csharp.NewRegistry()
	if err := registry.Register(class); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	_, err := schema.Build([]*csharp.ClassInfo{class}, registry)
	if err == nil {
		t.Fatal("Build() error = nil, want non-nil")
	}
	for _, fragment := range []string{"MX.Holder", "Payload", "MysteryConverter"} {
		if !strings.Contains(err.Error(), fragment) {
			t.Errorf("Build() error = %q, want fragment %q", err, fragment)
		}
	}
}

func TestBuildRejectsInheritanceCycle(t *testing.T) {
	t.Parallel()

	a := &csharp.ClassInfo{Name: "A", Namespace: "MX", BaseTypes: []string{"B"}}
	b := &csharp.ClassInfo{Name: "B", Namespace: "MX", BaseTypes: []string{"A"}}
	registry := csharp.NewRegistry()
	for _, class := range []*csharp.ClassInfo{a, b} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	_, err := schema.Build([]*csharp.ClassInfo{a, b}, registry)
	if err == nil || !strings.Contains(err.Error(), "MX.A -> MX.B -> MX.A") {
		t.Fatalf("Build() error = %v, want inheritance cycle", err)
	}
}

func TestSchemaTypeLookupReturnsNormalizedSnapshot(t *testing.T) {
	t.Parallel()

	class := &csharp.ClassInfo{
		Name:        "IAccount",
		Namespace:   "MX",
		IsInterface: true,
		Properties: []csharp.PropertyInfo{
			{Name: "Id", Type: "long", Modifiers: []string{"public"}, HasGetter: true},
		},
	}
	registry := csharp.NewRegistry()
	if err := registry.Register(class); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	built, err := schema.Build([]*csharp.ClassInfo{class}, registry)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	class.IsInterface = false
	class.Name = "MutatedAfterNormalization"
	class.Properties = nil
	definition, err := built.Resolve("IAccount", csharp.Scope{Namespace: "MX"}, nil)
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
	again, err := built.Resolve("IAccount", csharp.Scope{Namespace: "MX"}, nil)
	if err != nil {
		t.Fatalf("second Resolve() error = %v", err)
	}
	if got, want := again.Name, "IAccount"; got != want {
		t.Errorf("second lookup name = %q, want %q", got, want)
	}
}

func TestBuildOrdersEnumDefaultBeforeConsumer(t *testing.T) {
	t.Parallel()

	defaultValue := "ZMode.Active"
	mode := &csharp.ClassInfo{
		Name:       "ZMode",
		Namespace:  "MX",
		IsEnum:     true,
		EnumValues: []csharp.EnumValue{{Name: "Active", Value: "1"}},
	}
	holder := &csharp.ClassInfo{
		Name:      "AHolder",
		Namespace: "MX",
		Fields: []csharp.FieldInfo{
			{Name: "Mode", Type: "ZMode", Modifiers: []string{"public"}, DefaultValue: &defaultValue},
		},
	}
	registry := csharp.NewRegistry()
	for _, class := range []*csharp.ClassInfo{holder, mode} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}
	built, err := schema.Build([]*csharp.ClassInfo{holder, mode}, registry)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	got := []string{built.Declarations[0].Name, built.Declarations[1].Name}
	want := []string{"ZMode", "AHolder"}
	if !slices.Equal(got, want) {
		t.Errorf("declaration order = %v, want %v", got, want)
	}
}

func TestBuildExcludesStaticAndEventMembers(t *testing.T) {
	t.Parallel()

	class := &csharp.ClassInfo{
		Name:      "Signals",
		Namespace: "MX",
		Fields: []csharp.FieldInfo{
			{Name: "Instance", Type: "int", Modifiers: []string{"public"}},
			{Name: "Global", Type: "int", Modifiers: []string{"public", "static"}},
			{Name: "Changed", Type: "object", Modifiers: []string{"public", "event"}},
		},
	}
	registry := csharp.NewRegistry()
	if err := registry.Register(class); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	built, err := schema.Build([]*csharp.ClassInfo{class}, registry)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if got, want := len(built.Declarations[0].Members), 1; got != want {
		t.Fatalf("member count = %d, want %d", got, want)
	}
	if got, want := built.Declarations[0].Members[0].Name, "Instance"; got != want {
		t.Errorf("member name = %q, want %q", got, want)
	}
}

func TestBuildMemoryPackUnmanagedPhysicalLayout(t *testing.T) {
	t.Parallel()

	tagEnum := &csharp.ClassInfo{
		Name:               "TagKind",
		Namespace:          "MX.Stage",
		IsEnum:             true,
		EnumUnderlyingType: "byte",
		EnumValues:         []csharp.EnumValue{{Name: "None", Value: "0"}, {Name: "Primary", Value: "7"}},
	}
	unmanagedStruct := &csharp.ClassInfo{
		Name:                   "PhysicalKey",
		Namespace:              "MX.Stage",
		IsStruct:               true,
		IsMemoryPackable:       true,
		MemoryPackGenerateType: "Object",
		Fields: []csharp.FieldInfo{
			{Name: "Empty", Type: "PhysicalKey", Modifiers: []string{"public", "static"}, DeclOrder: 0},
			{Name: "tag", Type: "TagKind", Modifiers: []string{"private"}, DeclOrder: 1},
			{Name: "hidden", Type: "int", Modifiers: []string{"public"}, MemoryPackIgnore: true, DeclOrder: 2},
			{Name: "_AutoVal_k__BackingField", Type: "long", Modifiers: []string{"private"}, IsBackingField: true, BackingPropertyName: "AutoVal", DeclOrder: 3},
			{Name: "rank", Type: "short", Modifiers: []string{"private"}, DeclOrder: 4},
		},
		Properties: []csharp.PropertyInfo{
			{Name: "AutoVal", Type: "long", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true, MemoryPackIgnore: true, DeclOrder: 5},
			{Name: "Computed", Type: "bool", Modifiers: []string{"public"}, HasGetter: true, DeclOrder: 6},
		},
	}

	registry := registerAll(t, tagEnum, unmanagedStruct)
	mpIndex := memorypack.NewIndex(registry, nil)
	for _, tc := range []struct {
		name string
		opts []schema.Option
	}{
		{name: "standalone WithMemoryPack", opts: []schema.Option{schema.WithMemoryPack()}},
		{name: "shared WithMemoryPackIndex", opts: []schema.Option{schema.WithMemoryPackIndex(mpIndex)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			built, err := schema.Build([]*csharp.ClassInfo{tagEnum, unmanagedStruct}, registry, tc.opts...)
			if err != nil {
				t.Fatalf("Build() error = %v", err)
			}
			decl := findDeclaration(t, built, "PhysicalKey")
			if !decl.IsUnmanaged {
				t.Fatal("PhysicalKey.IsUnmanaged = false, want true")
			}
			gotMembers := make([]string, len(decl.Members))
			for i, m := range decl.Members {
				gotMembers[i] = m.Name
			}
			wantMembers := []string{"tag", "hidden", "AutoVal", "rank"}
			if !slices.Equal(gotMembers, wantMembers) {
				t.Errorf("PhysicalKey members = %v, want %v", gotMembers, wantMembers)
			}
		})
	}
}

func TestBuildMemoryPackRejectsInvalidUnmanagedStructs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		class   *csharp.ClassInfo
		wantErr string
	}{
		{
			name: "zero-field unmanaged struct rejected",
			class: &csharp.ClassInfo{
				Name:                   "EmptyStruct",
				Namespace:              "MX.Stage",
				IsStruct:               true,
				IsMemoryPackable:       true,
				MemoryPackGenerateType: "Object",
				Fields:                 []csharp.FieldInfo{{Name: "Default", Type: "EmptyStruct", Modifiers: []string{"public", "static"}, DeclOrder: 0}},
				Properties:             []csharp.PropertyInfo{{Name: "IsValid", Type: "bool", Modifiers: []string{"public"}, HasGetter: true, DeclOrder: 1}},
			},
			wantErr: "zero-field unmanaged struct",
		},
		{
			name: "unmanaged struct with int? field rejected",
			class: &csharp.ClassInfo{
				Name:                   "NullableShortStruct",
				Namespace:              "MX.Stage",
				IsStruct:               true,
				IsMemoryPackable:       true,
				MemoryPackGenerateType: "Object",
				Fields: []csharp.FieldInfo{
					{Name: "Id", Type: "int", Modifiers: []string{"public"}, DeclOrder: 0},
					{Name: "Maybe", Type: "int?", Modifiers: []string{"private"}, DeclOrder: 1},
				},
			},
			wantErr: "unsupported nullable field",
		},
		{
			name: "unmanaged struct with ignored Nullable<long> rejected",
			class: &csharp.ClassInfo{
				Name:                   "NullableGenericStruct",
				Namespace:              "MX.Stage",
				IsStruct:               true,
				IsMemoryPackable:       true,
				MemoryPackGenerateType: "Object",
				Fields: []csharp.FieldInfo{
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

			reg := registerAll(t, tt.class)
			_, err := schema.Build([]*csharp.ClassInfo{tt.class}, reg, schema.WithMemoryPack())
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Build() error = %v, want substring %q", err, tt.wantErr)
			}
		})
	}
}

func TestBuildMemoryPackAllowsManagedStructWithNullableString(t *testing.T) {
	t.Parallel()

	managed := &csharp.ClassInfo{
		Name: "ManagedNullableStr", Namespace: "MX.Stage", IsStruct: true,
		IsMemoryPackable: true, MemoryPackGenerateType: "Object",
		Fields: []csharp.FieldInfo{{Name: "Label", Type: "string?", Modifiers: []string{"public"}, DeclOrder: 0}},
	}
	reg := registerAll(t, managed)
	built, err := schema.Build([]*csharp.ClassInfo{managed}, reg, schema.WithMemoryPack())
	if err != nil {
		t.Fatalf("Build() unexpected error = %v", err)
	}
	if built.Declarations[0].IsUnmanaged {
		t.Fatal("ManagedNullableStr.IsUnmanaged = true, want false")
	}
}

func TestBuildMemoryPackUnmanagedIgnoresMemberOrderAndFormatterAnnotations(t *testing.T) {
	t.Parallel()

	orderedUnmanaged := &csharp.ClassInfo{
		Name:                   "OrderedUnmanaged",
		Namespace:              "MX.Stage",
		IsStruct:               true,
		IsMemoryPackable:       true,
		MemoryPackGenerateType: "Object",
		Fields: []csharp.FieldInfo{
			{Name: "First", Type: "int", Modifiers: []string{"public"}, HasMemoryPackOrder: true, MemoryPackOrder: 1, DeclOrder: 0},
			{Name: "Second", Type: "int", Modifiers: []string{"public"}, HasMemoryPackOrder: true, MemoryPackOrder: 0, DeclOrder: 1},
			{Name: "_Third_k__BackingField", Type: "int", Modifiers: []string{"private"}, IsBackingField: true, BackingPropertyName: "Third", DeclOrder: 2},
		},
		Properties: []csharp.PropertyInfo{
			{Name: "Third", Type: "int", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true, HasMemoryPackOrder: true, MemoryPackOrder: 0, DeclOrder: 3},
		},
	}
	reg := csharp.NewRegistry()
	if err := reg.Register(orderedUnmanaged); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	built, err := schema.Build([]*csharp.ClassInfo{orderedUnmanaged}, reg, schema.WithMemoryPack())
	if err != nil {
		t.Fatalf("Build() unexpected error for ordered unmanaged struct: %v", err)
	}
	decl := built.Declarations[0]
	if !decl.IsUnmanaged {
		t.Fatal("OrderedUnmanaged.IsUnmanaged = false, want true")
	}
	got := make([]string, len(decl.Members))
	for i, m := range decl.Members {
		got[i] = m.Name
	}
	want := []string{"First", "Second", "Third"}
	if !slices.Equal(got, want) {
		t.Errorf("OrderedUnmanaged members = %v, want physical order %v", got, want)
	}

	orderedManaged := &csharp.ClassInfo{
		Name:                   "OrderedManaged",
		Namespace:              "MX.Stage",
		IsStruct:               true,
		IsMemoryPackable:       true,
		MemoryPackGenerateType: "Object",
		Fields:                 []csharp.FieldInfo{{Name: "Label", Type: "string", Modifiers: []string{"public"}, HasMemoryPackOrder: true, MemoryPackOrder: 0, DeclOrder: 0}},
	}
	regManaged := csharp.NewRegistry()
	if err := regManaged.Register(orderedManaged); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	if _, err := schema.Build([]*csharp.ClassInfo{orderedManaged}, regManaged, schema.WithMemoryPack()); err == nil || !strings.Contains(err.Error(), "unsupported [MemoryPackOrder(0)]") {
		t.Fatalf("managed ordered struct error = %v, want unsupported [MemoryPackOrder(0)]", err)
	}
}

func TestSchemaTypeDefinitionIsMemoryPackOpaqueAndBaseReferrers(t *testing.T) {
	t.Parallel()

	classes := []*csharp.ClassInfo{
		{Name: "OpaqueAbstract", Namespace: "MX", IsAbstract: true},
		{Name: "OpaqueInterface", Namespace: "MX", IsInterface: true},
		{Name: "PackableAbstract", Namespace: "MX", IsAbstract: true, IsMemoryPackable: true},
		{Name: "UnionAbstract", Namespace: "MX", IsAbstract: true, MemoryPackUnions: []csharp.MemoryPackUnion{{Tag: 0, Type: "Concrete"}}},
		{Name: "PackedAttr", Namespace: "MX", BaseTypes: []string{"MemoryPackCustomFormatterAttribute<Fmt, int>"}},
		{Name: "AttrFmtInterface", Namespace: "MX", IsInterface: true, Attributes: []string{"PackedAttr"}},
		{Name: "MidBag", Namespace: "MX", IsAbstract: true, BaseTypes: []string{"System.Collections.ObjectModel.Collection<int>"}},
		{Name: "IndirectCol", Namespace: "MX", IsAbstract: true, BaseTypes: []string{"MidBag"}},
		{Name: "IBase", Namespace: "MX", IsInterface: true},
		{Name: "Outer_IBase", Namespace: "MX", IsInterface: true},
		{Name: "Outer_ISub", Namespace: "MX", IsInterface: true, BaseTypes: []string{"IBase"}},
		{Name: "Concrete", Namespace: "MX", BaseTypes: []string{"Outer.ISub"}},
	}

	reg := csharp.NewRegistry()
	for _, c := range classes {
		if err := reg.Register(c); err != nil {
			t.Fatalf("Register(%s) error = %v", c.Name, err)
		}
	}
	built, err := schema.Build([]*csharp.ClassInfo{classes[11]}, reg, schema.WithMemoryPack(), schema.WithRoots([]string{"MX.Concrete"}))
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	if wantRoots := []string{"MX.Concrete"}; !slices.Equal(built.Roots, wantRoots) {
		t.Errorf("Roots = %v, want %v", built.Roots, wantRoots)
	}
	wantOpaque := map[string]bool{
		"MX.OpaqueAbstract":   true,
		"MX.OpaqueInterface":  true,
		"MX.PackableAbstract": false,
		"MX.UnionAbstract":    false,
		"MX.AttrFmtInterface": false,
		"MX.MidBag":           false,
		"MX.IndirectCol":      false,
		"MX.Concrete":         false,
	}
	for key, want := range wantOpaque {
		def, ok := built.Lookup(key)
		if !ok {
			t.Fatalf("Lookup(%s) not found", key)
		}
		if def.IsMemoryPackOpaque != want {
			t.Errorf("%s.IsMemoryPackOpaque = %v, want %v", key, def.IsMemoryPackOpaque, want)
		}
	}

	if ref, ok := built.SelectedBaseReferrer("MX.Outer_IBase"); !ok || ref != "MX.Concrete" {
		t.Errorf("SelectedBaseReferrer(MX.Outer_IBase) = (%q, %v), want (MX.Concrete, true)", ref, ok)
	}
	if ref, ok := built.SelectedBaseReferrer("MX.IBase"); ok {
		t.Errorf("SelectedBaseReferrer(MX.IBase) = (%q, true), want false", ref)
	}
}

func TestBuildMemoryPackValidatesUnions(t *testing.T) {
	t.Parallel()

	sub := &csharp.ClassInfo{Name: "Sub", Namespace: "MX", IsMemoryPackable: true, MemoryPackGenerateType: "Object"}
	tests := []struct {
		name     string
		base     *csharp.ClassInfo
		selected []*csharp.ClassInfo
		wantErr  string
	}{
		{
			name: "duplicate union tag rejected",
			base: &csharp.ClassInfo{
				Name:             "Base",
				Namespace:        "MX",
				IsAbstract:       true,
				IsMemoryPackable: true,
				MemoryPackUnions: []csharp.MemoryPackUnion{{Tag: 1, Type: "Sub"}, {Tag: 1, Type: "Sub"}},
			},
			selected: []*csharp.ClassInfo{sub},
			wantErr:  "duplicate [MemoryPackUnion] tag 1",
		},
		{
			name: "unresolved union target rejected",
			base: &csharp.ClassInfo{
				Name:             "Base",
				Namespace:        "MX",
				IsAbstract:       true,
				IsMemoryPackable: true,
				MemoryPackUnions: []csharp.MemoryPackUnion{{Tag: 1, Type: "Missing"}},
			},
			selected: []*csharp.ClassInfo{sub},
			wantErr:  "unresolved [MemoryPackUnion(1, typeof(Missing))]",
		},
		{
			name: "unselected union target rejected",
			base: &csharp.ClassInfo{
				Name:             "Base",
				Namespace:        "MX",
				IsAbstract:       true,
				IsMemoryPackable: true,
				MemoryPackUnions: []csharp.MemoryPackUnion{{Tag: 1, Type: "Sub"}},
			},
			selected: nil,
			wantErr:  "is not selected",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			reg := csharp.NewRegistry()
			for _, c := range []*csharp.ClassInfo{tt.base, sub} {
				if err := reg.Register(c); err != nil {
					t.Fatalf("Register(%s) error = %v", c.Name, err)
				}
			}
			sel := append([]*csharp.ClassInfo{tt.base}, tt.selected...)
			if _, err := schema.Build(sel, reg, schema.WithMemoryPack()); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Build() error = %v, want substring %q", err, tt.wantErr)
			}
		})
	}
}
