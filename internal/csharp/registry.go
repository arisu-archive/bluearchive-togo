package csharp

import (
	"fmt"
	"slices"
	"strings"
)

// Registry stores all parsed ClassInfo structures indexed by fully qualified name.
type Registry struct {
	classes map[string]*ClassInfo
}

// NewRegistry creates an empty type registry.
func NewRegistry() *Registry {
	return &Registry{
		classes: make(map[string]*ClassInfo),
	}
}

// Register adds a class to the registry, merging partial declarations with the same key.
func (r *Registry) Register(class *ClassInfo) error {
	key := QualifiedName(class.Namespace, class.Name)
	if existing, exists := r.classes[key]; exists {
		r.classes[key] = mergeClasses(existing, class)
		return nil
	}
	r.classes[key] = class
	return nil
}

// Lookup finds a class by its exact fully qualified name.
func (r *Registry) Lookup(fullyQualifiedName string) (*ClassInfo, bool) {
	class, exists := r.classes[fullyQualifiedName]
	return class, exists
}

// LookupByName searches for a class by name using namespace context.
func (r *Registry) LookupByName(name, currentNamespace string) (*ClassInfo, error) {
	return r.LookupByNameWithMappings(name, currentNamespace, nil)
}

// LookupByNameWithMappings searches for a class by name with namespace mapping priority.
func (r *Registry) LookupByNameWithMappings(
	name, currentNamespace string,
	namespaceMappings map[string]string,
) (*ClassInfo, error) {
	normalizedName := normalizeNestedTypeName(name)

	if class, ok := r.lookupInNamespace(currentNamespace, name, normalizedName); ok {
		return class, nil
	}
	if class, ok := r.lookupInNamespace("", name, normalizedName); ok {
		return class, nil
	}

	matches := r.findNameMatches(name, normalizedName)
	if len(matches) == 0 {
		return nil, notFoundError(name, currentNamespace)
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if resolved, ok := disambiguateByMappings(matches, namespaceMappings); ok {
		return resolved, nil
	}

	namespaces := make([]string, len(matches))
	for i, m := range matches {
		namespaces[i] = m.Namespace + "." + m.Name
	}
	return nil, fmt.Errorf("ambiguous type reference '%s' found in multiple namespaces: %s",
		name, strings.Join(namespaces, ", "))
}

// ResolveInNamespaceScope resolves rawType using exact lookup, enclosing namespaces,
// global namespace, using directives, and mapped fallback.
func (r *Registry) ResolveInNamespaceScope(
	rawType string,
	scope Scope,
	namespaceMappings map[string]string,
) (*ClassInfo, bool) {
	name := strings.TrimSpace(rawType)
	if name == "" || r == nil {
		return nil, false
	}
	if target, ok := r.Lookup(name); ok {
		return target, true
	}

	normalizedName := normalizeNestedTypeName(name)
	for ns := scope.Namespace; ns != ""; ns = Enclosing(ns, ".") {
		if target, ok := r.lookupInNamespace(ns, name, normalizedName); ok {
			return target, true
		}
	}
	if target, ok := r.lookupInNamespace("", name, normalizedName); ok {
		return target, true
	}
	if target, ok := r.lookupInUsings(scope.Usings, name, normalizedName); ok {
		return target, true
	}
	if target, err := r.LookupByNameWithMappings(name, scope.Namespace, namespaceMappings); err == nil {
		return target, true
	}
	return nil, false
}

// ResolveScoped resolves rawType using full C# lexical scoping precedence:
// exact qualified lookup, enclosing nested classes, enclosing namespaces,
// global namespace, using directives, and mapped fallback.
func (r *Registry) ResolveScoped(
	rawType string,
	scope Scope,
	namespaceMappings map[string]string,
) (*ClassInfo, bool) {
	name := strings.TrimSpace(rawType)
	if name == "" || r == nil {
		return nil, false
	}
	if target, ok := r.Lookup(name); ok {
		return target, true
	}

	normalizedName := normalizeNestedTypeName(name)
	for cls := scope.Class; cls != ""; cls = Enclosing(cls, "_") {
		if target, ok := r.lookupInNamespace(scope.Namespace, cls+"_"+name, cls+"_"+normalizedName); ok {
			return target, true
		}
	}
	return r.ResolveInNamespaceScope(name, scope, namespaceMappings)
}

// GetAllClasses returns all registered classes.
func (r *Registry) GetAllClasses() []*ClassInfo {
	classes := make([]*ClassInfo, 0, len(r.classes))
	for _, class := range r.classes {
		classes = append(classes, class)
	}
	return classes
}

// GetNamespaces returns all unique non-empty namespaces in the registry.
func (r *Registry) GetNamespaces() []string {
	namespaceSet := make(map[string]struct{})
	for _, class := range r.classes {
		if class.Namespace != "" {
			namespaceSet[class.Namespace] = struct{}{}
		}
	}

	namespaces := make([]string, 0, len(namespaceSet))
	for ns := range namespaceSet {
		namespaces = append(namespaces, ns)
	}
	return namespaces
}

func (r *Registry) lookupInNamespace(namespace, name, normalizedName string) (*ClassInfo, bool) {
	if class, exists := r.classes[QualifiedName(namespace, name)]; exists {
		return class, true
	}
	if normalizedName != name {
		if class, exists := r.classes[QualifiedName(namespace, normalizedName)]; exists {
			return class, true
		}
	}
	return nil, false
}

func (r *Registry) lookupInUsings(usings []string, name, normalizedName string) (*ClassInfo, bool) {
	if len(usings) == 0 {
		return nil, false
	}
	var usingMatches []*ClassInfo
	seen := make(map[string]bool)
	for _, ns := range usings {
		candidates := []string{ns + "." + name}
		if normalizedName != name {
			candidates = append(candidates, ns+"."+normalizedName)
		}
		for _, candidate := range candidates {
			if seen[candidate] {
				continue
			}
			if target, ok := r.Lookup(candidate); ok {
				seen[candidate] = true
				usingMatches = append(usingMatches, target)
			}
		}
	}
	if len(usingMatches) == 1 {
		return usingMatches[0], true
	}
	return nil, false
}

func (r *Registry) findNameMatches(name, normalizedName string) []*ClassInfo {
	matches := make([]*ClassInfo, 0)
	for _, class := range r.classes {
		if class.Name == name || (normalizedName != name && class.Name == normalizedName) {
			matches = append(matches, class)
		}
	}
	if len(matches) > 0 {
		return matches
	}
	suffix := "_" + name
	for _, class := range r.classes {
		if len(class.Name) > len(suffix) && strings.HasSuffix(class.Name, suffix) {
			matches = append(matches, class)
		}
	}
	return matches
}

func normalizeNestedTypeName(name string) string {
	if strings.Contains(name, ".") && !strings.Contains(name, "<") {
		return strings.ReplaceAll(name, ".", "_")
	}
	return name
}

func disambiguateByMappings(matches []*ClassInfo, namespaceMappings map[string]string) (*ClassInfo, bool) {
	if len(namespaceMappings) == 0 {
		return nil, false
	}
	var mappedMatches []*ClassInfo
	for _, match := range matches {
		if _, isMapped := namespaceMappings[match.Namespace]; isMapped {
			mappedMatches = append(mappedMatches, match)
		}
	}
	if len(mappedMatches) == 1 {
		return mappedMatches[0], true
	}
	return nil, false
}

func notFoundError(name, currentNamespace string) error {
	suggestion := " (searching globally)"
	if currentNamespace != "" {
		suggestion = fmt.Sprintf(" (searching in namespace '%s' and globally)", currentNamespace)
	}
	return fmt.Errorf("type '%s' not found in registry%s. This type is referenced but was not parsed from the input files. Check if the type exists in the input or needs to be mapped via --map flag",
		name, suggestion)
}

func firstNonEmpty(primary, fallback string) string {
	if primary != "" {
		return primary
	}
	return fallback
}

func mergeUsings(existing, incoming []string) []string {
	seen := make(map[string]bool, len(existing)+len(incoming))
	merged := make([]string, 0, len(existing)+len(incoming))
	for _, list := range [][]string{existing, incoming} {
		for _, u := range list {
			if !seen[u] {
				seen[u] = true
				merged = append(merged, u)
			}
		}
	}
	return merged
}

func mergeClasses(existing, incoming *ClassInfo) *ClassInfo {
	return &ClassInfo{
		Name:                       existing.Name,
		Namespace:                  existing.Namespace,
		Usings:                     mergeUsings(existing.Usings, incoming.Usings),
		Attributes:                 append(slices.Clone(existing.Attributes), incoming.Attributes...),
		BaseTypes:                  append(slices.Clone(existing.BaseTypes), incoming.BaseTypes...),
		Fields:                     append(slices.Clone(existing.Fields), incoming.Fields...),
		Properties:                 append(slices.Clone(existing.Properties), incoming.Properties...),
		Methods:                    append(slices.Clone(existing.Methods), incoming.Methods...),
		EnumValues:                 append(slices.Clone(existing.EnumValues), incoming.EnumValues...),
		IsInterface:                existing.IsInterface || incoming.IsInterface,
		IsEnum:                     existing.IsEnum || incoming.IsEnum,
		IsStruct:                   existing.IsStruct || incoming.IsStruct,
		IsFlags:                    existing.IsFlags || incoming.IsFlags,
		EnumUnderlyingType:         firstNonEmpty(existing.EnumUnderlyingType, incoming.EnumUnderlyingType),
		JsonConverter:              firstNonEmpty(existing.JsonConverter, incoming.JsonConverter),
		IsAbstract:                 existing.IsAbstract || incoming.IsAbstract,
		IsMemoryPackable:           existing.IsMemoryPackable || incoming.IsMemoryPackable,
		MemoryPackGenerateType:     firstNonEmpty(existing.MemoryPackGenerateType, incoming.MemoryPackGenerateType),
		MemoryPackUnions:           append(slices.Clone(existing.MemoryPackUnions), incoming.MemoryPackUnions...),
		MemoryPackCustomFormatters: append(slices.Clone(existing.MemoryPackCustomFormatters), incoming.MemoryPackCustomFormatters...),
	}
}
