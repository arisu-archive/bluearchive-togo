package generator

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

// EnumGenerator handles generation for enum types
type EnumGenerator struct {
	mapper *types.Mapper
}

// NewEnumGenerator creates a new enum generator
func NewEnumGenerator(mapper *types.Mapper) *EnumGenerator {
	return &EnumGenerator{mapper: mapper}
}

// CanHandle checks if this generator handles the given class
func (g *EnumGenerator) CanHandle(class *types.ClassInfo) bool {
	return class.IsEnum
}

// Generate produces the enum type definition. String-typed enums (those marked
// with [JsonConverter(typeof(StringEnumConverter))]) are handled upstream by the
// jsonconv handler dispatch in Generator.GenerateFile, so this generator only
// emits the default numeric form.
func (g *EnumGenerator) Generate(class *types.ClassInfo) (*GeneratedCode, error) {
	return g.generateIntEnum(class)
}

// generateIntEnum produces the default numeric enum type definition.
func (g *EnumGenerator) generateIntEnum(class *types.ClassInfo) (*GeneratedCode, error) {
	var builder strings.Builder

	// Check if enum has explicit base type
	baseType := "int32" // Default
	if len(class.BaseTypes) > 0 {
		// Parse base type (e.g., "byte" -> uint8)
		switch class.BaseTypes[0] {
		case "byte":
			baseType = "byte"
		case "short":
			baseType = "int16"
		case "int":
			baseType = "int32"
		case "long":
			baseType = "int64"
		}
	}

	// Generate type alias
	builder.WriteString(fmt.Sprintf("type %s %s\n", class.Name, baseType))

	// Generate enum constants
	if len(class.EnumValues) > 0 {
		builder.WriteString("\nconst (\n")

		// Track the next auto-incremented value
		nextValue := 0

		for _, enumVal := range class.EnumValues {
			var constValue string

			if enumVal.Value != "" {
				// Explicit value provided
				constValue = enumVal.Value
				// Try to parse it for auto-increment tracking
				if val, err := strconv.Atoi(enumVal.Value); err == nil {
					nextValue = val + 1
				}
			} else {
				// Auto-increment value
				constValue = fmt.Sprintf("%d", nextValue)
				nextValue++
			}

			builder.WriteString(fmt.Sprintf("\t%s_%s %s = %s\n",
				class.Name, enumVal.Name, class.Name, constValue))
		}

		builder.WriteString(")\n")
	}

	return &GeneratedCode{
		Code:    builder.String(),
		Imports: nil, // Enums don't require imports
	}, nil
}
