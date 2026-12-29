package types

import (
	"fmt"
	"sort"
	"strings"

	"github.com/sirupsen/logrus"
)

// Resolver handles type resolution and cross-reference discovery
type Resolver struct {
	registry             *Registry
	namespaceMappings    map[string]string
	logger               *logrus.Logger
	dependencyExpander   DependencyExpander
	memoryPackMode       bool
	unmanagedStructs     map[string]bool
	customFormatterAttrs map[string]bool
}

// DependencyExpander returns additional registry keys required by source
// semantics that are not visible through ordinary type references.
type DependencyExpander func(class *ClassInfo, registry *Registry) []string

// ResolverOption configures a Resolver.
type ResolverOption func(*Resolver)

// WithDependencyExpander configures explicit cross-reference expansion.
func WithDependencyExpander(expand DependencyExpander) ResolverOption {
	return func(r *Resolver) {
		r.dependencyExpander = expand
	}
}

// WithMemoryPackMode configures resolution rules for MemoryPack targets
// (honoring [MemoryPackIgnore], [MemoryPackInclude], backing fields, and
// ignoring non-union framework interfaces).
func WithMemoryPackMode(enabled bool) ResolverOption {
	return func(r *Resolver) {
		r.memoryPackMode = enabled
	}
}

func (r *Resolver) ensureMemoryPackMeta() (map[string]bool, map[string]bool) {
	if r.unmanagedStructs == nil {
		if r.registry == nil {
			r.customFormatterAttrs = make(map[string]bool)
			r.unmanagedStructs = make(map[string]bool)
		} else {
			r.customFormatterAttrs = collectCustomFormatterAttributeTypes(r.registry, r.namespaceMappings)
			r.unmanagedStructs = computeUnmanagedStructs(r.registry, r.namespaceMappings, r.customFormatterAttrs)
		}
	}
	return r.unmanagedStructs, r.customFormatterAttrs
}

// UnmanagedStructs returns a defensive copy of the cached MemoryPack unmanaged
// struct classification map, or nil if MemoryPack mode is not enabled.
func (r *Resolver) UnmanagedStructs() map[string]bool {
	if !r.memoryPackMode {
		return nil
	}
	src, _ := r.ensureMemoryPackMeta()
	out := make(map[string]bool, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

// MemoryPackDependencies returns all [MemoryPackUnion] subtype keys declared on class.
func MemoryPackDependencies(class *ClassInfo, registry *Registry) []string {
	if class == nil || len(class.MemoryPackUnions) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(class.MemoryPackUnions))
	dependencies := make([]string, 0, len(class.MemoryPackUnions))
	for _, union := range class.MemoryPackUnions {
		target, ok := resolveUnionTarget(registry, union.Type, class.Namespace, class.Usings, nil)
		if !ok {
			continue
		}
		key := qualifiedClassName(target)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		dependencies = append(dependencies, key)
	}
	sort.Strings(dependencies)
	return dependencies
}

func resolveUnionTarget(
	registry *Registry,
	rawType string,
	currentNamespace string,
	usings []string,
	namespaceMappings map[string]string,
) (*ClassInfo, bool) {
	name := strings.TrimSpace(rawType)
	if name == "" {
		return nil, false
	}
	if target, ok := registry.Lookup(name); ok {
		return target, true
	}
	normalizedName := name
	if strings.Contains(name, ".") && !strings.Contains(name, "<") {
		normalizedName = strings.ReplaceAll(name, ".", "_")
	}
	for ns := currentNamespace; ns != ""; ns = enclosing(ns, ".") {
		if target, ok := registry.Lookup(ns + "." + name); ok {
			return target, true
		}
		if normalizedName != name {
			if target, ok := registry.Lookup(ns + "." + normalizedName); ok {
				return target, true
			}
		}
	}
	if target, ok := registry.Lookup("." + name); ok {
		return target, true
	}
	if normalizedName != name {
		if target, ok := registry.Lookup("." + normalizedName); ok {
			return target, true
		}
	}
	if len(usings) > 0 {
		var usingMatches []*ClassInfo
		seen := make(map[string]bool)
		for _, ns := range usings {
			for _, candidate := range []string{ns + "." + name, ns + "." + normalizedName} {
				if seen[candidate] {
					continue
				}
				if target, ok := registry.Lookup(candidate); ok {
					seen[candidate] = true
					usingMatches = append(usingMatches, target)
				}
			}
		}
		if len(usingMatches) == 1 {
			return usingMatches[0], true
		}
	}
	if target, err := registry.LookupByNameWithMappings(name, currentNamespace, namespaceMappings); err == nil {
		return target, true
	}
	return nil, false
}

// resolveScopedTarget resolves rawType using C# lexical scoping precedence:
// exact qualified lookup, enclosing nested classes, enclosing namespaces,
// global namespace, using directives, and mapped fallback.
func resolveScopedTarget(
	registry *Registry,
	rawType string,
	currentNamespace string,
	usings []string,
	currentClass string,
	namespaceMappings map[string]string,
) (*ClassInfo, bool) {
	name := strings.TrimSpace(rawType)
	if name == "" {
		return nil, false
	}
	if target, ok := registry.Lookup(name); ok {
		return target, true
	}
	normalizedName := name
	if strings.Contains(name, ".") && !strings.Contains(name, "<") {
		normalizedName = strings.ReplaceAll(name, ".", "_")
	}
	for cls := currentClass; cls != ""; cls = enclosing(cls, "_") {
		for _, candidate := range []string{
			qualifiedTypeName(currentNamespace, cls+"_"+name),
			qualifiedTypeName(currentNamespace, cls+"_"+normalizedName),
		} {
			if target, ok := registry.Lookup(candidate); ok {
				return target, true
			}
		}
	}
	return resolveUnionTarget(registry, name, currentNamespace, usings, namespaceMappings)
}

// NewResolver creates a new type resolver
func NewResolver(
	registry *Registry,
	namespaceMappings map[string]string,
	logger *logrus.Logger,
	options ...ResolverOption,
) *Resolver {
	r := &Resolver{
		registry:          registry,
		namespaceMappings: namespaceMappings,
		logger:            logger,
	}
	for _, option := range options {
		option(r)
	}
	return r
}

// ResolveClasses filters classes by namespace and discovers cross-referenced types
func (r *Resolver) ResolveClasses(namespaceFilter string) ([]*ClassInfo, error) {
	// Step 1: Filter classes by target namespace
	filteredClasses := r.filterByNamespace(namespaceFilter)

	if len(filteredClasses) == 0 {
		// No classes matched - provide helpful error
		availableNamespaces := r.registry.GetNamespaces()
		return nil, fmt.Errorf("no classes found matching namespace filter: %q\nAvailable namespaces: %v",
			namespaceFilter, availableNamespaces)
	}

	// Step 2: Discover cross-referenced types from unmapped namespaces
	// Auto-discovery finds all types referenced by filtered classes,
	// but only includes those from namespaces that are NOT mapped
	crossReferenced := r.discoverCrossReferences(filteredClasses)
	return append(filteredClasses, crossReferenced...), nil
}

// ResolveRoots resolves explicit fully-qualified root C# types and discovers
// their transitive closure (including dependency expander targets).
func (r *Resolver) ResolveRoots(roots []string) ([]*ClassInfo, error) {
	if len(roots) == 0 {
		return nil, fmt.Errorf("at least one root type is required")
	}
	seen := make(map[string]struct{}, len(roots))
	rootClasses := make([]*ClassInfo, 0, len(roots))
	for _, raw := range roots {
		root := strings.TrimSpace(raw)
		if root == "" {
			return nil, fmt.Errorf("root type name cannot be empty")
		}
		class, ok := r.registry.Lookup(root)
		if !ok && !strings.Contains(root, ".") {
			class, ok = r.registry.Lookup("." + root)
		}
		if !ok {
			return nil, fmt.Errorf("root type %q not found in registry", root)
		}
		key := r.makeKey(class.Namespace, class.Name)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		rootClasses = append(rootClasses, class)
	}

	crossReferenced := r.discoverCrossReferences(rootClasses)
	return append(rootClasses, crossReferenced...), nil
}

// filterByNamespace filters classes matching the namespace pattern
func (r *Resolver) filterByNamespace(pattern string) []*ClassInfo {
	if pattern == "" {
		// No filter - return all classes
		return r.registry.GetAllClasses()
	}

	result := make([]*ClassInfo, 0)
	allClasses := r.registry.GetAllClasses()

	// Support wildcard matching (e.g., "MX.NetworkProtocol.*")
	isWildcard := strings.HasSuffix(pattern, ".*")
	if isWildcard {
		prefix := strings.TrimSuffix(pattern, ".*")
		for _, class := range allClasses {
			if strings.HasPrefix(class.Namespace, prefix) && !r.shouldSkipClass(class) {
				result = append(result, class)
			}
		}
	} else {
		// Exact match
		for _, class := range allClasses {
			if class.Namespace == pattern && !r.shouldSkipClass(class) {
				result = append(result, class)
			}
		}
	}

	return result
}

// discoverCrossReferences finds all types referenced by the given classes
func (r *Resolver) discoverCrossReferences(classes []*ClassInfo) []*ClassInfo {
	// Use a map to track which classes we've already processed
	processed := make(map[string]bool)
	for _, class := range classes {
		key := r.makeKey(class.Namespace, class.Name)
		processed[key] = true
	}

	// Track who references what for debugging
	referencedBy := make(map[string]string) // maps type key -> referencing class key

	// Collect cross-referenced types recursively
	crossReferenced := make([]*ClassInfo, 0)
	queue := append([]*ClassInfo{}, classes...)

	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]

		// Collect all type references from this class
		referencedTypes := r.collectReferencedTypes(current)

		// Per-converter dependency expansion (e.g. polymorphic wrapper subclasses).
		if r.dependencyExpander != nil {
			referencedTypes = append(referencedTypes, r.dependencyExpander(current, r.registry)...)
		}

		// For each referenced type, check if it should be added
		for _, typeName := range referencedTypes {
			// Skip if already processed
			if processed[typeName] {
				continue
			}

			// Skip primitive types
			if r.isPrimitiveType(typeName) {
				continue
			}

			// Lookup in registry
			class, exists := r.registry.Lookup(typeName)
			if !exists {
				// Type not found - will be caught during type mapping
				continue
			}

			// Skip if type's namespace is mapped (external dependency)
			if r.isNamespaceMapped(class.Namespace) {
				continue
			}

			// Skip infrastructure/framework namespaces that should never be converted
			if r.isInfrastructureNamespace(class.Namespace) {
				r.logger.Debugf("Skipping infrastructure type: %s.%s", class.Namespace, class.Name)
				continue
			}

			// Check if type is already in the filtered set
			key := r.makeKey(class.Namespace, class.Name)
			if processed[key] {
				continue
			}

			// Track the reference chain
			currentKey := r.makeKey(current.Namespace, current.Name)
			referencedBy[key] = currentKey

			// Log cross-reference discovery
			r.logger.Infof("Cross-reference: %s.%s <- referenced by %s.%s",
				class.Namespace, class.Name, current.Namespace, current.Name)

			// Add to cross-referenced set
			crossReferenced = append(crossReferenced, class)
			processed[key] = true

			// Add to queue for recursive processing
			queue = append(queue, class)
		}
	}

	return crossReferenced
}

// collectReferencedTypes extracts all type names referenced by a class
func (r *Resolver) collectReferencedTypes(class *ClassInfo) []string {
	if r.memoryPackMode {
		return r.collectMemoryPackReferencedTypes(class)
	}
	typeNames := make([]string, 0)

	// Collect from base types
	for _, baseType := range class.BaseTypes {
		typeNames = append(typeNames, r.extractTypeNames(baseType)...)
	}

	// Collect from fields (excluding JSON-ignored and compiler backing fields)
	for _, field := range class.Fields {
		if field.JsonIgnore || field.IsBackingField {
			continue
		}
		if len(field.Modifiers) > 0 && !isSerializableMember(field.Modifiers, field.Tags) {
			continue
		}
		typeNames = append(typeNames, r.extractTypeNames(field.Type)...)
	}

	// Collect from properties (excluding JSON-ignored)
	for _, prop := range class.Properties {
		if prop.JsonIgnore {
			continue
		}
		if len(prop.Modifiers) > 0 && !isSerializableMember(prop.Modifiers, prop.Tags) {
			continue
		}
		typeNames = append(typeNames, r.extractTypeNames(prop.Type)...)
	}

	// NOTE: Methods are NOT converted, so we don't collect types from methods

	return typeNames
}

func (r *Resolver) collectMemoryPackReferencedTypes(class *ClassInfo) []string {
	typeNames := make([]string, 0)

	for _, baseType := range class.BaseTypes {
		expr, err := ParseTypeExpr(baseType)
		if err != nil {
			continue
		}
		if expr.Kind != TypeNamed {
			continue
		}
		if isMemoryPackFrameworkInterface(expr.Name) {
			continue
		}
		shortBase := expr.Name
		if idx := strings.LastIndexByte(shortBase, '.'); idx >= 0 {
			shortBase = shortBase[idx+1:]
		}
		switch shortBase {
		case "KeyedCollection":
			if len(expr.Arguments) == 2 {
				typeNames = append(typeNames, r.extractTypeNamesFromExpr(expr.Arguments[1], class.Namespace, class.Usings, class.Name, true)...)
				continue
			}
		case "Collection", "ObservableCollection", "ReadOnlyCollection", "ReadOnlyObservableCollection":
			if len(expr.Arguments) == 1 {
				typeNames = append(typeNames, r.extractTypeNamesFromExpr(expr.Arguments[0], class.Namespace, class.Usings, class.Name, true)...)
				continue
			}
		}
		if target, ok := resolveScopedTarget(r.registry, expr.Name, class.Namespace, class.Usings, class.Name, r.namespaceMappings); ok {
			if target.IsInterface && len(target.MemoryPackUnions) == 0 {
				continue
			}
			typeNames = append(typeNames, r.makeKey(target.Namespace, target.Name))
		}
	}

	unmanaged, _ := r.ensureMemoryPackMeta()
	isUnmanaged := unmanaged[r.makeKey(class.Namespace, class.Name)]
	for _, member := range collectMemoryPackRawMembers(class, isUnmanaged) {
		expr, err := ParseTypeExpr(member.sourceType)
		if err != nil {
			continue
		}
		typeNames = append(typeNames, r.extractTypeNamesFromExpr(expr, class.Namespace, class.Usings, class.Name, false)...)
	}

	return typeNames
}

func (r *Resolver) extractTypeNamesFromExpr(
	expr TypeExpr,
	currentNamespace string,
	usings []string,
	currentClass string,
	allowOpaque bool,
) []string {
	switch expr.Kind {
	case TypeNullable:
		if expr.Element == nil {
			return nil
		}
		return r.extractTypeNamesFromExpr(*expr.Element, currentNamespace, usings, currentClass, false)
	case TypeArray:
		if expr.Element == nil {
			return nil
		}
		return r.extractTypeNamesFromExpr(*expr.Element, currentNamespace, usings, currentClass, true)
	case TypeNamed:
		if len(expr.Arguments) > 0 {
			if expr.Name == "KeyedCollection" && len(expr.Arguments) == 2 {
				return r.extractTypeNamesFromExpr(expr.Arguments[1], currentNamespace, usings, currentClass, true)
			}
			isCollection := isMemoryPackCollectionGeneric(expr.Name)
			var out []string
			if !isCollection && !r.isGenericCollectionType(expr.Name) && expr.Name != "System.Nullable" {
				if target, ok := resolveUnionTarget(r.registry, expr.Name, currentNamespace, usings, r.namespaceMappings); ok {
					out = append(out, r.makeKey(target.Namespace, target.Name))
				}
			}
			for _, arg := range expr.Arguments {
				out = append(out, r.extractTypeNamesFromExpr(arg, currentNamespace, usings, currentClass, isCollection)...)
			}
			return out
		}
		if r.isPrimitiveType(expr.Name) || isUnityBuiltinType(expr.Name) {
			return nil
		}
		target, ok := resolveScopedTarget(r.registry, expr.Name, currentNamespace, usings, currentClass, r.namespaceMappings)
		if !ok {
			return nil
		}
		_, customFormatterAttrs := r.ensureMemoryPackMeta()
		if allowOpaque && isMemoryPackOpaque(target, r.registry, r.namespaceMappings, customFormatterAttrs) {
			return nil
		}
		return []string{r.makeKey(target.Namespace, target.Name)}
	}
	return nil
}

func isMemoryPackCollectionGeneric(name string) bool {
	switch name {
	case "List", "IEnumerable", "IList", "ICollection", "IReadOnlyList", "IReadOnlyCollection",
		"Collection", "ObservableCollection", "ReadOnlyCollection", "ReadOnlyObservableCollection",
		"HashSet", "ISet", "KeyedCollection",
		"Dictionary", "IDictionary", "IReadOnlyDictionary":
		return true
	default:
		return false
	}
}

func isMemoryPackFrameworkInterface(name string) bool {
	short := name
	if idx := strings.LastIndexByte(short, '.'); idx >= 0 {
		short = short[idx+1:]
	}
	switch short {
	case "IMemoryPackable", "IMemoryPackFormatterRegister",
		"IComparable", "IEquatable", "ICloneable", "IDisposable",
		"IFormattable", "ISerializable":
		return true
	default:
		return false
	}
}

func isUnityBuiltinType(name string) bool {
	switch name {
	case "Vector2", "UnityEngine.Vector2",
		"Vector3", "UnityEngine.Vector3",
		"Vector4", "UnityEngine.Vector4",
		"Quaternion", "UnityEngine.Quaternion",
		"Color", "UnityEngine.Color":
		return true
	default:
		return false
	}
}

// extractTypeNames extracts fully qualified type names from a type string
// Handles generics, arrays, nullable types, etc.
func (r *Resolver) extractTypeNames(typeStr string) []string {
	typeNames := make([]string, 0)

	// Remove nullable suffix (C# nullable types like "WeaponSetting?")
	typeStr = strings.TrimSuffix(typeStr, "?")

	// Remove array suffix
	typeStr = strings.TrimSuffix(typeStr, "[]")

	// Handle generics: List<T>, Dictionary<K,V>
	if strings.Contains(typeStr, "<") {
		// Extract generic type name
		parts := strings.SplitN(typeStr, "<", 2)
		genericName := parts[0]

		// Skip generic collection types (List, Dictionary, etc.)
		if !r.isGenericCollectionType(genericName) {
			// Try to resolve the generic type itself
			if class, err := r.registry.LookupByName(genericName, ""); err == nil {
				typeNames = append(typeNames, r.makeKey(class.Namespace, class.Name))
			}
		}

		// Extract type arguments
		argsStr := strings.TrimSuffix(parts[1], ">")
		args := r.parseTypeArguments(argsStr)
		for _, arg := range args {
			typeNames = append(typeNames, r.extractTypeNames(arg)...)
		}

		return typeNames
	}

	// Check if typeStr is a fully qualified name (contains dots)
	if strings.Contains(typeStr, ".") {
		// Try direct lookup first with fully qualified name
		if class, exists := r.registry.Lookup(typeStr); exists {
			typeNames = append(typeNames, r.makeKey(class.Namespace, class.Name))
			return typeNames
		}
		// If not found directly, extract the class name and try LookupByName
		parts := strings.Split(typeStr, ".")
		className := parts[len(parts)-1]
		if className != "" {
			if class, err := r.registry.LookupByName(className, ""); err == nil {
				typeNames = append(typeNames, r.makeKey(class.Namespace, class.Name))
			}
		}
		return typeNames
	}

	// Try to resolve as a custom type
	if class, err := r.registry.LookupByName(typeStr, ""); err == nil {
		typeNames = append(typeNames, r.makeKey(class.Namespace, class.Name))
	}

	return typeNames
}

// parseTypeArguments parses generic type arguments
func (r *Resolver) parseTypeArguments(argsStr string) []string {
	args := make([]string, 0)
	depth := 0
	current := strings.Builder{}

	for _, ch := range argsStr {
		switch ch {
		case '<':
			depth++
			current.WriteRune(ch)
		case '>':
			depth--
			current.WriteRune(ch)
		case ',':
			if depth == 0 {
				args = append(args, strings.TrimSpace(current.String()))
				current.Reset()
			} else {
				current.WriteRune(ch)
			}
		default:
			current.WriteRune(ch)
		}
	}

	if current.Len() > 0 {
		args = append(args, strings.TrimSpace(current.String()))
	}

	return args
}

// isPrimitiveType checks if a type is a C# primitive type
func (r *Resolver) isPrimitiveType(typeName string) bool {
	primitives := map[string]bool{
		"int": true, "long": true, "short": true, "byte": true,
		"sbyte": true, "uint": true, "ulong": true, "ushort": true,
		"float": true, "double": true, "decimal": true,
		"bool": true, "string": true, "char": true,
		"object": true, "void": true, "DateTime": true,
	}
	return primitives[typeName]
}

// isGenericCollectionType checks if a type is a generic collection (List, Dictionary, etc.)
func (r *Resolver) isGenericCollectionType(typeName string) bool {
	collections := map[string]bool{
		"List": true, "Dictionary": true, "IEnumerable": true,
		"IList": true, "ICollection": true, "IDictionary": true,
		"Nullable": true, "TypedJsonWrapper": true, "ValueTuple": true, "Tuple": true,
		"KeyValuePair": true, "IReadOnlyList": true, "IReadOnlyDictionary": true,
		"IReadOnlyCollection": true, "HashSet": true, "ISet": true,
		"IEqualityComparer": true, "IComparer": true, "Comparer": true,
		"EqualityComparer": true, "IEnumerator": true, "IAsyncEnumerable": true,
	}
	return collections[typeName]
}

// makeKey creates a registry key from namespace and name
func (r *Resolver) makeKey(namespace, name string) string {
	if namespace == "" {
		return "." + name
	}
	return namespace + "." + name
}

// isNamespaceMapped checks if a namespace has a mapping (is external)
func (r *Resolver) isNamespaceMapped(namespace string) bool {
	_, mapped := r.namespaceMappings[namespace]
	return mapped
}

// shouldSkipClass determines if a class should be skipped during conversion
// This includes generic wrapper types that are handled transparently by the mapper
func (r *Resolver) shouldSkipClass(class *ClassInfo) bool {
	// Skip generic wrapper/utility types that should never be generated as standalone types
	if r.isGenericCollectionType(class.Name) {
		return true
	}

	// In MemoryPack mode, skip Il2Cpp generated formatter/compiler-generated helper classes
	// (e.g., nested private FooFormatter : MemoryPackFormatter<Foo> and [CompilerGenerated] __c)
	// when selecting via --namespace. Registry still retains all parsed classes for MP3 checks.
	if r.memoryPackMode && isMemoryPackHelperClass(class) {
		return true
	}

	// Skip classes with unresolved generic parameters (e.g., EventArgs<T> where T is not bound)
	// Check if any property/field uses generic type parameters like T, TKey, TValue
	for _, prop := range class.Properties {
		if r.isGenericTypeParameter(prop.Type) {
			r.logger.Debugf("Skipping generic class %s.%s with unresolved type parameter in property %s: %s",
				class.Namespace, class.Name, prop.Name, prop.Type)
			return true
		}
	}
	for _, field := range class.Fields {
		if r.isGenericTypeParameter(field.Type) {
			r.logger.Debugf("Skipping generic class %s.%s with unresolved type parameter in field %s: %s",
				class.Namespace, class.Name, field.Name, field.Type)
			return true
		}
	}

	return false
}

func isMemoryPackHelperClass(class *ClassInfo) bool {
	if class == nil || class.IsMemoryPackable || class.IsEnum {
		return false
	}
	for _, attr := range class.Attributes {
		short := attr
		if idx := strings.LastIndexByte(short, '.'); idx >= 0 {
			short = short[idx+1:]
		}
		short = strings.TrimSuffix(short, "Attribute")
		if short == "CompilerGenerated" {
			return true
		}
	}
	for _, rawBase := range class.BaseTypes {
		expr, err := ParseTypeExpr(rawBase)
		if err != nil || expr.Kind != TypeNamed {
			continue
		}
		short := expr.Name
		if idx := strings.LastIndexByte(short, '.'); idx >= 0 {
			short = short[idx+1:]
		}
		if short == "MemoryPackFormatter" || short == "MemoryPackCustomFormatterAttribute" {
			return true
		}
	}
	return false
}

// isGenericTypeParameter checks if a type name is a generic parameter (T, TKey, TValue, etc.)
func (r *Resolver) isGenericTypeParameter(typeName string) bool {
	// Single uppercase letters are generic parameters: T, K, V, etc.
	if len(typeName) == 1 && typeName[0] >= 'A' && typeName[0] <= 'Z' {
		return true
	}
	// Common .NET generic parameter names
	commonParams := []string{"TKey", "TValue", "TResult", "TSource", "TElement", "TItem"}
	for _, param := range commonParams {
		if typeName == param {
			return true
		}
	}
	return false
}

// isInfrastructureNamespace checks if a namespace is part of infrastructure/framework
// that should never be converted (serialization, system types, etc.)
func (r *Resolver) isInfrastructureNamespace(namespace string) bool {
	// List of infrastructure namespaces to skip
	infraNamespaces := []string{
		"MemoryPack",            // Serialization framework
		"System",                // .NET system types
		"Microsoft",             // Microsoft framework types
		"Newtonsoft.Json",       // JSON.NET
		"UnityEngine.Events",    // Unity event system (usually generic)
		"Vuplex",                // Vuplex WebView plugin
		"UnityEngine.UI",        // Unity UI framework
		"UnityEngine.Rendering", // Unity rendering framework
		"System.Type",
	}

	for _, infra := range infraNamespaces {
		if namespace == infra || strings.HasPrefix(namespace, infra+".") {
			return true
		}
	}
	return false
}
