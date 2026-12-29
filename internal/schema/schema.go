// Package schema normalizes parsed C# declarations into target-neutral
// JSON and MemoryPack schemas consumed by code generators.
package schema

import (
	"fmt"
	"slices"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
)

// Schema is the normalized, target-neutral input consumed by generators.
type Schema struct {
	Declarations          []*Declaration
	Roots                 []string
	definitions           map[string]*TypeDefinition
	selectedBaseReferrers map[string]string
}

// TypeDefinition is immutable type metadata used for cross-reference resolution.
type TypeDefinition struct {
	Name                   string
	Namespace              string
	IsInterface            bool
	IsEnum                 bool
	IsStruct               bool
	IsFlags                bool
	IsUnmanaged            bool
	EnumUnderlyingType     string
	IsAbstract             bool
	IsCollectionSubclass   bool
	HasSerializableMembers bool
	IsMemoryPackable       bool
	IsMemoryPackUnion      bool
	IsMemoryPackOpaque     bool
	Converter              ConverterKind
	EnumValues             []csharp.EnumValue
}

// MemoryPackUnionSpec describes one normalized [MemoryPackUnion(tag, typeof(Sub))] entry.
type MemoryPackUnionSpec struct {
	Tag           uint16
	QualifiedName string
	ClassName     string
	IsAbstract    bool
}

// Declaration is one normalized C# type declaration.
type Declaration struct {
	Name                   string
	Namespace              string
	Usings                 []string
	BaseTypes              []csharp.TypeExpr
	Members                []Member
	EnumValues             []csharp.EnumValue
	IsInterface            bool
	IsEnum                 bool
	IsStruct               bool
	IsFlags                bool
	IsUnmanaged            bool
	EnumUnderlyingType     string
	IsAbstract             bool
	IsMemoryPackable       bool
	MemoryPackGenerateType string
	MemoryPackUnions       []MemoryPackUnionSpec
	Converter              ConverterKind
	Polymorphic            *PolymorphicSpec
}

// Member is one normalized serializable field or property.
type Member struct {
	Name            string
	SourceType      string
	WireName        string
	HasWireName     bool
	Type            csharp.TypeExpr
	Default         *csharp.Literal
	Converter       ConverterKind
	AlwaysInclude   bool
	OmitNull        bool
	OmitDefault     bool
	PopulateDefault bool
	IsGetOnly       bool
	JsonIgnore      bool
}

// PolymorphicSpec describes discriminator-based subtype selection.
type PolymorphicSpec struct {
	Cases []PolymorphicCase
}

// PolymorphicCase maps wire discriminator values to a concrete class.
type PolymorphicCase struct {
	ClassName      string
	Discriminators []int
}

// QualifiedName returns the definition's registry key.
func (d *TypeDefinition) QualifiedName() string {
	return csharp.QualifiedName(d.Namespace, d.Name)
}

// Scope returns the place from which the declaration's own source names other types.
func (d *Declaration) Scope() csharp.Scope {
	return csharp.Scope{Namespace: d.Namespace, Class: d.Name, Usings: d.Usings}
}

// QualifiedName returns the declaration's registry key.
func (d *Declaration) QualifiedName() string {
	return csharp.QualifiedName(d.Namespace, d.Name)
}

// SelectedBaseReferrer returns the selected declaration qualified name that
// directly or transitively lists qualifiedName as a non-framework base class or
// interface, if any.
func (s *Schema) SelectedBaseReferrer(qualifiedName string) (string, bool) {
	if s == nil || len(s.selectedBaseReferrers) == 0 {
		return "", false
	}
	ref, ok := s.selectedBaseReferrers[qualifiedName]
	return ref, ok
}

// Lookup returns normalized metadata for a fully qualified type name.
func (s *Schema) Lookup(fullyQualifiedName string) (*TypeDefinition, bool) {
	definition, ok := s.definitions[fullyQualifiedName]
	if !ok {
		return nil, false
	}
	return cloneTypeDefinition(definition), true
}

// TypeDefinitions returns a deterministic copy of all normalized lookup metadata.
func (s *Schema) TypeDefinitions() []TypeDefinition {
	keys := make([]string, 0, len(s.definitions))
	for key := range s.definitions {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	definitions := make([]TypeDefinition, 0, len(keys))
	for _, key := range keys {
		definitions = append(definitions, *cloneTypeDefinition(s.definitions[key]))
	}
	return definitions
}

// Resolve finds the type that name refers to in scope, following C# scoping
// precedence: exact qualified name, enclosing nested classes, enclosing
// namespaces, global namespace, using directives, and mapped namespaces.
func (s *Schema) Resolve(
	name string,
	scope csharp.Scope,
	namespaceMappings map[string]string,
) (*TypeDefinition, error) {
	if definition, ok := s.Lookup(name); ok {
		return definition, nil
	}
	flatName := name
	if !strings.Contains(name, "<") {
		flatName = strings.ReplaceAll(name, ".", "_")
	}
	if definition, ok := s.resolveInEnclosingScopes(flatName, scope); ok {
		return definition, nil
	}
	if definition, found, err := s.resolveInNamespaceLists(name, flatName, scope.Usings, namespaceMappings); err != nil {
		return nil, err
	} else if found {
		return definition, nil
	}
	return nil, fmt.Errorf(
		"type %q not found in schema (namespace %q, class %q)",
		name,
		scope.Namespace,
		scope.Class,
	)
}

func (s *Schema) resolveInEnclosingScopes(flatName string, scope csharp.Scope) (*TypeDefinition, bool) {
	for class := scope.Class; class != ""; class = csharp.Enclosing(class, "_") {
		if definition, ok := s.Lookup(csharp.QualifiedName(scope.Namespace, class+"_"+flatName)); ok {
			return definition, true
		}
	}
	for namespace := scope.Namespace; namespace != ""; namespace = csharp.Enclosing(namespace, ".") {
		if definition, ok := s.Lookup(csharp.QualifiedName(namespace, flatName)); ok {
			return definition, true
		}
	}
	if definition, ok := s.Lookup(csharp.QualifiedName("", flatName)); ok {
		return definition, true
	}
	return nil, false
}

func (s *Schema) resolveInNamespaceLists(
	name, flatName string,
	usings []string,
	namespaceMappings map[string]string,
) (*TypeDefinition, bool, error) {
	mapped := make([]string, 0, len(namespaceMappings))
	for namespace := range namespaceMappings {
		mapped = append(mapped, namespace)
	}
	for _, namespaces := range [][]string{usings, mapped} {
		matches := make(map[string]*TypeDefinition)
		for _, namespace := range namespaces {
			if definition, ok := s.Lookup(csharp.QualifiedName(namespace, flatName)); ok {
				matches[definition.QualifiedName()] = definition
			}
		}
		if len(matches) > 1 {
			names := make([]string, 0, len(matches))
			for match := range matches {
				names = append(names, match)
			}
			slices.Sort(names)
			return nil, false, fmt.Errorf("ambiguous type reference %q: %s", name, strings.Join(names, ", "))
		}
		for _, definition := range matches {
			return definition, true, nil
		}
	}
	return nil, false, nil
}

func cloneTypeDefinition(definition *TypeDefinition) *TypeDefinition {
	clone := *definition
	clone.EnumValues = slices.Clone(definition.EnumValues)
	return &clone
}
