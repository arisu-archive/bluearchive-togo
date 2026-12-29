package csharp_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
)

func TestRegistryPartialMergePreservesGenerationMetadata(t *testing.T) {
	t.Parallel()

	registry := csharp.NewRegistry()
	first := &csharp.ClassInfo{
		Name:          "Encounter",
		Namespace:     "MX",
		Usings:        []string{"System", "MX.Core"},
		BaseTypes:     []string{"BaseEncounter"},
		EnumValues:    []csharp.EnumValue{{Name: "First", Value: "1"}},
		IsEnum:        true,
		JsonConverter: "EncounterConverter",
		IsAbstract:    true,
	}
	second := &csharp.ClassInfo{
		Name:       "Encounter",
		Namespace:  "MX",
		Usings:     []string{"MX.Core", "MX.Extra"},
		BaseTypes:  []string{"IEncounter"},
		EnumValues: []csharp.EnumValue{{Name: "Second", Value: "2"}},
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
	if want := []string{"System", "MX.Core", "MX.Extra"}; !slices.Equal(merged.Usings, want) {
		t.Errorf("merged usings = %v, want %v", merged.Usings, want)
	}
}

func TestRegistryResolveScopedFollowsCSharpPrecedence(t *testing.T) {
	t.Parallel()

	reg := csharp.NewRegistry()
	classes := []*csharp.ClassInfo{
		{Name: "Item", Namespace: "App"},
		{Name: "Item", Namespace: "Other"},
		{Name: "Outer_Item", Namespace: "App.Sub"},
		{Name: "Shared", Namespace: "Imported"},
		{Name: "GlobalOnly", Namespace: ""},
	}
	for _, class := range classes {
		if err := reg.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	// Enclosing nested class wins over enclosing namespace.
	got, ok := reg.ResolveScoped("Item", csharp.Scope{Namespace: "App.Sub", Class: "Outer_Child"}, nil)
	if !ok || got.QualifiedName() != "App.Sub.Outer_Item" {
		t.Fatalf("ResolveScoped(nested Item) = (%v, %v), want App.Sub.Outer_Item", got, ok)
	}

	// Enclosing namespace wins over unrelated namespace.
	got, ok = reg.ResolveScoped("Item", csharp.Scope{Namespace: "App.Sub", Class: "Other"}, nil)
	if !ok || got.QualifiedName() != "App.Item" {
		t.Fatalf("ResolveScoped(enclosing Item) = (%v, %v), want App.Item", got, ok)
	}

	// Using directive resolves Imported.Shared.
	got, ok = reg.ResolveScoped("Shared", csharp.Scope{Namespace: "App.Sub", Usings: []string{"Imported"}}, nil)
	if !ok || got.QualifiedName() != "Imported.Shared" {
		t.Fatalf("ResolveScoped(using Shared) = (%v, %v), want Imported.Shared", got, ok)
	}

	// Global namespace resolves GlobalOnly.
	got, ok = reg.ResolveScoped("GlobalOnly", csharp.Scope{Namespace: "App.Sub"}, nil)
	if !ok || got.QualifiedName() != ".GlobalOnly" {
		t.Fatalf("ResolveScoped(global GlobalOnly) = (%v, %v), want .GlobalOnly", got, ok)
	}
}

func TestRegistryLookupByNameDisambiguatesWithMappingsAndReportsAmbiguity(t *testing.T) {
	t.Parallel()

	reg := csharp.NewRegistry()
	for _, class := range []*csharp.ClassInfo{
		{Name: "Dup", Namespace: "NS1"},
		{Name: "Dup", Namespace: "NS2"},
	} {
		if err := reg.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	if _, err := reg.LookupByName("Dup", "Other"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("LookupByName(Dup) error = %v, want ambiguity error", err)
	}

	got, err := reg.LookupByNameWithMappings("Dup", "Other", map[string]string{"NS2": "pkg/ns2"})
	if err != nil {
		t.Fatalf("LookupByNameWithMappings() error = %v", err)
	}
	if got.QualifiedName() != "NS2.Dup" {
		t.Fatalf("LookupByNameWithMappings() = %s, want NS2.Dup", got.QualifiedName())
	}
}

func TestClassInfoHasSerializableMembersAndCollectionSubclass(t *testing.T) {
	t.Parallel()

	empty := &csharp.ClassInfo{
		Name: "Empty",
		Fields: []csharp.FieldInfo{
			{Name: "_X_k__BackingField", Modifiers: []string{"private"}, IsBackingField: true},
			{Name: "Ignored", Modifiers: []string{"public"}, JsonIgnore: true},
			{Name: "StaticVal", Modifiers: []string{"public", "static"}},
		},
	}
	if empty.HasSerializableMembers() {
		t.Error("empty.HasSerializableMembers() = true, want false")
	}

	withOptIn := &csharp.ClassInfo{
		Name: "OptIn",
		Fields: []csharp.FieldInfo{
			{Name: "secret", Modifiers: []string{"private"}, Tags: []string{"JsonProperty"}},
		},
	}
	if !withOptIn.HasSerializableMembers() {
		t.Error("withOptIn.HasSerializableMembers() = false, want true")
	}

	col := &csharp.ClassInfo{
		Name:      "Bag",
		BaseTypes: []string{"KeyedCollection<int, Item>"},
	}
	if !col.IsCollectionSubclass() {
		t.Error("col.IsCollectionSubclass() = false, want true")
	}
}
