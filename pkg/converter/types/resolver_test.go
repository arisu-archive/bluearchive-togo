package types

import (
	"reflect"
	"sort"
	"testing"

	"github.com/sirupsen/logrus"
)

func TestResolverUsesOnlyItsConfiguredDependencyExpander(t *testing.T) {
	t.Parallel()

	registry := NewRegistry()
	root := &ClassInfo{Name: "Root", Namespace: "MX.Root"}
	extra := &ClassInfo{Name: "Extra", Namespace: "MX.Extra"}
	for _, class := range []*ClassInfo{root, extra} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	tests := []struct {
		name    string
		options []ResolverOption
		want    []string
	}{
		{name: "no expander", want: []string{"MX.Root.Root"}},
		{
			name: "explicit expander",
			options: []ResolverOption{WithDependencyExpander(func(*ClassInfo, *Registry) []string {
				return []string{"MX.Extra.Extra"}
			})},
			want: []string{"MX.Extra.Extra", "MX.Root.Root"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			classes, err := NewResolver(registry, nil, logrus.New(), tt.options...).ResolveClasses("MX.Root")
			if err != nil {
				t.Fatalf("ResolveClasses() error = %v", err)
			}
			got := make([]string, len(classes))
			for i, class := range classes {
				got[i] = class.Namespace + "." + class.Name
			}
			sort.Strings(got)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ResolveClasses() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestConverterDependenciesReturnsTBGEncounterSubclasses(t *testing.T) {
	t.Parallel()

	base := &ClassInfo{Name: "TBGEncounterDB", Namespace: "MX", JsonConverter: "TBGEncounterDBConverter"}
	battle := &ClassInfo{Name: "TBGBattleEncounterDB", Namespace: "MX.Sub", BaseTypes: []string{"TBGEncounterDB"}}
	registry := NewRegistry()
	for _, class := range []*ClassInfo{base, battle} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	got := ConverterDependencies(base, registry)
	want := []string{"MX.Sub.TBGBattleEncounterDB"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ConverterDependencies() = %v, want %v", got, want)
	}
}

func TestResolverMemoryPackUnmanagedPrivateFieldsAndComputedGetters(t *testing.T) {
	t.Parallel()

	privateKind := &ClassInfo{
		Name:               "PrivateKind",
		Namespace:          "MX.Stage",
		IsEnum:             true,
		EnumUnderlyingType: "byte",
		EnumValues:         []EnumValue{{Name: "None", Value: "0"}, {Name: "Primary", Value: "7"}},
	}
	computedOnlyKind := &ClassInfo{
		Name:       "ComputedOnlyKind",
		Namespace:  "MX.Stage",
		IsEnum:     true,
		EnumValues: []EnumValue{{Name: "Unused", Value: "0"}},
	}
	entityKey := &ClassInfo{
		Name:                   "EntityKey",
		Namespace:              "MX.Stage",
		IsStruct:               true,
		IsMemoryPackable:       true,
		MemoryPackGenerateType: "Object",
		Fields: []FieldInfo{
			{Name: "kind", Type: "PrivateKind", Modifiers: []string{"private"}, DeclOrder: 0},
			{Name: "id", Type: "long", Modifiers: []string{"private"}, DeclOrder: 1},
		},
		Properties: []PropertyInfo{
			{Name: "ComputedKind", Type: "ComputedOnlyKind", Modifiers: []string{"public"}, HasGetter: true, DeclOrder: 2},
		},
	}
	holder := &ClassInfo{
		Name:                   "Holder",
		Namespace:              "MX.Stage",
		IsMemoryPackable:       true,
		MemoryPackGenerateType: "Object",
		Fields: []FieldInfo{
			{Name: "Key", Type: "EntityKey", Modifiers: []string{"public"}, DeclOrder: 0},
		},
	}

	registry := NewRegistry()
	for _, class := range []*ClassInfo{privateKind, computedOnlyKind, entityKey, holder} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	logger := logrus.New()
	logger.SetLevel(logrus.ErrorLevel)
	resolver := NewResolver(
		registry,
		nil,
		logger,
		WithDependencyExpander(MemoryPackDependencies),
		WithMemoryPackMode(true),
	)

	classes, err := resolver.ResolveRoots([]string{"MX.Stage.Holder"})
	if err != nil {
		t.Fatalf("ResolveRoots() error = %v", err)
	}
	got := make([]string, len(classes))
	for i, class := range classes {
		got[i] = class.Namespace + "." + class.Name
	}
	sort.Strings(got)
	want := []string{"MX.Stage.EntityKey", "MX.Stage.Holder", "MX.Stage.PrivateKind"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ResolveRoots() = %v, want %v (must include private field enum and exclude computed getter enum)", got, want)
	}

	unmanaged := resolver.UnmanagedStructs()
	if !unmanaged["MX.Stage.EntityKey"] {
		t.Fatalf("UnmanagedStructs()[MX.Stage.EntityKey] = false, want true")
	}
	// Mutating returned copy must not affect resolver cache.
	unmanaged["MX.Stage.EntityKey"] = false
	if !resolver.UnmanagedStructs()["MX.Stage.EntityKey"] {
		t.Fatalf("UnmanagedStructs() returned aliased map instead of defensive copy")
	}
}

func TestResolverMemoryPackEnclosingNamespacePrecedenceOverUnrelatedType(t *testing.T) {
	t.Parallel()

	parentTag := &ClassInfo{
		Name:               "TagKind",
		Namespace:          "App",
		IsEnum:             true,
		EnumUnderlyingType: "byte",
		EnumValues:         []EnumValue{{Name: "Zero", Value: "0"}, {Name: "Primary", Value: "1"}},
	}
	unrelatedTag := &ClassInfo{
		Name:               "TagKind",
		Namespace:          "Other",
		IsEnum:             true,
		EnumUnderlyingType: "byte",
		EnumValues:         []EnumValue{{Name: "Wrong", Value: "8"}},
	}
	derivedOnly := &ClassInfo{
		Name:       "DerivedOnly",
		Namespace:  "App.Stage",
		IsEnum:     true,
		EnumValues: []EnumValue{{Name: "No", Value: "0"}},
	}
	lookupKey := &ClassInfo{
		Name:                   "LookupKey",
		Namespace:              "App.Stage",
		IsStruct:               true,
		IsMemoryPackable:       true,
		MemoryPackGenerateType: "Object",
		Fields: []FieldInfo{
			{Name: "tag", Type: "TagKind", Modifiers: []string{"private"}, DeclOrder: 0},
			{Name: "id", Type: "long", Modifiers: []string{"private"}, DeclOrder: 1},
			{Name: "rank", Type: "short", Modifiers: []string{"private"}, DeclOrder: 2},
		},
		Properties: []PropertyInfo{
			{Name: "Kind", Type: "DerivedOnly", Modifiers: []string{"public"}, HasGetter: true, DeclOrder: 3},
		},
	}
	record := &ClassInfo{
		Name:                   "RecordDAO",
		Namespace:              "App.Stage",
		IsMemoryPackable:       true,
		MemoryPackGenerateType: "Object",
		Fields: []FieldInfo{
			{Name: "Value", Type: "LookupKey", Modifiers: []string{"public"}, DeclOrder: 0},
		},
	}

	reg := NewRegistry()
	for _, class := range []*ClassInfo{parentTag, unrelatedTag, derivedOnly, lookupKey, record} {
		if err := reg.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	logger := logrus.New()
	logger.SetLevel(logrus.ErrorLevel)
	resolver := NewResolver(
		reg,
		nil,
		logger,
		WithDependencyExpander(MemoryPackDependencies),
		WithMemoryPackMode(true),
	)
	classes, err := resolver.ResolveRoots([]string{"App.Stage.RecordDAO"})
	if err != nil {
		t.Fatalf("ResolveRoots() error = %v", err)
	}
	got := make([]string, len(classes))
	for i, c := range classes {
		got[i] = c.Namespace + "." + c.Name
	}
	sort.Strings(got)
	want := []string{"App.Stage.LookupKey", "App.Stage.RecordDAO", "App.TagKind"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ResolveRoots() = %v, want %v", got, want)
	}
	if !resolver.UnmanagedStructs()["App.Stage.LookupKey"] {
		t.Fatalf("LookupKey must be classified as unmanaged via enclosing App.TagKind")
	}
}

func TestResolverMemoryPackNonGenericCollectionBaseClassPreserved(t *testing.T) {
	t.Parallel()

	for _, baseSpelling := range []string{"Check.Collection", "Collection"} {
		t.Run(baseSpelling, func(t *testing.T) {
			t.Parallel()
			baseCol := &ClassInfo{
				Name:       "Collection",
				Namespace:  "Check",
				IsAbstract: true,
				Fields: []FieldInfo{
					{Name: "Id", Type: "int", Modifiers: []string{"public"}, DeclOrder: 0},
				},
			}
			child := &ClassInfo{
				Name:                   "Child",
				Namespace:              "Check",
				IsMemoryPackable:       true,
				MemoryPackGenerateType: "Object",
				BaseTypes:              []string{baseSpelling},
				Fields: []FieldInfo{
					{Name: "Extra", Type: "int", Modifiers: []string{"public"}, DeclOrder: 0},
				},
			}
			reg := NewRegistry()
			for _, c := range []*ClassInfo{baseCol, child} {
				if err := reg.Register(c); err != nil {
					t.Fatalf("Register(%s) error = %v", c.Name, err)
				}
			}
			logger := logrus.New()
			logger.SetLevel(logrus.ErrorLevel)
			resolver := NewResolver(
				reg,
				nil,
				logger,
				WithDependencyExpander(MemoryPackDependencies),
				WithMemoryPackMode(true),
			)
			classes, err := resolver.ResolveRoots([]string{"Check.Child"})
			if err != nil {
				t.Fatalf("ResolveRoots() error = %v", err)
			}
			got := make([]string, len(classes))
			for i, c := range classes {
				got[i] = c.Namespace + "." + c.Name
			}
			sort.Strings(got)
			want := []string{"Check.Child", "Check.Collection"}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("ResolveRoots(%s) = %v, want %v", baseSpelling, got, want)
			}
		})
	}
}

func TestResolverMemoryPackOpaqueCollectionElements(t *testing.T) {
	t.Parallel()

	newBaseRegistry := func(t *testing.T, extra ...*ClassInfo) *Registry {
		t.Helper()
		reg := NewRegistry()
		baseClasses := []*ClassInfo{
			{
				Name:      "UnresolvedDep",
				Namespace: "MX.Stage",
			},
			{
				Name:       "OpaqueBase",
				Namespace:  "MX.Stage",
				IsAbstract: true,
			},
			{
				Name:       "OpaqueShape",
				Namespace:  "MX.Stage",
				IsAbstract: true,
				BaseTypes:  []string{"OpaqueBase"},
				Fields: []FieldInfo{
					{Name: "Dep", Type: "UnresolvedDep", Modifiers: []string{"public"}, DeclOrder: 0},
				},
			},
			{
				Name:        "OpaqueIface",
				Namespace:   "MX.Stage",
				IsInterface: true,
				Properties: []PropertyInfo{
					{Name: "Dep", Type: "UnresolvedDep", Modifiers: []string{"public"}, HasGetter: true, DeclOrder: 0},
				},
			},
			{
				Name:                   "PackableNoUnion",
				Namespace:              "MX.Stage",
				IsAbstract:             true,
				IsMemoryPackable:       true,
				MemoryPackGenerateType: "Object",
			},
			{
				Name:                   "ShapeBag",
				Namespace:              "MX.Stage",
				IsMemoryPackable:       true,
				MemoryPackGenerateType: "Collection",
				BaseTypes:              []string{"Collection<OpaqueShape>"},
			},
			{
				Name:                   "IfaceKeyedBag",
				Namespace:              "MX.Stage",
				IsMemoryPackable:       true,
				MemoryPackGenerateType: "Collection",
				BaseTypes:              []string{"KeyedCollection<int, OpaqueIface>"},
			},
		}
		for _, c := range append(baseClasses, extra...) {
			if err := reg.Register(c); err != nil {
				t.Fatalf("Register(%s) error = %v", c.Name, err)
			}
		}
		return reg
	}

	tests := []struct {
		name  string
		extra []*ClassInfo
		want  []string
	}{
		{
			name: "collection array dict and collection subclass skip opaque types",
			extra: []*ClassInfo{
				{
					Name:                   "Root",
					Namespace:              "MX.Stage",
					IsMemoryPackable:       true,
					MemoryPackGenerateType: "Object",
					Fields: []FieldInfo{
						{Name: "ListShapes", Type: "List<OpaqueShape>", Modifiers: []string{"public"}, DeclOrder: 0},
						{Name: "ArrShapes", Type: "OpaqueShape[]", Modifiers: []string{"public"}, DeclOrder: 1},
						{Name: "DictIfaces", Type: "Dictionary<int, OpaqueIface>", Modifiers: []string{"public"}, DeclOrder: 2},
						{Name: "Bag", Type: "ShapeBag", Modifiers: []string{"public"}, DeclOrder: 3},
						{Name: "KeyedBag", Type: "IfaceKeyedBag", Modifiers: []string{"public"}, DeclOrder: 4},
					},
				},
			},
			want: []string{"MX.Stage.IfaceKeyedBag", "MX.Stage.Root", "MX.Stage.ShapeBag"},
		},
		{
			name: "bare field pulls opaque type into closure",
			extra: []*ClassInfo{
				{
					Name:                   "Root",
					Namespace:              "MX.Stage",
					IsMemoryPackable:       true,
					MemoryPackGenerateType: "Object",
					Fields: []FieldInfo{
						{Name: "Direct", Type: "OpaqueShape", Modifiers: []string{"public"}, DeclOrder: 0},
					},
				},
			},
			want: []string{"MX.Stage.OpaqueBase", "MX.Stage.OpaqueShape", "MX.Stage.Root", "MX.Stage.UnresolvedDep"},
		},
		{
			name: "nullable shorthand and generic pull opaque type into closure",
			extra: []*ClassInfo{
				{
					Name:                   "Root",
					Namespace:              "MX.Stage",
					IsMemoryPackable:       true,
					MemoryPackGenerateType: "Object",
					Fields: []FieldInfo{
						{Name: "MaybeShape", Type: "OpaqueShape?", Modifiers: []string{"public"}, DeclOrder: 0},
						{Name: "MaybeIface", Type: "Nullable<OpaqueIface>", Modifiers: []string{"public"}, DeclOrder: 1},
					},
				},
			},
			want: []string{"MX.Stage.OpaqueBase", "MX.Stage.OpaqueIface", "MX.Stage.OpaqueShape", "MX.Stage.Root", "MX.Stage.UnresolvedDep"},
		},
		{
			name: "base class pulls opaque abstract type into closure",
			extra: []*ClassInfo{
				{
					Name:                   "Root",
					Namespace:              "MX.Stage",
					IsMemoryPackable:       true,
					MemoryPackGenerateType: "Object",
					BaseTypes:              []string{"OpaqueShape"},
				},
			},
			want: []string{"MX.Stage.OpaqueBase", "MX.Stage.OpaqueShape", "MX.Stage.Root", "MX.Stage.UnresolvedDep"},
		},
		{
			name: "packable abstract without union in list enters closure",
			extra: []*ClassInfo{
				{
					Name:                   "Root",
					Namespace:              "MX.Stage",
					IsMemoryPackable:       true,
					MemoryPackGenerateType: "Object",
					Fields: []FieldInfo{
						{Name: "Items", Type: "List<PackableNoUnion>", Modifiers: []string{"public"}, DeclOrder: 0},
					},
				},
			},
			want: []string{"MX.Stage.PackableNoUnion", "MX.Stage.Root"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			reg := newBaseRegistry(t, tt.extra...)
			logger := logrus.New()
			logger.SetLevel(logrus.ErrorLevel)
			resolver := NewResolver(
				reg,
				nil,
				logger,
				WithDependencyExpander(MemoryPackDependencies),
				WithMemoryPackMode(true),
			)
			classes, err := resolver.ResolveRoots([]string{"MX.Stage.Root"})
			if err != nil {
				t.Fatalf("ResolveRoots() error = %v", err)
			}
			got := make([]string, len(classes))
			for i, c := range classes {
				got[i] = c.Namespace + "." + c.Name
			}
			sort.Strings(got)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ResolveRoots() = %v, want %v", got, tt.want)
			}
		})
	}
}
