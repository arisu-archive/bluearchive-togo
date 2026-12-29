package types

import (
	"fmt"
	"strings"
)

// Registry stores all parsed ClassInfo structures by fully qualified name
type Registry struct {
	classes map[string]*ClassInfo // Key: fully qualified name (e.g., "MX.NetworkProtocol.AccountInfo" or ".GlobalClass")
}

// MemoryPackUnion represents one [MemoryPackUnion(tag, typeof(SubType))] attribute.
type MemoryPackUnion struct {
	Tag  uint16
	Type string
}

// ClassInfo represents a parsed C# class (imported to avoid circular dependency)
type ClassInfo struct {
	Name                       string
	Namespace                  string
	Usings                     []string
	Attributes                 []string
	BaseTypes                  []string
	Fields                     []FieldInfo
	Properties                 []PropertyInfo
	Methods                    []MethodInfo
	EnumValues                 []EnumValue
	IsInterface                bool
	IsEnum                     bool
	IsStruct                   bool
	IsFlags                    bool
	EnumUnderlyingType         string // raw C# enum underlying type (e.g., "byte", "short"); "" defaults to "int"
	JsonConverter              string // short name from [JsonConverter(typeof(X))] at type level; "" if absent
	IsAbstract                 bool   // abstract class — fields typed as abstract classes are skipped
	IsMemoryPackable           bool
	MemoryPackGenerateType     string // "", "Object", "VersionTolerant", "CircularReference", "Collection", "NoGenerate"
	MemoryPackUnions           []MemoryPackUnion
	MemoryPackCustomFormatters []string
}

type FieldInfo struct {
	Name                      string
	Type                      string
	Tags                      []string
	Attributes                []string
	Modifiers                 []string
	DeclOrder                 int
	DefaultValue              *string // raw C# literal from [DefaultValue(...)]; nil if absent
	JsonConverter             string  // short name from field-level [JsonConverter(typeof(X))]; "" if absent
	JsonIgnore                bool
	MemoryPackIgnore          bool
	MemoryPackInclude         bool
	HasMemoryPackOrder        bool
	MemoryPackOrder           int
	MemoryPackCustomFormatter string
	IsBackingField            bool
	BackingPropertyName       string

	// From [JsonProperty(...)] named args. Empty == not specified.
	JsonName            *string // PropertyName or positional ctor string; nil if absent
	JsonNullHandling    string  // "", "Include", "Ignore"
	JsonDefaultHandling string  // "", "Include", "Ignore", "Populate", "IgnoreAndPopulate"
}

type EnumValue struct {
	Name  string
	Value string // The literal value (e.g., "0", "1", "Success")
}

type PropertyInfo struct {
	Name                      string
	Type                      string
	Tags                      []string
	Attributes                []string
	Modifiers                 []string
	DeclOrder                 int
	HasGetter                 bool
	HasSetter                 bool
	DefaultValue              *string // raw C# literal from [DefaultValue(...)]; nil if absent
	JsonConverter             string  // short name from field-level [JsonConverter(typeof(X))]; "" if absent
	JsonIgnore                bool
	MemoryPackIgnore          bool
	MemoryPackInclude         bool
	HasMemoryPackOrder        bool
	MemoryPackOrder           int
	MemoryPackCustomFormatter string

	// From [JsonProperty(...)] named args. Empty == not specified.
	JsonName            *string // PropertyName or positional ctor string; nil if absent
	JsonNullHandling    string  // "", "Include", "Ignore"
	JsonDefaultHandling string  // "", "Include", "Ignore", "Populate", "IgnoreAndPopulate"
}

type MethodInfo struct {
	Name       string
	ReturnType string
	Parameters []ParameterInfo
	Modifiers  []string
}

type ParameterInfo struct {
	Name string
	Type string
}

// collectionBasePrefixes lists the generic collection base type prefixes.
// A class that extends any of these is a collection subclass, not a regular reference class.
var collectionBasePrefixes = []string{
	"KeyedCollection<",
	"Collection<",
	"ObservableCollection<",
	"ReadOnlyCollection<",
	"ReadOnlyObservableCollection<",
}

// IsCollectionSubclass returns true if the class extends a known collection base type.
// Collection subclasses serialize as JSON arrays, so they should not be treated as
// regular reference classes (no pointer prefix, no omit tags on fields of this type).
func (c *ClassInfo) IsCollectionSubclass() bool {
	for _, baseType := range c.BaseTypes {
		for _, prefix := range collectionBasePrefixes {
			if strings.HasPrefix(baseType, prefix) {
				return true
			}
		}
	}
	return false
}

// isGenericCollectionBaseExpr reports whether expr is a known generic collection
// base type with matching arity (2 for KeyedCollection, 1 for Collection/*).
func isGenericCollectionBaseExpr(expr TypeExpr) bool {
	if expr.Kind != TypeNamed {
		return false
	}
	short := expr.Name
	if idx := strings.LastIndexByte(short, '.'); idx >= 0 {
		short = short[idx+1:]
	}
	switch short {
	case "KeyedCollection":
		return len(expr.Arguments) == 2
	case "Collection", "ObservableCollection", "ReadOnlyCollection", "ReadOnlyObservableCollection":
		return len(expr.Arguments) == 1
	default:
		return false
	}
}

// isCollectionSubclassInRegistry reports whether class directly or transitively
// extends a known generic collection base type (handling whitespace,
// namespace-qualified base names, and enclosing nested-class scopes via ParseTypeExpr).
func isCollectionSubclassInRegistry(
	class *ClassInfo,
	registry *Registry,
	namespaceMappings map[string]string,
) bool {
	if class == nil {
		return false
	}
	visiting := make(map[string]bool)
	var check func(*ClassInfo) bool
	check = func(cur *ClassInfo) bool {
		if cur == nil {
			return false
		}
		key := qualifiedClassName(cur)
		if visiting[key] {
			return false
		}
		visiting[key] = true
		defer delete(visiting, key)

		if cur.MemoryPackGenerateType == "Collection" {
			return true
		}
		for _, rawBase := range cur.BaseTypes {
			expr, err := ParseTypeExpr(rawBase)
			if err != nil || expr.Kind != TypeNamed {
				continue
			}
			if isGenericCollectionBaseExpr(expr) {
				return true
			}
			if registry != nil {
				if target, ok := resolveScopedTarget(registry, expr.Name, cur.Namespace, cur.Usings, cur.Name, namespaceMappings); ok {
					if check(target) {
						return true
					}
				}
			}
		}
		return false
	}
	return check(class)
}

// isMemoryPackOpaque reports whether class is an abstract class or interface
// without [MemoryPackable], [MemoryPackUnion], custom formatters, or a
// collection base. Such types have no MemoryPack formatter and are permitted
// only as collection/array elements.
func isMemoryPackOpaque(
	class *ClassInfo,
	registry *Registry,
	namespaceMappings map[string]string,
	customFormatterAttrs map[string]bool,
) bool {
	if class == nil || class.IsEnum || class.IsStruct {
		return false
	}
	if !(class.IsAbstract || class.IsInterface) {
		return false
	}
	if class.IsMemoryPackable || len(class.MemoryPackUnions) > 0 {
		return false
	}
	if len(class.MemoryPackCustomFormatters) > 0 {
		return false
	}
	if _, ok := findCustomFormatterAttribute(class.Attributes, class.Namespace, class.Usings, registry, namespaceMappings, customFormatterAttrs); ok {
		return false
	}
	if isCollectionSubclassInRegistry(class, registry, namespaceMappings) {
		return false
	}
	return true
}

// NewRegistry creates a new type registry
func NewRegistry() *Registry {
	return &Registry{
		classes: make(map[string]*ClassInfo),
	}
}

// Register adds a class to the registry
func (r *Registry) Register(class *ClassInfo) error {
	key := r.makeKey(class.Namespace, class.Name)

	// Check if class already exists (partial class merging)
	if existing, exists := r.classes[key]; exists {
		// Merge partial classes
		r.classes[key] = r.mergeClasses(existing, class)
		return nil
	}

	r.classes[key] = class
	return nil
}

// Lookup finds a class by fully qualified name
func (r *Registry) Lookup(fullyQualifiedName string) (*ClassInfo, bool) {
	class, exists := r.classes[fullyQualifiedName]
	return class, exists
}

// LookupByName searches for a class by name, considering namespace context
func (r *Registry) LookupByName(name string, currentNamespace string) (*ClassInfo, error) {
	return r.LookupByNameWithMappings(name, currentNamespace, nil)
}

// LookupByNameWithMappings searches for a class by name with namespace mapping priority
func (r *Registry) LookupByNameWithMappings(name string, currentNamespace string, namespaceMappings map[string]string) (*ClassInfo, error) {
	// 0. Handle nested type references (e.g., "OptionService.CafeAllowCopyPreset" -> "OptionService_CafeAllowCopyPreset")
	// C# uses dot notation for nested types, but our parser flattens them with underscores
	normalizedName := name
	if strings.Contains(name, ".") && !strings.Contains(name, "<") {
		// This might be a nested type reference like "OuterClass.InnerClass"
		// Try converting to our flattened format "OuterClass_InnerClass"
		normalizedName = strings.ReplaceAll(name, ".", "_")
	}

	// 1. Try current namespace first (with both original and normalized names)
	if currentNamespace != "" {
		key := r.makeKey(currentNamespace, name)
		if class, exists := r.classes[key]; exists {
			return class, nil
		}
		if normalizedName != name {
			key = r.makeKey(currentNamespace, normalizedName)
			if class, exists := r.classes[key]; exists {
				return class, nil
			}
		}
	}

	// 2. Try global namespace
	globalKey := "." + name
	if class, exists := r.classes[globalKey]; exists {
		return class, nil
	}
	if normalizedName != name {
		globalKey = "." + normalizedName
		if class, exists := r.classes[globalKey]; exists {
			return class, nil
		}
	}

	// 3. Search all namespaces (exact name match, try both original and normalized)
	matches := make([]*ClassInfo, 0)
	for key, class := range r.classes {
		if class.Name == name || (normalizedName != name && class.Name == normalizedName) {
			matches = append(matches, class)
		}
		_ = key // Use key to avoid warning
	}

	// 4. If not found, try nested class pattern (search for *_ClassName)
	if len(matches) == 0 {
		for _, class := range r.classes {
			// Check if class name ends with _<name> (nested class)
			if len(class.Name) > len(name)+1 &&
				class.Name[len(class.Name)-len(name)-1] == '_' &&
				class.Name[len(class.Name)-len(name):] == name {
				matches = append(matches, class)
			}
		}
	}

	if len(matches) == 0 {
		// Provide helpful suggestions
		var suggestion string
		if currentNamespace != "" {
			suggestion = fmt.Sprintf(" (searching in namespace '%s' and globally)", currentNamespace)
		} else {
			suggestion = " (searching globally)"
		}
		return nil, fmt.Errorf("type '%s' not found in registry%s. This type is referenced but was not parsed from the input files. Check if the type exists in the input or needs to be mapped via --map flag",
			name, suggestion)
	}

	if len(matches) > 1 {
		// Try to disambiguate using namespace mappings (prefer mapped namespaces)
		if len(namespaceMappings) > 0 {
			var mappedMatches []*ClassInfo
			for _, match := range matches {
				if _, isMapped := namespaceMappings[match.Namespace]; isMapped {
					mappedMatches = append(mappedMatches, match)
				}
			}
			// If exactly one match is in a mapped namespace, use it
			if len(mappedMatches) == 1 {
				return mappedMatches[0], nil
			}
			// If multiple or no mapped matches, continue with normal error
		}

		// Ambiguous reference
		namespaces := make([]string, len(matches))
		for i, m := range matches {
			namespaces[i] = m.Namespace + "." + m.Name
		}
		return nil, fmt.Errorf("ambiguous type reference '%s' found in multiple namespaces: %s",
			name, strings.Join(namespaces, ", "))
	}

	return matches[0], nil
}

// GetAllClasses returns all registered classes
func (r *Registry) GetAllClasses() []*ClassInfo {
	classes := make([]*ClassInfo, 0, len(r.classes))
	for _, class := range r.classes {
		classes = append(classes, class)
	}
	return classes
}

// GetNamespaces returns all unique namespaces in the registry
func (r *Registry) GetNamespaces() []string {
	namespaceSet := make(map[string]bool)
	for _, class := range r.classes {
		if class.Namespace != "" {
			namespaceSet[class.Namespace] = true
		}
	}

	namespaces := make([]string, 0, len(namespaceSet))
	for ns := range namespaceSet {
		namespaces = append(namespaces, ns)
	}
	return namespaces
}

// makeKey creates a registry key from namespace and name
func (r *Registry) makeKey(namespace, name string) string {
	if namespace == "" {
		return "." + name // Global class with dot prefix
	}
	return namespace + "." + name
}

// mergeClasses merges two partial classes
func (r *Registry) mergeClasses(existing, incoming *ClassInfo) *ClassInfo {
	converter := existing.JsonConverter
	if converter == "" {
		converter = incoming.JsonConverter
	}
	enumUnderlying := existing.EnumUnderlyingType
	if enumUnderlying == "" {
		enumUnderlying = incoming.EnumUnderlyingType
	}
	mpGenerateType := existing.MemoryPackGenerateType
	if mpGenerateType == "" {
		mpGenerateType = incoming.MemoryPackGenerateType
	}
	merged := &ClassInfo{
		Name:                       existing.Name,
		Namespace:                  existing.Namespace,
		IsInterface:                existing.IsInterface || incoming.IsInterface,
		IsEnum:                     existing.IsEnum || incoming.IsEnum,
		IsStruct:                   existing.IsStruct || incoming.IsStruct,
		IsFlags:                    existing.IsFlags || incoming.IsFlags,
		EnumUnderlyingType:         enumUnderlying,
		JsonConverter:              converter,
		IsAbstract:                 existing.IsAbstract || incoming.IsAbstract,
		IsMemoryPackable:           existing.IsMemoryPackable || incoming.IsMemoryPackable,
		MemoryPackGenerateType:     mpGenerateType,
		MemoryPackUnions:           append(append([]MemoryPackUnion{}, existing.MemoryPackUnions...), incoming.MemoryPackUnions...),
		MemoryPackCustomFormatters: append(append([]string{}, existing.MemoryPackCustomFormatters...), incoming.MemoryPackCustomFormatters...),
		Attributes:                 append(append([]string{}, existing.Attributes...), incoming.Attributes...),
	}

	// Merge usings (deduplicated, preserving order)
	seenUsings := make(map[string]bool, len(existing.Usings)+len(incoming.Usings))
	for _, u := range existing.Usings {
		if !seenUsings[u] {
			seenUsings[u] = true
			merged.Usings = append(merged.Usings, u)
		}
	}
	for _, u := range incoming.Usings {
		if !seenUsings[u] {
			seenUsings[u] = true
			merged.Usings = append(merged.Usings, u)
		}
	}

	// Merge base types
	merged.BaseTypes = append(append([]string{}, existing.BaseTypes...), incoming.BaseTypes...)

	// Merge fields
	merged.Fields = append(append([]FieldInfo{}, existing.Fields...), incoming.Fields...)

	// Merge properties
	merged.Properties = append(append([]PropertyInfo{}, existing.Properties...), incoming.Properties...)

	// Merge methods
	merged.Methods = append(append([]MethodInfo{}, existing.Methods...), incoming.Methods...)

	// Merge enum values
	merged.EnumValues = append(append([]EnumValue{}, existing.EnumValues...), incoming.EnumValues...)

	return merged
}

// HasSerializableMembers returns true if the class has any members that would
// be serialized (public fields, public properties with getters, or private
// members with JsonProperty). This is the serializable-aware definition of
// "non-empty" used to decide whether an interface type should be emitted.
func (c *ClassInfo) HasSerializableMembers() bool {
	for _, f := range c.Fields {
		if !f.JsonIgnore && !f.IsBackingField && isSerializableMember(f.Modifiers, f.Tags) {
			return true
		}
	}
	for _, p := range c.Properties {
		if !p.JsonIgnore && p.HasGetter && isSerializableMember(p.Modifiers, p.Tags) {
			return true
		}
	}
	return false
}

// isSerializableMember returns true if the member should be included in serialization.
// A member is serializable if it's public, or if it has a JsonProperty tag.
func isSerializableMember(modifiers []string, tags []string) bool {
	public := false
	for _, mod := range modifiers {
		switch {
		case strings.EqualFold(mod, "static"), strings.EqualFold(mod, "event"):
			return false
		case strings.EqualFold(mod, "public"):
			public = true
		}
	}
	if public {
		return true
	}
	// Check for JsonProperty tag (makes private members serializable)
	for _, tag := range tags {
		if strings.EqualFold(tag, "JsonProperty") {
			return true
		}
	}
	return false
}
