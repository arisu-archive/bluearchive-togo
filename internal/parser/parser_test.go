package parser_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/memorypack"
	"github.com/arisu-archive/bluearchive-togo/internal/parser"
)

func parseFixture(t *testing.T, name string) map[string]*csharp.ClassInfo {
	t.Helper()

	classes, err := parser.NewParser().ParseFile(t.Context(), filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("ParseFile(%s) error = %v", name, err)
	}
	byName := make(map[string]*csharp.ClassInfo, len(classes))
	for _, class := range classes {
		byName[class.Name] = class
	}
	return byName
}

func fieldByName(t *testing.T, class *csharp.ClassInfo, name string) csharp.FieldInfo {
	t.Helper()
	for _, f := range class.Fields {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("field %q not found on %s", name, class.Name)
	return csharp.FieldInfo{}
}

func propByName(t *testing.T, class *csharp.ClassInfo, name string) csharp.PropertyInfo {
	t.Helper()
	for _, p := range class.Properties {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("property %q not found on %s", name, class.Name)
	return csharp.PropertyInfo{}
}

func TestParseFileExtractsNestedTypesAndInterfaceAccessors(t *testing.T) {
	t.Parallel()

	byName := parseFixture(t, "types_and_members.cs")
	for _, wantName := range []string{"IStageTarget", "Outer", "Outer_Inner", "Outer_Inner_Leaf"} {
		if _, ok := byName[wantName]; !ok {
			t.Fatalf("missing expected type %q", wantName)
		}
	}

	iface := byName["IStageTarget"]
	if !iface.IsInterface || len(iface.Properties) != 2 {
		t.Fatalf("interface = %#v, want IsInterface=true and 2 properties", iface)
	}
	if !iface.Properties[0].HasGetter || iface.Properties[0].HasSetter {
		t.Errorf("IStageTarget.Id accessors = (get=%v, set=%v), want (true, false)",
			iface.Properties[0].HasGetter, iface.Properties[0].HasSetter)
	}
	if !iface.Properties[1].HasGetter || !iface.Properties[1].HasSetter {
		t.Errorf("IStageTarget.Label accessors = (get=%v, set=%v), want (true, true)",
			iface.Properties[1].HasGetter, iface.Properties[1].HasSetter)
	}

	leaf := byName["Outer_Inner_Leaf"]
	if !leaf.IsStruct || len(leaf.Fields) != 2 || leaf.Fields[0].Name != "rawId" {
		t.Fatalf("Outer_Inner_Leaf = %#v, want struct keeping private instance field rawId", leaf)
	}
}

func TestParseFileInheritsNestedUsingsAndIsolatesSiblingNamespaces(t *testing.T) {
	t.Parallel()

	byName := parseFixture(t, "types_and_members.cs")
	wantOuterUsings := []string{"System", "System.Collections.Generic", "MX.Inner"}
	for _, typeName := range []string{"Outer", "Outer_Inner", "Outer_Inner_Leaf"} {
		class := byName[typeName]
		if class == nil {
			t.Fatalf("missing type %q", typeName)
		}
		if !slices.Equal(class.Usings, wantOuterUsings) {
			t.Errorf("%s.Usings = %v, want %v", typeName, class.Usings, wantOuterUsings)
		}
	}

	sibling := byName["SiblingRecord"]
	if sibling == nil {
		t.Fatal("missing SiblingRecord")
	}
	wantSiblingUsings := []string{"System", "System.Collections.Generic", "MX.SiblingOnly"}
	if !slices.Equal(sibling.Usings, wantSiblingUsings) {
		t.Errorf("SiblingRecord.Usings = %v, want %v (must isolate MX.Inner from sibling namespace)",
			sibling.Usings, wantSiblingUsings)
	}
}

func TestParseFileFiltersPropertiesAndExtractsPropertyAttributes(t *testing.T) {
	t.Parallel()

	outer := parseFixture(t, "types_and_members.cs")["Outer"]
	propNames := make([]string, len(outer.Properties))
	for i, p := range outer.Properties {
		propNames[i] = p.Name
	}
	wantProps := []string{"AutoProp", "Id", "Label", "AliasProp", "IncludedProp"}
	if !slices.Equal(propNames, wantProps) {
		t.Fatalf("Outer.Properties = %v, want %v (must skip private, static, and override properties)", propNames, wantProps)
	}

	alias := propByName(t, outer, "AliasProp")
	if alias.JsonName == nil || *alias.JsonName != `prop, "quoted"` {
		t.Errorf("AliasProp.JsonName = %v, want %q", alias.JsonName, `prop, "quoted"`)
	}
	if alias.JsonNullHandling != "Ignore" || alias.JsonDefaultHandling != "IgnoreAndPopulate" {
		t.Errorf("AliasProp handling = (%q, %q), want (Ignore, IgnoreAndPopulate)",
			alias.JsonNullHandling, alias.JsonDefaultHandling)
	}
	if alias.DefaultValue == nil || *alias.DefaultValue != `"fallback"` {
		t.Errorf("AliasProp.DefaultValue = %v, want %q", alias.DefaultValue, `"fallback"`)
	}
	if !slices.Contains(alias.Tags, "JsonProperty") {
		t.Errorf("AliasProp.Tags = %v, want JsonProperty", alias.Tags)
	}

	included := propByName(t, outer, "IncludedProp")
	if !included.MemoryPackInclude || !included.HasGetter || included.HasSetter {
		t.Errorf("IncludedProp = %#v, want MemoryPackInclude=true get-only", included)
	}
}

func TestParseFileExtractsUsingsAndClassAttributes(t *testing.T) {
	t.Parallel()

	outer := parseFixture(t, "types_and_members.cs")["Outer"]
	wantUsings := []string{"System", "System.Collections.Generic", "MX.Inner"}
	if !slices.Equal(outer.Usings, wantUsings) {
		t.Errorf("Outer.Usings = %v, want %v", outer.Usings, wantUsings)
	}
	if !outer.IsAbstract || !outer.IsMemoryPackable || outer.MemoryPackGenerateType != "Object" {
		t.Errorf("Outer flags = abstract:%v mp:%v gen:%q", outer.IsAbstract, outer.IsMemoryPackable, outer.MemoryPackGenerateType)
	}
	if outer.JsonConverter != "CustomJsonConverter" {
		t.Errorf("Outer.JsonConverter = %q, want CustomJsonConverter", outer.JsonConverter)
	}
	if len(outer.MemoryPackUnions) != 2 {
		t.Fatalf("Outer.MemoryPackUnions len = %d, want 2", len(outer.MemoryPackUnions))
	}
	if outer.MemoryPackUnions[0].Tag != 1 || outer.MemoryPackUnions[0].Type != "Outer.Inner" {
		t.Errorf("Outer.MemoryPackUnions[0] = %#v, want tag 1 Outer.Inner", outer.MemoryPackUnions[0])
	}
}

func TestParseFileExtractsFieldModifiersAndAttributeArgs(t *testing.T) {
	t.Parallel()

	outer := parseFixture(t, "types_and_members.cs")["Outer"]
	fieldNames := make([]string, len(outer.Fields))
	for i, f := range outer.Fields {
		fieldNames[i] = f.Name
	}
	wantFields := []string{"First", "Second", "secret", "IgnoredField", "_AutoProp_k__BackingField", "optedIn"}
	if !slices.Equal(fieldNames, wantFields) {
		t.Fatalf("Outer.Fields = %v, want %v", fieldNames, wantFields)
	}

	secret := fieldByName(t, outer, "secret")
	if secret.JsonName == nil || *secret.JsonName != `wire, "quoted"` {
		t.Errorf("secret.JsonName = %v, want %q", secret.JsonName, `wire, "quoted"`)
	}
	if secret.JsonNullHandling != "Ignore" || secret.JsonDefaultHandling != "IgnoreAndPopulate" {
		t.Errorf("secret handling = (%q, %q), want (Ignore, IgnoreAndPopulate)",
			secret.JsonNullHandling, secret.JsonDefaultHandling)
	}
	if secret.DefaultValue == nil || *secret.DefaultValue != "-1" {
		t.Errorf("secret.DefaultValue = %v, want -1", secret.DefaultValue)
	}

	backing := fieldByName(t, outer, "_AutoProp_k__BackingField")
	if !backing.IsBackingField || backing.BackingPropertyName != "AutoProp" {
		t.Errorf("backing field = %#v, want AutoProp backing metadata", backing)
	}
	if !backing.MemoryPackIgnore || !backing.HasMemoryPackOrder || backing.MemoryPackOrder != 3 {
		t.Errorf("backing MemoryPack attrs = ignore:%v hasOrder:%v order:%d",
			backing.MemoryPackIgnore, backing.HasMemoryPackOrder, backing.MemoryPackOrder)
	}

	optedIn := fieldByName(t, outer, "optedIn")
	if !optedIn.MemoryPackInclude || optedIn.MemoryPackCustomFormatter != "CustomByteFormatter" {
		t.Errorf("optedIn = %#v, want MemoryPackInclude + CustomByteFormatter", optedIn)
	}
}

func TestParseFileExtractsEnumsAndSurvivesMalformedMember(t *testing.T) {
	t.Parallel()

	byName := parseFixture(t, "enums_and_malformed.cs")
	perm := byName["Permission"]
	if perm == nil || !perm.IsEnum || !perm.IsFlags || perm.EnumUnderlyingType != "byte" {
		t.Fatalf("Permission = %#v, want [Flags] enum : byte", perm)
	}
	if len(perm.EnumValues) != 3 || perm.EnumValues[2].Name != "Write" || perm.EnumValues[2].Value != "2" {
		t.Errorf("Permission.EnumValues = %#v", perm.EnumValues)
	}

	defEnum := byName["DefaultEnum"]
	if defEnum == nil || !defEnum.IsEnum || defEnum.EnumUnderlyingType != "" || len(defEnum.EnumValues) != 2 {
		t.Fatalf("DefaultEnum = %#v, want default underlying type and 2 values", defEnum)
	}

	survivor := byName["SurvivingNextClass"]
	if survivor == nil || len(survivor.Fields) != 1 || survivor.Fields[0].Name != "AccountId" {
		t.Fatalf("SurvivingNextClass = %#v, want next class extracted after malformed member", survivor)
	}
}

func TestParseFilePreservesRestoredOrderAndAppliesDiffableRVAInference(t *testing.T) {
	t.Parallel()

	byName := parseFixture(t, "restored_order.cs")
	for _, tc := range []struct {
		typeName string
		want     []string
	}{
		{typeName: "RestoredClass", want: []string{"UIPath", "PrefabPath", "Flag"}},
		{typeName: "DiffableRule", want: []string{"IsValid", "SortCriteria", "Reindexing", "AllowedCount", "RandomSelect"}},
		{typeName: "AlreadyRestoredRule", want: []string{"IsValid", "SortCriteria", "Reindexing", "AllowedCount", "RandomSelect"}},
	} {
		class := byName[tc.typeName]
		if class == nil {
			t.Fatalf("missing type %q", tc.typeName)
		}
		raw := memorypack.CollectRawMembers(class, false)
		got := make([]string, len(raw))
		for i, m := range raw {
			got[i] = m.Name
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s member order = %v, want %v", tc.typeName, got, tc.want)
		}
	}
}

func TestParseFileReturnsErrorForMissingFileAndCancelledContext(t *testing.T) {
	t.Parallel()

	p := parser.NewParser()
	missing := filepath.Join(t.TempDir(), "does_not_exist.cs")
	if _, err := p.ParseFile(t.Context(), missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ParseFile(missing) error = %v, want os.ErrNotExist", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.ParseFile(ctx, filepath.Join("testdata", "restored_order.cs")); !errors.Is(err, context.Canceled) {
		t.Fatalf("ParseFile(cancelled) error = %v, want context.Canceled", err)
	}
	if _, err := p.ParseSource(ctx, []byte("public class A {}")); !errors.Is(err, context.Canceled) {
		t.Fatalf("ParseSource(cancelled) error = %v, want context.Canceled", err)
	}
}
