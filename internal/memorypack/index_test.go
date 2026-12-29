package memorypack_test

import (
	"slices"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/memorypack"
)

func unmanagedTestClasses() []*csharp.ClassInfo {
	return []*csharp.ClassInfo{
		{Name: "TagKind", Namespace: "App", IsEnum: true, EnumUnderlyingType: "byte"},
		{
			Name: "EntityKey", Namespace: "App.Stage", IsStruct: true, IsMemoryPackable: true, MemoryPackGenerateType: "Object",
			Fields: []csharp.FieldInfo{
				{Name: "tag", Type: "TagKind", Modifiers: []string{"private"}, DeclOrder: 0},
				{Name: "id", Type: "long", Modifiers: []string{"private"}, DeclOrder: 1},
			},
		},
		{
			Name: "WrapperStruct", Namespace: "App.Stage", IsStruct: true, IsMemoryPackable: true, MemoryPackGenerateType: "Object",
			Fields: []csharp.FieldInfo{
				{Name: "Key", Type: "EntityKey", Modifiers: []string{"public"}, DeclOrder: 0},
				{Name: "Pos", Type: "UnityEngine.Vector3", Modifiers: []string{"public"}, DeclOrder: 1},
			},
		},
		{
			Name: "ManagedStruct", Namespace: "App.Stage", IsStruct: true, IsMemoryPackable: true, MemoryPackGenerateType: "Object",
			Fields: []csharp.FieldInfo{{Name: "Label", Type: "string", Modifiers: []string{"public"}, DeclOrder: 0}},
		},
		{Name: "CustomFmtAttr", Namespace: "App.Stage", BaseTypes: []string{"MemoryPackCustomFormatterAttribute<CustomFmt, int>"}},
		{
			Name: "FormattedStruct", Namespace: "App.Stage", IsStruct: true, IsMemoryPackable: true, Attributes: []string{"CustomFmtAttr"},
			Fields: []csharp.FieldInfo{{Name: "Value", Type: "int", Modifiers: []string{"public"}, DeclOrder: 0}},
		},
		{
			Name: "VersionedStruct", Namespace: "App.Stage", IsStruct: true, IsMemoryPackable: true, MemoryPackGenerateType: "VersionTolerant",
			Fields: []csharp.FieldInfo{{Name: "Value", Type: "int", Modifiers: []string{"public"}, DeclOrder: 0}},
		},
	}
}

func TestIndexUnmanagedClassificationAndDefensiveCopy(t *testing.T) {
	t.Parallel()

	reg := csharp.NewRegistry()
	for _, class := range unmanagedTestClasses() {
		if err := reg.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	idx := memorypack.NewIndex(reg, nil)
	for _, tc := range []struct {
		key  string
		want bool
	}{
		{key: "App.Stage.EntityKey", want: true},
		{key: "App.Stage.WrapperStruct", want: true},
		{key: "App.Stage.ManagedStruct", want: false},
		{key: "App.Stage.FormattedStruct", want: false},
		{key: "App.Stage.VersionedStruct", want: false},
	} {
		if got := idx.IsUnmanaged(tc.key); got != tc.want {
			t.Errorf("IsUnmanaged(%s) = %v, want %v", tc.key, got, tc.want)
		}
	}

	copied := idx.UnmanagedStructs()
	copied["App.Stage.EntityKey"] = false
	if !idx.IsUnmanaged("App.Stage.EntityKey") {
		t.Fatal("UnmanagedStructs() returned an aliased map instead of a defensive copy")
	}
}

func TestIndexIsOpaqueAndCollectionSubclass(t *testing.T) {
	t.Parallel()

	reg := csharp.NewRegistry()
	classes := []*csharp.ClassInfo{
		{Name: "OpaqueAbstract", Namespace: "MX", IsAbstract: true},
		{Name: "OpaqueInterface", Namespace: "MX", IsInterface: true},
		{Name: "PackableAbstract", Namespace: "MX", IsAbstract: true, IsMemoryPackable: true},
		{Name: "UnionAbstract", Namespace: "MX", IsAbstract: true, MemoryPackUnions: []csharp.MemoryPackUnion{{Tag: 0, Type: "Concrete"}}},
		{Name: "PackedAttr", Namespace: "MX", BaseTypes: []string{"MemoryPackCustomFormatterAttribute<Fmt, int>"}},
		{Name: "AttrFmtInterface", Namespace: "MX", IsInterface: true, Attributes: []string{"PackedAttr"}},
		{Name: "MidBag", Namespace: "MX", IsAbstract: true, BaseTypes: []string{"System.Collections.ObjectModel.Collection<int>"}},
		{Name: "IndirectBag", Namespace: "MX", IsAbstract: true, BaseTypes: []string{"MidBag"}},
		{Name: "Concrete", Namespace: "MX"},
	}
	for _, class := range classes {
		if err := reg.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	idx := memorypack.NewIndex(reg, nil)
	wantOpaque := map[string]bool{
		"MX.OpaqueAbstract":   true,
		"MX.OpaqueInterface":  true,
		"MX.PackableAbstract": false,
		"MX.UnionAbstract":    false,
		"MX.AttrFmtInterface": false,
		"MX.MidBag":           false,
		"MX.IndirectBag":      false,
		"MX.Concrete":         false,
	}
	for key, want := range wantOpaque {
		class, ok := reg.Lookup(key)
		if !ok {
			t.Fatalf("Lookup(%s) missing", key)
		}
		if got := idx.IsOpaque(class); got != want {
			t.Errorf("IsOpaque(%s) = %v, want %v", key, got, want)
		}
	}

	indirect, _ := reg.Lookup("MX.IndirectBag")
	if !idx.IsCollectionSubclass(indirect) {
		t.Error("IsCollectionSubclass(MX.IndirectBag) = false, want true")
	}
}

func TestUnionDependenciesAndHelperClassDetection(t *testing.T) {
	t.Parallel()

	reg := csharp.NewRegistry()
	base := &csharp.ClassInfo{
		Name:      "BaseCmd",
		Namespace: "MX.Stage",
		MemoryPackUnions: []csharp.MemoryPackUnion{
			{Tag: 2, Type: "SubB"},
			{Tag: 1, Type: "SubA"},
			{Tag: 3, Type: "SubA"},
		},
	}
	for _, c := range []*csharp.ClassInfo{
		base,
		{Name: "SubA", Namespace: "MX.Stage"},
		{Name: "SubB", Namespace: "MX.Stage"},
	} {
		if err := reg.Register(c); err != nil {
			t.Fatalf("Register(%s) error = %v", c.Name, err)
		}
	}

	got := memorypack.UnionDependencies(base, reg)
	want := []string{"MX.Stage.SubA", "MX.Stage.SubB"}
	if !slices.Equal(got, want) {
		t.Fatalf("UnionDependencies() = %v, want %v", got, want)
	}

	formatter := &csharp.ClassInfo{
		Name:      "FooFormatter",
		BaseTypes: []string{"MemoryPack.MemoryPackFormatter<Foo>"},
	}
	closure := &csharp.ClassInfo{
		Name:       "__c",
		Attributes: []string{"System.Runtime.CompilerServices.CompilerGeneratedAttribute"},
	}
	normal := &csharp.ClassInfo{
		Name:             "RealModel",
		IsMemoryPackable: true,
	}
	if !memorypack.IsHelperClass(formatter) {
		t.Error("IsHelperClass(formatter) = false, want true")
	}
	if !memorypack.IsHelperClass(closure) {
		t.Error("IsHelperClass(closure) = false, want true")
	}
	if memorypack.IsHelperClass(normal) {
		t.Error("IsHelperClass(normal) = true, want false")
	}
}
