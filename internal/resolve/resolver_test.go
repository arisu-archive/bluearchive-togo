package resolve_test

import (
	"errors"
	"io"
	"slices"
	"testing"

	"github.com/sirupsen/logrus"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/memorypack"
	"github.com/arisu-archive/bluearchive-togo/internal/resolve"
)

func quietLogger() *logrus.Logger {
	logger := logrus.New()
	logger.SetOutput(io.Discard)
	logger.SetLevel(logrus.ErrorLevel)
	return logger
}

func qualifiedNames(classes []*csharp.ClassInfo) []string {
	out := make([]string, len(classes))
	for i, c := range classes {
		out[i] = c.QualifiedName()
	}
	slices.Sort(out)
	return out
}

func TestResolverUsesOnlyItsConfiguredDependencyExpander(t *testing.T) {
	t.Parallel()

	registry := csharp.NewRegistry()
	root := &csharp.ClassInfo{Name: "Root", Namespace: "MX.Root"}
	extra := &csharp.ClassInfo{Name: "Extra", Namespace: "MX.Extra"}
	for _, class := range []*csharp.ClassInfo{root, extra} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	tests := []struct {
		name    string
		options []resolve.Option
		want    []string
	}{
		{name: "no expander", want: []string{"MX.Root.Root"}},
		{
			name: "explicit expander",
			options: []resolve.Option{resolve.WithDependencyExpander(func(*csharp.ClassInfo, *csharp.Registry) []string {
				return []string{"MX.Extra.Extra"}
			})},
			want: []string{"MX.Extra.Extra", "MX.Root.Root"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			classes, err := resolve.New(registry, nil, quietLogger(), tt.options...).ResolveClasses("MX.Root")
			if err != nil {
				t.Fatalf("ResolveClasses() error = %v", err)
			}
			if got := qualifiedNames(classes); !slices.Equal(got, tt.want) {
				t.Errorf("ResolveClasses() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestResolverNamespaceWildcardAndErrors(t *testing.T) {
	t.Parallel()

	reg := csharp.NewRegistry()
	for _, class := range []*csharp.ClassInfo{
		{Name: "Alpha", Namespace: "MX.Root.Sub"},
		{Name: "Beta", Namespace: "MX.Root"},
		{Name: "Other", Namespace: "MX.Other"},
		{Name: "Mapped", Namespace: "MX.External"},
		{Name: "SysType", Namespace: "System.Text"},
		{Name: "GenericHolder", Namespace: "MX.Root", Fields: []csharp.FieldInfo{{Name: "Item", Type: "T"}}},
	} {
		if err := reg.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	r := resolve.New(reg, map[string]string{"MX.External": "example.com/ext"}, quietLogger())
	classes, err := r.ResolveClasses("MX.Root.*")
	if err != nil {
		t.Fatalf("ResolveClasses(MX.Root.*) error = %v", err)
	}
	want := []string{"MX.Root.Beta", "MX.Root.Sub.Alpha"}
	if got := qualifiedNames(classes); !slices.Equal(got, want) {
		t.Errorf("ResolveClasses(MX.Root.*) = %v, want %v", got, want)
	}

	if _, err := r.ResolveClasses("MX.Missing"); err == nil {
		t.Error("ResolveClasses(MX.Missing) error = nil, want non-nil")
	}
	if _, err := r.ResolveRoots(nil); !errors.Is(err, resolve.ErrEmptyRoots) {
		t.Errorf("ResolveRoots(nil) error = %v, want %v", err, resolve.ErrEmptyRoots)
	}
	if _, err := r.ResolveRoots([]string{"  "}); !errors.Is(err, resolve.ErrEmptyRootName) {
		t.Errorf("ResolveRoots(blank) error = %v, want %v", err, resolve.ErrEmptyRootName)
	}
	if _, err := r.ResolveRoots([]string{"MX.NoSuchRoot"}); err == nil {
		t.Error("ResolveRoots(missing) error = nil, want non-nil")
	}
}

func TestResolverMemoryPackUnmanagedPrivateFieldsAndComputedGetters(t *testing.T) {
	t.Parallel()

	privateKind := &csharp.ClassInfo{
		Name:               "PrivateKind",
		Namespace:          "MX.Stage",
		IsEnum:             true,
		EnumUnderlyingType: "byte",
		EnumValues:         []csharp.EnumValue{{Name: "None", Value: "0"}, {Name: "Primary", Value: "7"}},
	}
	computedOnlyKind := &csharp.ClassInfo{
		Name:       "ComputedOnlyKind",
		Namespace:  "MX.Stage",
		IsEnum:     true,
		EnumValues: []csharp.EnumValue{{Name: "Unused", Value: "0"}},
	}
	entityKey := &csharp.ClassInfo{
		Name:                   "EntityKey",
		Namespace:              "MX.Stage",
		IsStruct:               true,
		IsMemoryPackable:       true,
		MemoryPackGenerateType: "Object",
		Fields: []csharp.FieldInfo{
			{Name: "kind", Type: "PrivateKind", Modifiers: []string{"private"}, DeclOrder: 0},
			{Name: "id", Type: "long", Modifiers: []string{"private"}, DeclOrder: 1},
		},
		Properties: []csharp.PropertyInfo{
			{Name: "ComputedKind", Type: "ComputedOnlyKind", Modifiers: []string{"public"}, HasGetter: true, DeclOrder: 2},
		},
	}
	holder := &csharp.ClassInfo{
		Name:                   "Holder",
		Namespace:              "MX.Stage",
		IsMemoryPackable:       true,
		MemoryPackGenerateType: "Object",
		Fields: []csharp.FieldInfo{
			{Name: "Key", Type: "EntityKey", Modifiers: []string{"public"}, DeclOrder: 0},
		},
	}

	registry := csharp.NewRegistry()
	for _, class := range []*csharp.ClassInfo{privateKind, computedOnlyKind, entityKey, holder} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	mpIndex := memorypack.NewIndex(registry, nil)
	resolver := resolve.New(
		registry,
		nil,
		quietLogger(),
		resolve.WithDependencyExpander(resolve.MemoryPackDependencies),
		resolve.WithMemoryPackIndex(mpIndex),
	)

	classes, err := resolver.ResolveRoots([]string{"MX.Stage.Holder", "MX.Stage.Holder"})
	if err != nil {
		t.Fatalf("ResolveRoots() error = %v", err)
	}
	want := []string{"MX.Stage.EntityKey", "MX.Stage.Holder", "MX.Stage.PrivateKind"}
	if got := qualifiedNames(classes); !slices.Equal(got, want) {
		t.Errorf("ResolveRoots() = %v, want %v", got, want)
	}
	if !mpIndex.IsUnmanaged("MX.Stage.EntityKey") {
		t.Fatal("IsUnmanaged(MX.Stage.EntityKey) = false, want true")
	}
}

func TestResolverMemoryPackEnclosingNamespacePrecedenceOverUnrelatedType(t *testing.T) {
	t.Parallel()

	parentTag := &csharp.ClassInfo{
		Name:               "TagKind",
		Namespace:          "App",
		IsEnum:             true,
		EnumUnderlyingType: "byte",
		EnumValues:         []csharp.EnumValue{{Name: "Zero", Value: "0"}, {Name: "Primary", Value: "1"}},
	}
	unrelatedTag := &csharp.ClassInfo{
		Name:               "TagKind",
		Namespace:          "Other",
		IsEnum:             true,
		EnumUnderlyingType: "byte",
		EnumValues:         []csharp.EnumValue{{Name: "Wrong", Value: "8"}},
	}
	derivedOnly := &csharp.ClassInfo{
		Name:       "DerivedOnly",
		Namespace:  "App.Stage",
		IsEnum:     true,
		EnumValues: []csharp.EnumValue{{Name: "No", Value: "0"}},
	}
	lookupKey := &csharp.ClassInfo{
		Name:                   "LookupKey",
		Namespace:              "App.Stage",
		IsStruct:               true,
		IsMemoryPackable:       true,
		MemoryPackGenerateType: "Object",
		Fields: []csharp.FieldInfo{
			{Name: "tag", Type: "TagKind", Modifiers: []string{"private"}, DeclOrder: 0},
			{Name: "id", Type: "long", Modifiers: []string{"private"}, DeclOrder: 1},
			{Name: "rank", Type: "short", Modifiers: []string{"private"}, DeclOrder: 2},
		},
		Properties: []csharp.PropertyInfo{
			{Name: "Kind", Type: "DerivedOnly", Modifiers: []string{"public"}, HasGetter: true, DeclOrder: 3},
		},
	}
	record := &csharp.ClassInfo{
		Name:                   "RecordDAO",
		Namespace:              "App.Stage",
		IsMemoryPackable:       true,
		MemoryPackGenerateType: "Object",
		Fields: []csharp.FieldInfo{
			{Name: "Value", Type: "LookupKey", Modifiers: []string{"public"}, DeclOrder: 0},
		},
	}

	reg := csharp.NewRegistry()
	for _, class := range []*csharp.ClassInfo{parentTag, unrelatedTag, derivedOnly, lookupKey, record} {
		if err := reg.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	mpIndex := memorypack.NewIndex(reg, nil)
	resolver := resolve.New(
		reg,
		nil,
		quietLogger(),
		resolve.WithDependencyExpander(resolve.MemoryPackDependencies),
		resolve.WithMemoryPackIndex(mpIndex),
	)
	classes, err := resolver.ResolveRoots([]string{"App.Stage.RecordDAO"})
	if err != nil {
		t.Fatalf("ResolveRoots() error = %v", err)
	}
	want := []string{"App.Stage.LookupKey", "App.Stage.RecordDAO", "App.TagKind"}
	if got := qualifiedNames(classes); !slices.Equal(got, want) {
		t.Errorf("ResolveRoots() = %v, want %v", got, want)
	}
	if !mpIndex.IsUnmanaged("App.Stage.LookupKey") {
		t.Fatal("LookupKey must be classified as unmanaged via enclosing App.TagKind")
	}
}

func TestResolverMemoryPackNonGenericCollectionBaseClassPreserved(t *testing.T) {
	t.Parallel()

	for _, baseSpelling := range []string{"Check.Collection", "Collection"} {
		t.Run(baseSpelling, func(t *testing.T) {
			t.Parallel()

			baseCol := &csharp.ClassInfo{
				Name:       "Collection",
				Namespace:  "Check",
				IsAbstract: true,
				Fields: []csharp.FieldInfo{
					{Name: "Id", Type: "int", Modifiers: []string{"public"}, DeclOrder: 0},
				},
			}
			child := &csharp.ClassInfo{
				Name:                   "Child",
				Namespace:              "Check",
				IsMemoryPackable:       true,
				MemoryPackGenerateType: "Object",
				BaseTypes:              []string{baseSpelling},
				Fields: []csharp.FieldInfo{
					{Name: "Extra", Type: "int", Modifiers: []string{"public"}, DeclOrder: 0},
				},
			}
			reg := csharp.NewRegistry()
			for _, c := range []*csharp.ClassInfo{baseCol, child} {
				if err := reg.Register(c); err != nil {
					t.Fatalf("Register(%s) error = %v", c.Name, err)
				}
			}
			mpIndex := memorypack.NewIndex(reg, nil)
			resolver := resolve.New(
				reg,
				nil,
				quietLogger(),
				resolve.WithDependencyExpander(resolve.MemoryPackDependencies),
				resolve.WithMemoryPackIndex(mpIndex),
			)
			classes, err := resolver.ResolveRoots([]string{"Check.Child"})
			if err != nil {
				t.Fatalf("ResolveRoots() error = %v", err)
			}
			want := []string{"Check.Child", "Check.Collection"}
			if got := qualifiedNames(classes); !slices.Equal(got, want) {
				t.Errorf("ResolveRoots(%s) = %v, want %v", baseSpelling, got, want)
			}
		})
	}
}

func newOpaqueBaseRegistry(t *testing.T, extra ...*csharp.ClassInfo) *csharp.Registry {
	t.Helper()
	reg := csharp.NewRegistry()
	baseClasses := []*csharp.ClassInfo{
		{Name: "UnresolvedDep", Namespace: "MX.Stage"},
		{Name: "OpaqueBase", Namespace: "MX.Stage", IsAbstract: true},
		{
			Name: "OpaqueShape", Namespace: "MX.Stage", IsAbstract: true, BaseTypes: []string{"OpaqueBase"},
			Fields: []csharp.FieldInfo{{Name: "Dep", Type: "UnresolvedDep", Modifiers: []string{"public"}, DeclOrder: 0}},
		},
		{
			Name: "OpaqueIface", Namespace: "MX.Stage", IsInterface: true,
			Properties: []csharp.PropertyInfo{{Name: "Dep", Type: "UnresolvedDep", Modifiers: []string{"public"}, HasGetter: true, DeclOrder: 0}},
		},
		{Name: "PackableNoUnion", Namespace: "MX.Stage", IsAbstract: true, IsMemoryPackable: true, MemoryPackGenerateType: "Object"},
		{Name: "ShapeBag", Namespace: "MX.Stage", IsMemoryPackable: true, MemoryPackGenerateType: "Collection", BaseTypes: []string{"Collection<OpaqueShape>"}},
		{Name: "IfaceKeyedBag", Namespace: "MX.Stage", IsMemoryPackable: true, MemoryPackGenerateType: "Collection", BaseTypes: []string{"KeyedCollection<int, OpaqueIface>"}},
	}
	for _, c := range append(baseClasses, extra...) {
		if err := reg.Register(c); err != nil {
			t.Fatalf("Register(%s) error = %v", c.Name, err)
		}
	}
	return reg
}

func opaqueRoot(fields []csharp.FieldInfo, bases ...string) *csharp.ClassInfo {
	return &csharp.ClassInfo{
		Name:                   "Root",
		Namespace:              "MX.Stage",
		IsMemoryPackable:       true,
		MemoryPackGenerateType: "Object",
		BaseTypes:              bases,
		Fields:                 fields,
	}
}

func TestResolverMemoryPackOpaqueCollectionElements(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		root *csharp.ClassInfo
		want []string
	}{
		{
			name: "collection array dict and collection subclass skip opaque types",
			root: opaqueRoot([]csharp.FieldInfo{
				{Name: "ListShapes", Type: "List<OpaqueShape>", Modifiers: []string{"public"}, DeclOrder: 0},
				{Name: "ArrShapes", Type: "OpaqueShape[]", Modifiers: []string{"public"}, DeclOrder: 1},
				{Name: "DictIfaces", Type: "Dictionary<int, OpaqueIface>", Modifiers: []string{"public"}, DeclOrder: 2},
				{Name: "Bag", Type: "ShapeBag", Modifiers: []string{"public"}, DeclOrder: 3},
				{Name: "KeyedBag", Type: "IfaceKeyedBag", Modifiers: []string{"public"}, DeclOrder: 4},
			}),
			want: []string{"MX.Stage.IfaceKeyedBag", "MX.Stage.Root", "MX.Stage.ShapeBag"},
		},
		{
			name: "bare field pulls opaque type into closure",
			root: opaqueRoot([]csharp.FieldInfo{{Name: "Direct", Type: "OpaqueShape", Modifiers: []string{"public"}, DeclOrder: 0}}),
			want: []string{"MX.Stage.OpaqueBase", "MX.Stage.OpaqueShape", "MX.Stage.Root", "MX.Stage.UnresolvedDep"},
		},
		{
			name: "nullable shorthand and generic pull opaque type into closure",
			root: opaqueRoot([]csharp.FieldInfo{
				{Name: "MaybeShape", Type: "OpaqueShape?", Modifiers: []string{"public"}, DeclOrder: 0},
				{Name: "MaybeIface", Type: "Nullable<OpaqueIface>", Modifiers: []string{"public"}, DeclOrder: 1},
			}),
			want: []string{"MX.Stage.OpaqueBase", "MX.Stage.OpaqueIface", "MX.Stage.OpaqueShape", "MX.Stage.Root", "MX.Stage.UnresolvedDep"},
		},
		{
			name: "base class pulls opaque abstract type into closure",
			root: opaqueRoot(nil, "OpaqueShape"),
			want: []string{"MX.Stage.OpaqueBase", "MX.Stage.OpaqueShape", "MX.Stage.Root", "MX.Stage.UnresolvedDep"},
		},
		{
			name: "packable abstract without union in list enters closure",
			root: opaqueRoot([]csharp.FieldInfo{{Name: "Items", Type: "List<PackableNoUnion>", Modifiers: []string{"public"}, DeclOrder: 0}}),
			want: []string{"MX.Stage.PackableNoUnion", "MX.Stage.Root"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			reg := newOpaqueBaseRegistry(t, tt.root)
			mpIndex := memorypack.NewIndex(reg, nil)
			resolver := resolve.New(
				reg,
				nil,
				quietLogger(),
				resolve.WithDependencyExpander(resolve.MemoryPackDependencies),
				resolve.WithMemoryPackIndex(mpIndex),
			)
			classes, err := resolver.ResolveRoots([]string{"MX.Stage.Root"})
			if err != nil {
				t.Fatalf("ResolveRoots() error = %v", err)
			}
			if got := qualifiedNames(classes); !slices.Equal(got, tt.want) {
				t.Errorf("ResolveRoots() = %v, want %v", got, tt.want)
			}
		})
	}
}
