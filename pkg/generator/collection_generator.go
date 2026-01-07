package generator

import (
	"fmt"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

// collectionBaseTypes lists concrete collection base types that should generate slice type aliases
var collectionBaseTypes = []string{
	"Collection<",
	"ObservableCollection<",
	"ReadOnlyCollection<",
	"ReadOnlyObservableCollection<",
}

// CollectionGenerator handles generation for Collection<T> and similar types
type CollectionGenerator struct {
	mapper *types.Mapper
}

// NewCollectionGenerator creates a new Collection generator
func NewCollectionGenerator(mapper *types.Mapper) *CollectionGenerator {
	return &CollectionGenerator{mapper: mapper}
}

// CanHandle checks if this generator handles the given class
func (g *CollectionGenerator) CanHandle(class *types.ClassInfo) bool {
	for _, baseType := range class.BaseTypes {
		if isCollectionBaseType(baseType) {
			return true
		}
	}
	return false
}

// isCollectionBaseType checks if a base type is a supported collection type
func isCollectionBaseType(baseType string) bool {
	for _, prefix := range collectionBaseTypes {
		if strings.HasPrefix(baseType, prefix) {
			return true
		}
	}
	return false
}

// Generate produces the Collection type definition as a slice type alias
func (g *CollectionGenerator) Generate(class *types.ClassInfo) (*GeneratedCode, error) {
	var builder strings.Builder
	allImports := make(map[string]bool)

	// Find the Collection base type
	var collectionType string
	for _, baseType := range class.BaseTypes {
		if isCollectionBaseType(baseType) {
			collectionType = baseType
			break
		}
	}

	if collectionType == "" {
		return nil, fmt.Errorf("no Collection base type found")
	}

	// Map the Collection<T> to get slice type
	sliceType, sliceImports, err := g.mapper.MapTypeWithContext(collectionType, class.Namespace, class.Name)
	if err != nil {
		return nil, fmt.Errorf("failed to map Collection base type: %w", err)
	}
	for _, imp := range sliceImports {
		allImports[imp] = true
	}

	// Check if class has additional public members beyond the base collection
	hasMembers := hasPublicMembers(class)

	if hasMembers {
		// Has additional members - generate a struct with embedded slice behavior
		// This is more complex; for now, we'll generate a struct with the elements
		// and the additional fields
		elemType := ""
		const slicePrefix = "[]"
		if strings.HasPrefix(sliceType, slicePrefix) && len(sliceType) > len(slicePrefix) {
			elemType = sliceType[len(slicePrefix):]
		}

		builder.WriteString(fmt.Sprintf("type %s struct {\n", class.Name))
		builder.WriteString(fmt.Sprintf("\tItems %s `json:\"-\"`\n", sliceType))

		// Add properties as fields
		err := iteratePublicProperties(class, func(prop types.PropertyInfo) error {
			goType, propImports, err := g.mapper.MapTypeWithContext(prop.Type, class.Namespace, class.Name)
			if err != nil {
				return err
			}
			for _, imp := range propImports {
				allImports[imp] = true
			}
			propName := toExportedName(prop.Name)
			builder.WriteString(fmt.Sprintf("\t%s %s `json:\"%s,omitempty\"`\n", propName, goType, prop.Name))
			return nil
		})
		if err != nil {
			return nil, err
		}

		// Add fields
		err = iteratePublicFields(class, func(field types.FieldInfo) error {
			goType, fieldImports, err := g.mapper.MapTypeWithContext(field.Type, class.Namespace, class.Name)
			if err != nil {
				return err
			}
			for _, imp := range fieldImports {
				allImports[imp] = true
			}
			fieldName := toExportedName(field.Name)
			builder.WriteString(fmt.Sprintf("\t%s %s `json:\"%s,omitempty\"`\n", fieldName, goType, field.Name))
			return nil
		})
		if err != nil {
			return nil, err
		}

		builder.WriteString("}\n")

		// Add note about JSON marshaling behavior
		_ = elemType // might be used for custom marshaler in future
	} else {
		// No additional members - generate a simple type alias
		builder.WriteString(fmt.Sprintf("type %s = %s\n", class.Name, sliceType))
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
