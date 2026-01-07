package generator

import (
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
	}

	return true
}

// Generate produces the struct type definition
func (g *StructGenerator) Generate(class *types.ClassInfo) (*GeneratedCode, error) {
	var builder strings.Builder
	allImports := make(map[string]bool)

	// Generate struct declaration
	builder.WriteString(fmt.Sprintf("type %s struct {\n", class.Name))

	// Add embedded base types (inheritance)
	for _, baseType := range class.BaseTypes {
		goType, baseImports, err := g.mapper.MapTypeWithContext(baseType, class.Namespace, class.Name)
		if err != nil {
			continue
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
			return fmt.Errorf("in class '%s' (namespace: %s), field '%s' has type '%s': %w",
				class.Name, class.Namespace, field.Name, field.Type, err)
		}
		for _, imp := range fieldImports {
			allImports[imp] = true
		}

		isJsonPropertyPrivate := !isPublicMember(field.Modifiers) && hasTag(field.Tags, "JsonProperty")
		fieldName := toExportedName(field.Name)
		jsonName := ""
		if isJsonPropertyPrivate {
			// Non-public but explicitly serialized: must still be exported in Go for encoding/json.
			// Keep PascalCase field name but force json name to lowerCamel.
			jsonName = toLowerCamelName(field.Name)
		}
		jsonTag := g.buildJSONTag(jsonName)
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
			return fmt.Errorf("in class '%s' (namespace: %s), property '%s' has type '%s': %w",
				class.Name, class.Namespace, prop.Name, prop.Type, err)
		}
		for _, imp := range propImports {
			allImports[imp] = true
		}

		isJsonPropertyPrivate := !isPublicMember(prop.Modifiers) && hasTag(prop.Tags, "JsonProperty")
		propName := toExportedName(prop.Name)
		jsonName := ""
		if isJsonPropertyPrivate {
			// Same as fields: exported in Go, explicit lowerCamel json name.
			jsonName = toLowerCamelName(prop.Name)
		}
		jsonTag := g.buildJSONTag(jsonName)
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
// it will emit `json:"name,omitempty"`.
func (g *StructGenerator) buildJSONTag(jsonName string) string {
	if jsonName == "" && !g.omitEmpty && !g.omitZero {
		return "" // No JSON tags needed
	}

	var flags []string
	if g.omitEmpty {
		flags = append(flags, "omitempty")
	}
	if g.omitZero {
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
