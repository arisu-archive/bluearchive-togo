package types

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const mapxImportPath = "github.com/arisu-archive/mapx"

// ErrEmptyInterface is returned when a type resolves to an interface with no
// serializable members. Callers should skip such fields/properties gracefully.
var ErrEmptyInterface = errors.New("empty interface")

// Mapper handles C# to Go type conversion
type Mapper struct {
	registry          *Registry
	namespaceMappings map[string]string // C# namespace -> Go import path
	importAliases     map[string]string // Go import path -> alias
}

// Registry returns the underlying type registry.
// This is used by generators for small generation-time decisions.
func (m *Mapper) Registry() *Registry {
	return m.registry
}

// NamespaceMappings returns configured namespace->importPath mappings.
func (m *Mapper) NamespaceMappings() map[string]string {
	return m.namespaceMappings
}

// NewMapper creates a new type mapper
func NewMapper(registry *Registry, namespaceMappings map[string]string, importAliases map[string]string) *Mapper {
	if importAliases == nil {
		importAliases = make(map[string]string)
	}
	return &Mapper{
		registry:          registry,
		namespaceMappings: namespaceMappings,
		importAliases:     importAliases,
	}
}

// MapType converts a C# type string to Go type string
// currentClass: the name of the class currently being processed (for nested type resolution)
func (m *Mapper) MapType(csType string, currentNamespace string) (goType string, imports []string, err error) {
	return m.MapTypeWithContext(csType, currentNamespace, "")
}

// MapTypeWithContext converts a C# type string to Go type string with parent class context
func (m *Mapper) MapTypeWithContext(csType string, currentNamespace string, currentClass string) (goType string, imports []string, err error) {
	csType = strings.TrimSpace(csType)

	// Handle nullable types: T? -> *T
	if strings.HasSuffix(csType, "?") {
		elemType := strings.TrimSuffix(csType, "?")
		elemGoType, elemImports, err := m.MapTypeWithContext(elemType, currentNamespace, currentClass)
		if err != nil {
			return "", nil, err
		}
		// Class types already map to *T; don't double-pointer.
		if strings.HasPrefix(elemGoType, "*") {
			return elemGoType, elemImports, nil
		}
		return "*" + elemGoType, elemImports, nil
	}

	// Handle arrays: T[] -> []T
	if strings.HasSuffix(csType, "[]") {
		elemType := strings.TrimSuffix(csType, "[]")
		elemGoType, elemImports, err := m.MapTypeWithContext(elemType, currentNamespace, currentClass)
		if err != nil {
			return "", nil, err
		}
		return "[]" + elemGoType, elemImports, nil
	}

	// Handle generics: List<T>, Dictionary<K,V>, etc.
	if strings.Contains(csType, "<") {
		return m.mapGenericType(csType, currentNamespace, currentClass)
	}

	// Handle primitive types
	if goType, ok := primitiveTypeMap[csType]; ok {
		// Check if we need to import "time" for time.Duration only
		// MxTime doesn't require time package import since it's a custom type
		if goType == "time.Duration" {
			return goType, []string{"time"}, nil
		}
		return goType, nil, nil
	}

	// Handle custom types (classes, interfaces, enums)
	return m.mapCustomType(csType, currentNamespace, currentClass)
}

// mapGenericType handles generic types like List<T>, Dictionary<K,V>
func (m *Mapper) mapGenericType(csType string, currentNamespace string, currentClass string) (string, []string, error) {
	// Extract generic type name and arguments
	genericMatch := regexp.MustCompile(`^(\w+)<(.+)>$`).FindStringSubmatch(csType)
	if len(genericMatch) != 3 {
		return "", nil, fmt.Errorf("failed to parse generic type: %s", csType)
	}

	genericName := genericMatch[1]
	argsStr := genericMatch[2]

	// Parse generic arguments (handle nested generics)
	args, err := m.parseGenericArgs(argsStr)
	if err != nil {
		return "", nil, fmt.Errorf("failed to parse generic arguments in '%s': %w", csType, err)
	}

	// Map generic type based on generic name
	switch genericName {
	case "List", "IEnumerable", "IList", "ICollection", "IReadOnlyList", "IReadOnlyCollection",
		"Collection", "ObservableCollection", "ReadOnlyCollection", "ReadOnlyObservableCollection",
		"KeyedCollection":
		return m.mapCollectionType(genericName, args, currentNamespace, currentClass)

	case "Dictionary", "IDictionary", "IReadOnlyDictionary":
		return m.mapDictionaryType(genericName, args, currentNamespace, currentClass)

	case "KeyValuePair":
		return m.mapKeyValuePairType(args, currentNamespace, currentClass)

	case "Nullable":
		return m.mapNullableType(args, currentNamespace, currentClass)

	case "TypedJsonWrapper":
		return m.mapTypedJsonWrapperType(args, currentNamespace, currentClass)

	case "ValueTuple", "Tuple":
		return m.mapTupleType(genericName, args, currentNamespace, currentClass)

	default:
		// Unknown generic type - drop type parameters
		// E.g., GenericClass<T1, T2> -> GenericClass
		return m.mapCustomType(genericName, currentNamespace, currentClass)
	}
}

// parseGenericArgs parses generic type arguments, handling nested generics
func (m *Mapper) parseGenericArgs(argsStr string) ([]string, error) {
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

	if depth != 0 {
		return nil, fmt.Errorf("unbalanced angle brackets in generic arguments: %s", argsStr)
	}

	return args, nil
}

// mapCollectionType handles collection types: List, IEnumerable, IList, ICollection, IReadOnlyList, IReadOnlyCollection,
// Collection, ObservableCollection, ReadOnlyCollection, ReadOnlyObservableCollection, KeyedCollection
func (m *Mapper) mapCollectionType(genericName string, args []string, currentNamespace string, currentClass string) (string, []string, error) {
	var elemType string
	var elemImports []string
	var err error

	if genericName == "KeyedCollection" {
		if len(args) != 2 {
			return "", nil, fmt.Errorf("expected 2 type arguments for KeyedCollection, got %d", len(args))
		}
		// KeyedCollection<TKey, TValue> - use TValue (serializes as JSON array)
		elemType, elemImports, err = m.MapTypeWithContext(args[1], currentNamespace, currentClass)
	} else {
		if len(args) != 1 {
			return "", nil, fmt.Errorf("expected 1 type argument for %s, got %d", genericName, len(args))
		}
		elemType, elemImports, err = m.MapTypeWithContext(args[0], currentNamespace, currentClass)
	}

	if err != nil {
		return "", nil, err
	}

	return "[]" + elemType, elemImports, nil
}

// mapDictionaryType handles map types: Dictionary, IDictionary, IReadOnlyDictionary
func (m *Mapper) mapDictionaryType(genericName string, args []string, currentNamespace string, currentClass string) (string, []string, error) {
	if len(args) != 2 {
		return "", nil, fmt.Errorf("expected 2 type arguments for %s, got %d", genericName, len(args))
	}

	// Check if the key type is an enum - if so, use string as the key type
	keyType := "string"
	var keyImports []string
	if !m.isEnumType(args[0], currentNamespace, currentClass) {
		var err error
		keyType, keyImports, err = m.MapTypeWithContext(args[0], currentNamespace, currentClass)
		if err != nil {
			return "", nil, fmt.Errorf("failed to map %s key type ('%s'): %w", genericName, args[0], err)
		}
	}

	valueType, valueImports, err := m.MapTypeWithContext(args[1], currentNamespace, currentClass)
	if err != nil {
		return "", nil, fmt.Errorf("failed to map %s value type ('%s'): %w", genericName, args[1], err)
	}

	allImports := append(keyImports, valueImports...)
	allImports = append(allImports, mapxImportPath)
	return fmt.Sprintf("*mapx.OrderedMap[%s, %s]", keyType, valueType), allImports, nil
}

// mapKeyValuePairType handles KeyValuePair<K,V>
func (m *Mapper) mapKeyValuePairType(args []string, currentNamespace string, currentClass string) (string, []string, error) {
	if len(args) != 2 {
		return "", nil, fmt.Errorf("expected 2 type arguments for KeyValuePair, got %d", len(args))
	}

	keyType, keyImports, err := m.MapTypeWithContext(args[0], currentNamespace, currentClass)
	if err != nil {
		return "", nil, err
	}

	valueType, valueImports, err := m.MapTypeWithContext(args[1], currentNamespace, currentClass)
	if err != nil {
		return "", nil, err
	}

	allImports := append(keyImports, valueImports...)
	return fmt.Sprintf("struct { Key %s; Value %s }", keyType, valueType), allImports, nil
}

// mapNullableType handles Nullable<T>
func (m *Mapper) mapNullableType(args []string, currentNamespace string, currentClass string) (string, []string, error) {
	if len(args) != 1 {
		return "", nil, fmt.Errorf("expected 1 type argument for Nullable, got %d", len(args))
	}

	elemType, elemImports, err := m.MapTypeWithContext(args[0], currentNamespace, currentClass)
	if err != nil {
		return "", nil, err
	}

	// Class types already map to *T; don't double-pointer.
	if strings.HasPrefix(elemType, "*") {
		return elemType, elemImports, nil
	}
	return "*" + elemType, elemImports, nil
}

// mapTypedJsonWrapperType handles TypedJsonWrapper<T> - unwraps to inner type
func (m *Mapper) mapTypedJsonWrapperType(args []string, currentNamespace string, currentClass string) (string, []string, error) {
	if len(args) != 1 {
		return "", nil, fmt.Errorf("expected 1 type argument for TypedJsonWrapper, got %d", len(args))
	}

	// Simply return the inner type
	return m.MapTypeWithContext(args[0], currentNamespace, currentClass)
}

// mapTupleType handles ValueTuple<T1, T2, ...> and Tuple<T1, T2, ...>
func (m *Mapper) mapTupleType(genericName string, args []string, currentNamespace string, currentClass string) (string, []string, error) {
	if len(args) == 0 {
		return "", nil, fmt.Errorf("%s requires at least 1 type argument", genericName)
	}

	allImports := make([]string, 0)
	var fields []string

	for i, arg := range args {
		fieldType, fieldImports, err := m.MapTypeWithContext(arg, currentNamespace, currentClass)
		if err != nil {
			return "", nil, fmt.Errorf("failed to map %s type argument %d ('%s'): %w", genericName, i+1, arg, err)
		}
		allImports = append(allImports, fieldImports...)
		fields = append(fields, fmt.Sprintf("Item%d %s", i+1, fieldType))
	}

	return fmt.Sprintf("struct { %s }", strings.Join(fields, "; ")), allImports, nil
}

// isReferenceClass returns true if the class is a concrete reference type in C#.
// In C#, all class instances are inherently nullable (reference types), so they
// are represented as pointers in Go to allow nil to express null.
// Collection subclasses are excluded: they serialize as JSON arrays and map to Go
// slices, which are already reference types (nil = null).
func isReferenceClass(class *ClassInfo) bool {
	return !class.IsEnum && !class.IsInterface && !class.IsAbstract && !class.IsCollectionSubclass()
}

// mapCustomType handles user-defined types (classes, interfaces, structs, enums)
func (m *Mapper) mapCustomType(typeName string, currentNamespace string, currentClass string) (string, []string, error) {
	// Check if it's a generic type parameter (single uppercase letter like T, K, V, TKey, TValue)
	if m.isGenericTypeParameter(typeName) {
		return "", nil, fmt.Errorf("generic type parameter '%s' cannot be resolved without concrete type", typeName)
	}

	// Check if it's a fully qualified name (contains dot)
	if strings.Contains(typeName, ".") {
		// Try direct lookup first
		if class, exists := m.registry.Lookup(typeName); exists {
			// Found with exact key
			goName := class.Name
			var imports []string
			if class.Namespace != "" {
				if importPath, hasMapping := m.namespaceMappings[class.Namespace]; hasMapping {
					packageName := m.extractPackageName(importPath)
					goName = packageName + "." + class.Name
					imports = []string{importPath}
				}
			}
			if isReferenceClass(class) {
				goName = "*" + goName
			}
			return goName, imports, nil
		}
	}

	// If we have a current class context, check for nested types first
	// E.g., if we're in "HexLocation" and see "Direction", check for "HexLocation_Direction"
	if currentClass != "" {
		nestedTypeName := currentClass + "_" + typeName
		if class, err := m.registry.LookupByNameWithMappings(nestedTypeName, currentNamespace, m.namespaceMappings); err == nil {
			// Found as nested type!
			goName := class.Name
			var imports []string
			if class.Namespace != "" {
				if importPath, hasMapping := m.namespaceMappings[class.Namespace]; hasMapping {
					packageName := m.getPackageNameOrAlias(importPath)
					goName = packageName + "." + class.Name
					imports = []string{importPath}
				}
			}
			if isReferenceClass(class) {
				goName = "*" + goName
			}
			return goName, imports, nil
		}
	}

	// Lookup type in registry using name-based search with namespace mapping priority
	class, err := m.registry.LookupByNameWithMappings(typeName, currentNamespace, m.namespaceMappings)
	if err != nil {
		return "", nil, fmt.Errorf("type '%s' not found: %w", typeName, err)
	}

	// If this is an interface with no serializable members, return a sentinel
	// error so the caller can skip this field/property without failing the whole type.
	if class.IsInterface && !class.HasSerializableMembers() {
		return "", nil, ErrEmptyInterface
	}

	// Check if type's namespace has a mapping
	goName := class.Name
	var goImports []string
	if class.Namespace != "" {
		if importPath, hasMapping := m.namespaceMappings[class.Namespace]; hasMapping {
			packageName := m.getPackageNameOrAlias(importPath)
			goName = packageName + "." + class.Name
			goImports = []string{importPath}
		}
	}
	if isReferenceClass(class) {
		goName = "*" + goName
	}
	return goName, goImports, nil
}

// getPackageNameOrAlias returns the alias if defined, otherwise extracts package name from import path
func (m *Mapper) getPackageNameOrAlias(importPath string) string {
	if alias, hasAlias := m.importAliases[importPath]; hasAlias {
		return alias
	}
	return m.extractPackageName(importPath)
}

// GetAlias returns the alias for the given import path, or empty string if no alias is defined
func (m *Mapper) GetAlias(importPath string) string {
	return m.importAliases[importPath]
}

// isEnumType checks if a type name refers to an enum type in the registry
func (m *Mapper) isEnumType(typeName string, currentNamespace string, currentClass string) bool {
	typeName = strings.TrimSpace(typeName)

	// Check if it's a primitive type - primitives are not enums
	if _, ok := primitiveTypeMap[typeName]; ok {
		return false
	}

	// Check if it's a generic type parameter - not an enum
	if m.isGenericTypeParameter(typeName) {
		return false
	}

	// If we have a current class context, check for nested types first
	if currentClass != "" {
		nestedTypeName := currentClass + "_" + typeName
		if class, err := m.registry.LookupByNameWithMappings(nestedTypeName, currentNamespace, m.namespaceMappings); err == nil {
			return class.IsEnum
		}
	}

	// Try to lookup the type in the registry
	class, err := m.registry.LookupByNameWithMappings(typeName, currentNamespace, m.namespaceMappings)
	if err != nil {
		return false
	}

	return class.IsEnum
}

// isGenericTypeParameter checks if a type name looks like a generic parameter
func (m *Mapper) isGenericTypeParameter(typeName string) bool {
	// Only single uppercase letters are generic parameters: T, K, V, etc.
	if len(typeName) == 1 && typeName[0] >= 'A' && typeName[0] <= 'Z' {
		return true
	}
	// Common .NET generic parameter names (but be conservative)
	switch typeName {
	case "TKey", "TValue", "TResult", "TSource", "TElement":
		return true
	}
	return false
}

// extractPackageName extracts the package name from an import path
// E.g., "github.com/user/repo/db_model" -> "db_model"
// E.g., "github.com/arisu-archive/arona-flatbuffers" -> "flatbuffer"
func (m *Mapper) extractPackageName(importPath string) string {
	parts := strings.Split(importPath, "/")
	packageName := parts[len(parts)-1]

	// Handle hyphens - use last segment after hyphen as package name
	// E.g., "arona-flatbuffer" -> "flatbuffer"
	if strings.Contains(packageName, "-") {
		hyphenParts := strings.Split(packageName, "-")
		packageName = hyphenParts[len(hyphenParts)-1]
	}

	return packageName
}

// primitiveTypeMap maps C# primitive types to Go types
var primitiveTypeMap = map[string]string{
	"int":             "int32",
	"long":            "int64",
	"short":           "int16",
	"byte":            "byte",
	"sbyte":           "int8",
	"uint":            "uint32",
	"ulong":           "uint64",
	"ushort":          "uint16",
	"float":           "float32",
	"double":          "float64",
	"decimal":         "float64", // Approximate
	"bool":            "bool",
	"string":          "string",
	"char":            "rune",
	"object":          "any",
	"void":            "", // OmittedI
	"DateTime":        "MxTime",
	"System.DateTime": "MxTime", // Fully qualified
	"TimeSpan":        "time.Duration",
	"System.TimeSpan": "time.Duration", // Fully qualified
	// Unity Engine math types - map to proper structs
	"UnityEngine.Vector2":    "Vector2",
	"UnityEngine.Vector3":    "Vector3",
	"UnityEngine.Vector4":    "Vector4",
	"UnityEngine.Quaternion": "Quaternion",
	"UnityEngine.Color":      "Color",
	// Unity types without namespace (commonly used in C# files)
	"Vector2":    "Vector2",
	"Vector3":    "Vector3",
	"Vector4":    "Vector4",
	"Quaternion": "Quaternion",
	"Color":      "Color",
}
