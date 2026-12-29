// Package memorypack provides a read-only MemoryPack metadata index
// (unmanaged struct classification, opaque abstract/interface detection,
// custom formatter discovery, member selection, and DiffableCs RVA ordering).
package memorypack

import (
	"maps"
	"slices"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
)

// Index holds read-only MemoryPack semantic classifications derived once from a Registry.
type Index struct {
	registry             *csharp.Registry
	namespaceMappings    map[string]string
	customFormatterAttrs map[string]bool
	unmanagedStructs     map[string]bool
}

type customAttrLookup struct {
	registry             *csharp.Registry
	namespaceMappings    map[string]string
	customFormatterAttrs map[string]bool
}

type unmanagedAnalyzer struct {
	registry          *csharp.Registry
	namespaceMappings map[string]string
	attrLookup        customAttrLookup
	memo              map[string]bool
	visiting          map[string]bool
}

// NewIndex builds a read-only MemoryPack index for registry and namespaceMappings.
func NewIndex(registry *csharp.Registry, namespaceMappings map[string]string) *Index {
	clonedMappings := maps.Clone(namespaceMappings)
	if registry == nil {
		return &Index{
			namespaceMappings:    clonedMappings,
			customFormatterAttrs: make(map[string]bool),
			unmanagedStructs:     make(map[string]bool),
		}
	}
	customAttrs := collectCustomFormatterAttributeTypes(registry, clonedMappings)
	attrLookup := customAttrLookup{
		registry:             registry,
		namespaceMappings:    clonedMappings,
		customFormatterAttrs: customAttrs,
	}
	analyzer := &unmanagedAnalyzer{
		registry:          registry,
		namespaceMappings: clonedMappings,
		attrLookup:        attrLookup,
		memo:              make(map[string]bool),
		visiting:          make(map[string]bool),
	}
	return &Index{
		registry:             registry,
		namespaceMappings:    clonedMappings,
		customFormatterAttrs: customAttrs,
		unmanagedStructs:     analyzer.computeAll(),
	}
}

// IsUnmanaged reports whether the qualified C# type name is a MemoryPack unmanaged struct.
func (idx *Index) IsUnmanaged(qualifiedName string) bool {
	if idx == nil {
		return false
	}
	return idx.unmanagedStructs[qualifiedName]
}

// UnmanagedStructs returns a defensive copy of the unmanaged struct classification map.
func (idx *Index) UnmanagedStructs() map[string]bool {
	if idx == nil {
		return nil
	}
	return maps.Clone(idx.unmanagedStructs)
}

// HasCustomFormatterAttribute checks whether any attribute in attrs resolves to a
// class derived from MemoryPackCustomFormatterAttribute<...>.
func (idx *Index) HasCustomFormatterAttribute(attrs []string, scope csharp.Scope) (string, bool) {
	if idx == nil {
		return "", false
	}
	lookup := customAttrLookup{
		registry:             idx.registry,
		namespaceMappings:    idx.namespaceMappings,
		customFormatterAttrs: idx.customFormatterAttrs,
	}
	return lookup.find(attrs, scope)
}

// IsCollectionSubclass reports whether class directly or transitively extends a
// known generic collection base type or declares GenerateType.Collection.
func (idx *Index) IsCollectionSubclass(class *csharp.ClassInfo) bool {
	if class == nil {
		return false
	}
	var reg *csharp.Registry
	var mappings map[string]string
	if idx != nil {
		reg = idx.registry
		mappings = idx.namespaceMappings
	}
	return isCollectionSubclassInRegistry(class, reg, mappings)
}

// IsOpaque reports whether class is an abstract class or interface without
// [MemoryPackable], [MemoryPackUnion], custom formatters, or a collection base.
// Such types have no MemoryPack formatter and are permitted only as collection/array elements.
func (idx *Index) IsOpaque(class *csharp.ClassInfo) bool {
	if class == nil || class.IsEnum || class.IsStruct {
		return false
	}
	if !class.IsAbstract && !class.IsInterface {
		return false
	}
	if class.IsMemoryPackable || len(class.MemoryPackUnions) > 0 || len(class.MemoryPackCustomFormatters) > 0 {
		return false
	}
	if _, ok := idx.HasCustomFormatterAttribute(class.Attributes, class.Scope()); ok {
		return false
	}
	return !idx.IsCollectionSubclass(class)
}

// UnionDependencies returns all [MemoryPackUnion] subtype keys declared on class.
func UnionDependencies(class *csharp.ClassInfo, registry *csharp.Registry) []string {
	if class == nil || len(class.MemoryPackUnions) == 0 || registry == nil {
		return nil
	}
	seen := make(map[string]struct{}, len(class.MemoryPackUnions))
	dependencies := make([]string, 0, len(class.MemoryPackUnions))
	scope := class.Scope()
	for _, union := range class.MemoryPackUnions {
		target, ok := registry.ResolveInNamespaceScope(union.Type, scope, nil)
		if !ok {
			continue
		}
		key := target.QualifiedName()
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		dependencies = append(dependencies, key)
	}
	slices.Sort(dependencies)
	return dependencies
}

// IsFrameworkInterface reports whether name is a standard MemoryPack or .NET
// framework interface ignored during MemoryPack inheritance analysis.
func IsFrameworkInterface(name string) bool {
	switch csharp.ShortName(name) {
	case "IMemoryPackable", "IMemoryPackFormatterRegister",
		"IComparable", "IEquatable", "ICloneable", "IDisposable",
		"IFormattable", "ISerializable":
		return true
	default:
		return false
	}
}

// IsHelperClass reports whether class is a compiler- or Il2Cpp-generated
// formatter/closure helper that should be skipped during namespace selection.
func IsHelperClass(class *csharp.ClassInfo) bool {
	if class == nil || class.IsMemoryPackable || class.IsEnum {
		return false
	}
	for _, attr := range class.Attributes {
		if csharp.ShortAttributeName(attr) == "CompilerGenerated" {
			return true
		}
	}
	for _, rawBase := range class.BaseTypes {
		expr, err := csharp.ParseTypeExpr(rawBase)
		if err != nil || expr.Kind != csharp.TypeNamed {
			continue
		}
		switch csharp.ShortName(expr.Name) {
		case "MemoryPackFormatter", "MemoryPackCustomFormatterAttribute":
			return true
		}
	}
	return false
}

func isCollectionSubclassInRegistry(
	class *csharp.ClassInfo,
	registry *csharp.Registry,
	namespaceMappings map[string]string,
) bool {
	visiting := make(map[string]bool)
	var check func(*csharp.ClassInfo) bool
	check = func(cur *csharp.ClassInfo) bool {
		if cur == nil {
			return false
		}
		key := cur.QualifiedName()
		if visiting[key] {
			return false
		}
		visiting[key] = true
		defer delete(visiting, key)

		if cur.MemoryPackGenerateType == "Collection" {
			return true
		}
		for _, rawBase := range cur.BaseTypes {
			expr, err := csharp.ParseTypeExpr(rawBase)
			if err != nil || expr.Kind != csharp.TypeNamed {
				continue
			}
			if expr.IsGenericCollectionBase() {
				return true
			}
			if target, ok := registry.ResolveScoped(expr.Name, cur.Scope(), namespaceMappings); ok && check(target) {
				return true
			}
		}
		return false
	}
	return check(class)
}

func (a *unmanagedAnalyzer) computeAll() map[string]bool {
	for _, class := range a.registry.GetAllClasses() {
		if class.IsStruct {
			a.isClassUnmanaged(class)
		}
	}
	return a.memo
}

func (a *unmanagedAnalyzer) isClassUnmanaged(class *csharp.ClassInfo) bool {
	if class == nil || !class.IsStruct || class.IsEnum || class.IsInterface {
		return false
	}
	key := class.QualifiedName()
	if result, ok := a.memo[key]; ok {
		return result
	}
	if a.visiting[key] {
		return false
	}
	a.visiting[key] = true
	defer delete(a.visiting, key)

	result := a.structAllowsUnmanaged(class) && a.allFieldsUnmanaged(class)
	a.memo[key] = result
	return result
}

func (a *unmanagedAnalyzer) structAllowsUnmanaged(class *csharp.ClassInfo) bool {
	if len(class.MemoryPackCustomFormatters) > 0 {
		return false
	}
	if class.MemoryPackGenerateType != "" && class.MemoryPackGenerateType != "Object" {
		return false
	}
	_, hasCustom := a.attrLookup.find(class.Attributes, class.Scope())
	return !hasCustom
}

func (a *unmanagedAnalyzer) allFieldsUnmanaged(class *csharp.ClassInfo) bool {
	scope := class.Scope()
	for _, field := range class.Fields {
		if csharp.IsNonInstanceMember(field.Modifiers) {
			continue
		}
		expr, err := csharp.ParseTypeExpr(field.Type)
		if err != nil || !a.isTypeExprUnmanaged(expr, scope) {
			return false
		}
	}
	return true
}

func (a *unmanagedAnalyzer) isTypeExprUnmanaged(expr csharp.TypeExpr, scope csharp.Scope) bool {
	if inner, ok := expr.UnwrapNullable(); ok {
		return a.isTypeExprUnmanaged(inner, scope)
	}
	if expr.Kind != csharp.TypeNamed || len(expr.Arguments) > 0 {
		return false
	}
	if csharp.IsUnmanagedPrimitiveType(expr.Name) || csharp.IsUnityBuiltinType(expr.Name) {
		return true
	}
	target, ok := a.registry.ResolveScoped(expr.Name, scope, a.namespaceMappings)
	if !ok {
		return false
	}
	if target.IsEnum {
		return true
	}
	if target.IsStruct {
		return a.isClassUnmanaged(target)
	}
	return false
}

func collectCustomFormatterAttributeTypes(
	registry *csharp.Registry,
	namespaceMappings map[string]string,
) map[string]bool {
	memo := make(map[string]bool)
	visiting := make(map[string]bool)

	var isCustomAttr func(class *csharp.ClassInfo) bool
	isCustomAttr = func(class *csharp.ClassInfo) bool {
		if class == nil || class.IsEnum || class.IsInterface || class.IsStruct {
			return false
		}
		key := class.QualifiedName()
		if res, ok := memo[key]; ok {
			return res
		}
		if visiting[key] {
			return false
		}
		visiting[key] = true
		defer delete(visiting, key)

		result := classDerivesCustomFormatterAttr(class, registry, namespaceMappings, isCustomAttr)
		memo[key] = result
		return result
	}

	out := make(map[string]bool)
	for _, class := range registry.GetAllClasses() {
		if isCustomAttr(class) {
			out[class.QualifiedName()] = true
		}
	}
	return out
}

func classDerivesCustomFormatterAttr(
	class *csharp.ClassInfo,
	registry *csharp.Registry,
	namespaceMappings map[string]string,
	check func(*csharp.ClassInfo) bool,
) bool {
	scope := class.Scope()
	for _, rawBase := range class.BaseTypes {
		expr, err := csharp.ParseTypeExpr(rawBase)
		if err != nil || expr.Kind != csharp.TypeNamed {
			continue
		}
		if csharp.ShortName(expr.Name) == "MemoryPackCustomFormatterAttribute" {
			return true
		}
		if target, ok := registry.ResolveInNamespaceScope(expr.Name, scope, namespaceMappings); ok && check(target) {
			return true
		}
	}
	return false
}

func (l customAttrLookup) find(attrs []string, scope csharp.Scope) (string, bool) {
	if len(attrs) == 0 || len(l.customFormatterAttrs) == 0 || l.registry == nil {
		return "", false
	}
	for _, rawAttr := range attrs {
		if l.matches(rawAttr, scope) {
			return rawAttr, true
		}
	}
	return "", false
}

func (l customAttrLookup) matches(rawAttr string, scope csharp.Scope) bool {
	attr := strings.TrimSpace(rawAttr)
	if attr == "" {
		return false
	}
	candidates := []string{attr}
	if !strings.HasSuffix(attr, "Attribute") {
		candidates = append(candidates, attr+"Attribute")
	}
	for _, candidate := range candidates {
		if target, ok := l.registry.ResolveInNamespaceScope(candidate, scope, l.namespaceMappings); ok {
			if l.customFormatterAttrs[target.QualifiedName()] {
				return true
			}
		}
	}
	return false
}
