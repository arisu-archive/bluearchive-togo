package generator

import (
	"fmt"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

// KeyedCollectionGenerator handles generation for KeyedCollection types
type KeyedCollectionGenerator struct {
	mapper *types.Mapper
}

// NewKeyedCollectionGenerator creates a new KeyedCollection generator
func NewKeyedCollectionGenerator(mapper *types.Mapper) *KeyedCollectionGenerator {
	return &KeyedCollectionGenerator{mapper: mapper}
}

// CanHandle checks if this generator handles the given class
func (g *KeyedCollectionGenerator) CanHandle(class *types.ClassInfo) bool {
	for _, baseType := range class.BaseTypes {
		if strings.HasPrefix(baseType, "KeyedCollection<") {
			return true
		}
	}
	return false
}

// Generate produces the KeyedCollection type definition
func (g *KeyedCollectionGenerator) Generate(class *types.ClassInfo) (*GeneratedCode, error) {
	var builder strings.Builder
	allImports := make(map[string]bool)

	// Find the KeyedCollection base type
	var keyedCollectionType string
	for _, baseType := range class.BaseTypes {
		if strings.HasPrefix(baseType, "KeyedCollection<") {
			keyedCollectionType = baseType
			break
		}
	}

	if keyedCollectionType == "" {
		return nil, fmt.Errorf("no KeyedCollection base type found")
	}

	// Map the KeyedCollection<TKey, TValue> to get map type
	mapType, mapImports, err := g.mapper.MapTypeWithContext(keyedCollectionType, class.Namespace, class.Name)
	if err != nil {
		return nil, fmt.Errorf("failed to map KeyedCollection base type: %w", err)
	}
	for _, imp := range mapImports {
		allImports[imp] = true
	}

	// Parse the KeyedCollection<TKey, TValue> to extract TValue
	// mapType will be like "[]RaidMemberDescription"
	// We need to extract "RaidMemberDescription"
	valueType := ""
	const slicePrefix = "[]"
	if strings.HasPrefix(mapType, slicePrefix) && len(mapType) > len(slicePrefix) {
		valueType = mapType[len(slicePrefix):]
	}
	if valueType == "" {
		return nil, fmt.Errorf("failed to extract value type from KeyedCollection: %s (mapType: %s)", keyedCollectionType, mapType)
	}

	// Generate the Item struct (if there are properties)
	itemStructName := class.Name + "Item"
	hasMembers := hasPublicMembers(class)

	if hasMembers {
		// Generate Item struct
		builder.WriteString(fmt.Sprintf("type %s struct {\n", itemStructName))
		// Strip pointer prefix for embedding — Go struct embedding uses value types.
		embeddedType := strings.TrimPrefix(valueType, "*")
		builder.WriteString(fmt.Sprintf("\t%s\n", embeddedType))

		// Add properties as fields
		err := iteratePublicProperties(class, func(prop types.PropertyInfo) error {
			goType, propImports, err := g.mapper.MapTypeWithContext(prop.Type, class.Namespace, class.Name)
			if err != nil {
				return fmt.Errorf("in class '%s' (namespace: %s), property '%s' has type '%s': %w",
					class.Name, class.Namespace, prop.Name, prop.Type, err)
			}
			for _, imp := range propImports {
				allImports[imp] = true
			}

			propName := toExportedName(prop.Name)
			builder.WriteString(fmt.Sprintf("\t%s %s\n", propName, goType))
			return nil
		})
		if err != nil {
			return nil, err
		}

		// Add fields
		err = iteratePublicFields(class, func(field types.FieldInfo) error {
			goType, fieldImports, err := g.mapper.MapTypeWithContext(field.Type, class.Namespace, class.Name)
			if err != nil {
				return fmt.Errorf("in class '%s' (namespace: %s), field '%s' has type '%s': %w",
					class.Name, class.Namespace, field.Name, field.Type, err)
			}
			for _, imp := range fieldImports {
				allImports[imp] = true
			}

			fieldName := toExportedName(field.Name)
			builder.WriteString(fmt.Sprintf("\t%s %s\n", fieldName, goType))
			return nil
		})
		if err != nil {
			return nil, err
		}

		builder.WriteString("}\n\n")

		// Preserve element nullability on the synthesized item slice.
		itemType := itemStructName
		if strings.HasPrefix(valueType, "*") {
			itemType = "*" + itemStructName
		}
		collectionMapType := strings.Replace(mapType, valueType, itemType, 1)
		builder.WriteString(fmt.Sprintf("type %s %s\n", class.Name, collectionMapType))
	} else {
		// No properties - just make it a type alias to the map
		builder.WriteString(fmt.Sprintf("type %s %s\n", class.Name, mapType))
	}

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
