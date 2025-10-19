package generator

import (
	"fmt"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

// StructGenerator handles generation for regular struct types
type StructGenerator struct {
	mapper *types.Mapper
}

// NewStructGenerator creates a new struct generator
func NewStructGenerator(mapper *types.Mapper) *StructGenerator {
	return &StructGenerator{mapper: mapper}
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

		// Convert field name to exported Go name
		fieldName := toExportedName(field.Name)
		builder.WriteString(fmt.Sprintf("\t%s %s\n", fieldName, goType))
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

		// Convert property name to exported Go name
		propName := toExportedName(prop.Name)
		builder.WriteString(fmt.Sprintf("\t%s %s\n", propName, goType))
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
