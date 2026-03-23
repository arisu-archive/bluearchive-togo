package generator

import (
	"errors"
	"fmt"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

// StructGenerator handles generation for regular struct types
type StructGenerator struct {
	mapper    *types.Mapper
	omitEmpty bool
	omitZero  bool
}

// NewStructGenerator creates a new struct generator
func NewStructGenerator(mapper *types.Mapper, omitEmpty, omitZero bool) *StructGenerator {
	return &StructGenerator{
		mapper:    mapper,
		omitEmpty: omitEmpty,
		omitZero:  omitZero,
	}
}

// CanHandle checks if this generator handles the given class
func (g *StructGenerator) CanHandle(class *types.ClassInfo) bool {
	// Handle regular structs (not enums, not special base types)
	if class.IsEnum {
		return false
	}

	// Check for special base types that need custom handling
	for _, baseType := range class.BaseTypes {
		if strings.HasPrefix(baseType, "KeyedCollection<") {
			return false
		}
		// Skip Collection<T> and similar - handled by CollectionGenerator
		if isCollectionBaseType(baseType) {
			return false
		}
	}

	return true
}

// Generate produces the struct type definition
func (g *StructGenerator) Generate(class *types.ClassInfo) (*GeneratedCode, error) {
	var builder strings.Builder
	allImports := make(map[string]bool)

	// If this type has no serializable members, do not generate a type.
	// Returning an empty code block is intentional: empty types shouldn't
	// produce any Go output.
	if !hasPublicMembers(class) && len(class.BaseTypes) == 0 {
		return &GeneratedCode{Code: "", Imports: nil}, nil
	}

	// Generate struct declaration
	builder.WriteString(fmt.Sprintf("type %s struct {\n", class.Name))

	// Add embedded base types (inheritance)
	for _, baseType := range class.BaseTypes {
		goType, baseImports, err := g.mapper.MapTypeWithContext(baseType, class.Namespace, class.Name)
		if err != nil {
			continue
		}

		// If this base type is an interface with no serializable members, skip embedding it.
		// Embedding an empty interface produces a useless anonymous field in Go.
		if reg := g.mapper.Registry(); reg != nil {
			// Use the same mapping rules as the type mapper.
			if baseClass, err := reg.LookupByNameWithMappings(baseType, class.Namespace, g.mapper.NamespaceMappings()); err == nil {
				if baseClass.IsInterface && !hasPublicMembers(baseClass) {
					continue
				}
			}
		}

		// Skip map/slice base types - Go doesn't support embedding them
		if shouldSkipBaseType(goType) {
			continue
		}

		for _, imp := range baseImports {
			allImports[imp] = true
		}
		builder.WriteString(fmt.Sprintf("\t%s\n", goType))
	}

	// Add fields
	err := iteratePublicFields(class, func(field types.FieldInfo) error {
		goType, fieldImports, err := g.mapper.MapTypeWithContext(field.Type, class.Namespace, class.Name)
		if err != nil {
			// Skip fields that reference empty interfaces (they have no serializable data).
			if errors.Is(err, types.ErrEmptyInterface) {
				return nil
			}
			return fmt.Errorf("in class '%s' (namespace: %s), field '%s' has type '%s': %w",
				class.Name, class.Namespace, field.Name, field.Type, err)
		}

		// Skip fields typed as abstract classes (no polymorphic deserialization in Go).
		if isAbstractType(field.Type, g.mapper.Registry(), class.Namespace, g.mapper.NamespaceMappings()) {
			return nil
		}
		for _, imp := range fieldImports {
			allImports[imp] = true
		}

		// If the field has [JsonConverter(typeof(StringEnumConverter))], the wire
		// format is a string, so override the Go type to string.
		if hasTag(field.Tags, "StringEnumConverter") {
			goType = "string"
		}

		// In C# all class-type fields are inherently nullable (reference types).
		// Represent them as pointers in Go so nil can express null.
		if isCSReferenceClassType(field.Type, g.mapper.Registry(), class.Namespace, g.mapper.NamespaceMappings()) {
			goType = "*" + goType
		}

		isJsonPropertyPrivate := !isPublicMember(field.Modifiers) && hasTag(field.Tags, "JsonProperty")
		fieldName := toExportedName(field.Name)
		jsonName := ""
		if isJsonPropertyPrivate {
			// Non-public but explicitly serialized: must still be exported in Go for encoding/json.
			// Keep PascalCase field name but force json name to lowerCamel.
			jsonName = toLowerCamelName(field.Name)
		}
		applyOmit := shouldApplyOmitTags(field.Type, g.mapper.Registry(), class.Namespace, g.mapper.NamespaceMappings())
		jsonTag := g.buildJSONTag(jsonName, applyOmit)
		builder.WriteString(fmt.Sprintf("\t%s %s%s\n", fieldName, goType, jsonTag))
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Add properties as fields
	err = iteratePublicProperties(class, func(prop types.PropertyInfo) error {
		goType, propImports, err := g.mapper.MapTypeWithContext(prop.Type, class.Namespace, class.Name)
		if err != nil {
			// Skip properties that reference empty interfaces.
			if errors.Is(err, types.ErrEmptyInterface) {
				return nil
			}
			return fmt.Errorf("in class '%s' (namespace: %s), property '%s' has type '%s': %w",
				class.Name, class.Namespace, prop.Name, prop.Type, err)
		}

		// Skip properties typed as abstract classes (no polymorphic deserialization in Go).
		if isAbstractType(prop.Type, g.mapper.Registry(), class.Namespace, g.mapper.NamespaceMappings()) {
			return nil
		}
		for _, imp := range propImports {
			allImports[imp] = true
		}

		// If the property has [JsonConverter(typeof(StringEnumConverter))], the
		// wire format is a string, so override the Go type to string.
		if hasTag(prop.Tags, "StringEnumConverter") {
			goType = "string"
		}

		// In C# all class-type properties are inherently nullable (reference types).
		// Represent them as pointers in Go so nil can express null.
		if isCSReferenceClassType(prop.Type, g.mapper.Registry(), class.Namespace, g.mapper.NamespaceMappings()) {
			goType = "*" + goType
		}

		isJsonPropertyPrivate := !isPublicMember(prop.Modifiers) && hasTag(prop.Tags, "JsonProperty")
		propName := toExportedName(prop.Name)
		jsonName := ""
		if isJsonPropertyPrivate {
			// Same as fields: exported in Go, explicit lowerCamel json name.
			jsonName = toLowerCamelName(prop.Name)
		}
		applyOmit := shouldApplyOmitTags(prop.Type, g.mapper.Registry(), class.Namespace, g.mapper.NamespaceMappings())
		jsonTag := g.buildJSONTag(jsonName, applyOmit)
		builder.WriteString(fmt.Sprintf("\t%s %s%s\n", propName, goType, jsonTag))
		return nil
	})
	if err != nil {
		return nil, err
	}

	builder.WriteString("}\n")

	// Convert imports map to slice
	importsList := make([]string, 0, len(allImports))
	for imp := range allImports {
		importsList = append(importsList, imp)
	}

	return &GeneratedCode{
		Code:    builder.String(),
		Imports: importsList,
	}, nil
}

// buildJSONTag generates a JSON struct tag. If jsonName is empty, it will emit
// `json:",omitempty"` style tags (no explicit name). If jsonName is non-empty,
// it will emit `json:"name,omitempty"`. The applyOmit parameter controls whether
// omitempty/omitzero flags are included; when false, only the explicit name (if any)
// is emitted. This prevents non-nullable reference types from being omitted.
func (g *StructGenerator) buildJSONTag(jsonName string, applyOmit bool) string {
	if jsonName == "" && (!applyOmit || (!g.omitEmpty && !g.omitZero)) {
		return "" // No JSON tags needed
	}

	var flags []string
	if applyOmit && g.omitEmpty {
		flags = append(flags, "omitempty")
	}
	if applyOmit && g.omitZero {
		flags = append(flags, "omitzero")
	}

	if jsonName == "" {
		// No explicit name; preserve Go field name behavior.
		return fmt.Sprintf(" `json:\",%s\"`", strings.Join(flags, ","))
	}
	if len(flags) == 0 {
		return fmt.Sprintf(" `json:\"%s\"`", jsonName)
	}
	return fmt.Sprintf(" `json:\"%s,%s\"`", jsonName, strings.Join(flags, ","))
}
