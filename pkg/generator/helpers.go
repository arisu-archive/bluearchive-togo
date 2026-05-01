package generator

import (
	"strings"
	"unicode"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

// toExportedName converts a C# name to an exported Go name
func toExportedName(name string) string {
	if name == "" {
		return name
	}

	// Check if already exported
	if unicode.IsUpper(rune(name[0])) {
		return name
	}

	// Capitalize first letter
	runes := []rune(name)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

// toLowerCamelName converts a name to lowerCamelCase.
// Used for members that are serialized via JsonProperty but not public in C#,
// to better match typical JSON naming conventions and avoid exporting internal fields.
func toLowerCamelName(name string) string {
	if name == "" {
		return name
	}

	runes := []rune(name)
	runes[0] = unicode.ToLower(runes[0])
	return string(runes)
}

// isStatic checks if a method is static
func isStatic(modifiers []string) bool {
	for _, mod := range modifiers {
		if strings.ToLower(mod) == "static" {
			return true
		}
	}
	return false
}

// isPublicMember checks if a field or property is public
func isPublicMember(modifiers []string) bool {
	// If no modifiers specified, it's considered internal/private in C#
	if len(modifiers) == 0 {
		return false
	}

	// Check for public modifier
	for _, mod := range modifiers {
		modLower := strings.ToLower(mod)
		if modLower == "public" {
			return true
		}
		// Explicit private, protected, or internal means not public
		if modLower == "private" || modLower == "protected" || modLower == "internal" {
			return false
		}
	}

	// Default: if no visibility modifier found, assume it's not public
	return false
}

// isEvent checks if a field or property is an event
func isEvent(modifiers []string) bool {
	for _, mod := range modifiers {
		if strings.ToLower(mod) == "event" {
			return true
		}
	}
	return false
}

func hasTag(tags []string, want string) bool {
	for _, t := range tags {
		if strings.EqualFold(t, want) {
			return true
		}
	}
	return false
}

// includeMember returns true if the member should be generated into the Go struct.
// Default behavior is public-only, but private members annotated with [JsonProperty]
// are treated as serializable and should be included.
func includeMember(modifiers []string, tags []string) bool {
	return isPublicMember(modifiers) || hasTag(tags, "JsonProperty")
}

// shouldSkipBaseType determines if a base type should be skipped in struct embedding
func shouldSkipBaseType(goType string) bool {
	// Skip map/slice base types - Go doesn't support embedding them
	return strings.HasPrefix(goType, "map[") || strings.HasPrefix(goType, "[]")
}

// iteratePublicFields iterates over public fields in a class
func iteratePublicFields(class *types.ClassInfo, fn func(field types.FieldInfo) error) error {
	for _, field := range class.Fields {
		// Skip non-serializable fields, static fields, and events
		if !includeMember(field.Modifiers, field.Tags) || isStatic(field.Modifiers) || isEvent(field.Modifiers) {
			continue
		}
		if err := fn(field); err != nil {
			return err
		}
	}
	return nil
}

// iteratePublicProperties iterates over public properties in a class
func iteratePublicProperties(class *types.ClassInfo, fn func(prop types.PropertyInfo) error) error {
	for _, prop := range class.Properties {
		// Skip non-serializable properties, properties without getters, static properties, and events
		if !includeMember(prop.Modifiers, prop.Tags) || !prop.HasGetter || isStatic(prop.Modifiers) || isEvent(prop.Modifiers) {
			continue
		}
		if err := fn(prop); err != nil {
			return err
		}
	}
	return nil
}

// hasPublicMembers checks if a class has any public fields or properties
func hasPublicMembers(class *types.ClassInfo) bool {
	// Use a sentinel error to break early
	sentinel := errStopIteration{}

	// Check fields first
	err := iteratePublicFields(class, func(field types.FieldInfo) error {
		return sentinel
	})
	if err == sentinel {
		return true
	}

	// Check properties only if no fields found
	err = iteratePublicProperties(class, func(prop types.PropertyInfo) error {
		return sentinel
	})
	return err == sentinel
}

// errStopIteration is a sentinel error to stop iteration early
type errStopIteration struct{}

func (errStopIteration) Error() string { return "stop iteration" }

// isAbstractType checks if a C# type name resolves to an abstract class in the registry.
// Used to skip fields/properties typed as abstract classes, since Go cannot
// perform polymorphic deserialization.
func isAbstractType(csType string, registry *types.Registry, namespace string, namespaceMappings map[string]string) bool {
	if registry == nil {
		return false
	}
	class, err := registry.LookupByNameWithMappings(csType, namespace, namespaceMappings)
	if err != nil {
		return false
	}
	return class.IsAbstract
}

// DerivePackageName derives a Go package name from a C# namespace or directory name
func DerivePackageName(namespace string, outputDir string) string {
	if namespace != "" {
		// Use last segment of namespace
		parts := strings.Split(namespace, ".")
		packageName := strings.ToLower(parts[len(parts)-1])
		return sanitizePackageName(packageName)
	}

	// Use output directory name
	parts := strings.Split(strings.ReplaceAll(outputDir, "\\", "/"), "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if parts[i] != "" && parts[i] != "." {
			return sanitizePackageName(strings.ToLower(parts[i]))
		}
	}

	return "main"
}

// csValueTypes contains C# primitive value types. These are safe to omit because
// a missing field deserializes to the type's default (0, false, etc.) in C#.
var csValueTypes = map[string]bool{
	"int": true, "long": true, "short": true, "byte": true, "sbyte": true,
	"uint": true, "ulong": true, "ushort": true,
	"float": true, "double": true, "decimal": true,
	"bool": true, "char": true,
	"DateTime": true, "System.DateTime": true,
	"TimeSpan": true, "System.TimeSpan": true,
}

// isCSNullableType returns true if the C# type is explicitly nullable (T? or Nullable<T>).
func isCSNullableType(csType string) bool {
	return strings.HasSuffix(csType, "?") || strings.HasPrefix(csType, "Nullable<")
}

// isCSValueType returns true if the C# type is a value type (primitives, enums).
// Value types are safe with omitempty/omitzero because missing → default value in C#.
func isCSValueType(csType string, registry *types.Registry, namespace string) bool {
	if csValueTypes[csType] {
		return true
	}
	// Check if it's an enum in the registry
	if registry != nil {
		if class, err := registry.LookupByNameWithMappings(csType, namespace, nil); err == nil {
			return class.IsEnum
		}
	}
	return false
}

// isCSStringLikeType returns true for C# reference types whose Go counterparts
// have a usable Go-zero value (`""` or `nil`) that we can omit on the wire.
// `string` and `object` (Go: `any`) qualify.
//
// Trade-off: in C#, the default for a `string` field is `null`, which Newtonsoft's
// DefaultValueHandling.Ignore would skip while still writing `""`. Go has no nil-string,
// so we conflate the two and omit `""` as well. This is the closest representable
// mapping; consumers that need to distinguish must use `string?` (mapped to `*string`).
func isCSStringLikeType(csType string) bool {
	return csType == "string" || csType == "object"
}

// isCSReferenceClassType checks if a C# type name resolves to a class (not enum,
// not interface, not abstract) in the registry. In C#, all class-type fields are
// inherently nullable (reference types), so they should be represented as pointers in Go.
func isCSReferenceClassType(csType string, registry *types.Registry, namespace string, namespaceMappings map[string]string) bool {
	if registry == nil {
		return false
	}
	// Already-nullable types are handled by the mapper's nullable logic.
	if isCSNullableType(csType) {
		return false
	}
	// Primitive / value types are not reference classes.
	if csValueTypes[csType] {
		return false
	}
	// Generics (List<T>, Dictionary<K,V>, …) and arrays are mapped separately.
	if strings.Contains(csType, "<") || strings.HasSuffix(csType, "[]") {
		return false
	}
	class, err := registry.LookupByNameWithMappings(csType, namespace, namespaceMappings)
	if err != nil {
		return false
	}
	return !class.IsEnum && !class.IsInterface && !class.IsAbstract && !class.IsCollectionSubclass()
}

// shouldApplyOmitTags decides whether omitempty/omitzero tags should be applied.
// Returns true for nullable types, value types, reference class types, and
// string-like reference types (string, object). Returns false for non-nullable
// collection/array reference types because Go nil collections marshal as `null`
// while C# would write `[]`/`{}`; omitting them changes wire shape.
func shouldApplyOmitTags(csType string, registry *types.Registry, namespace string, namespaceMappings map[string]string) bool {
	return isCSNullableType(csType) ||
		isCSValueType(csType, registry, namespace) ||
		isCSStringLikeType(csType) ||
		isCSReferenceClassType(csType, registry, namespace, namespaceMappings)
}

// sanitizePackageName ensures package name is valid
func sanitizePackageName(name string) string {
	// Remove invalid characters
	name = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, name)

	// Ensure it doesn't start with a digit
	if len(name) > 0 && unicode.IsDigit(rune(name[0])) {
		name = "pkg" + name
	}

	if name == "" {
		return "main"
	}

	return name
}
