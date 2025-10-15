package generator

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

// Generator handles Go code generation from ClassInfo
type Generator struct {
	mapper      *types.Mapper
	packageName string
}

// NewGenerator creates a new code generator
func NewGenerator(mapper *types.Mapper, packageName string) *Generator {
	return &Generator{
		mapper:      mapper,
		packageName: packageName,
	}
}

// GenerateStruct generates Go struct code for a ClassInfo
func (g *Generator) GenerateStruct(class *types.ClassInfo) (code string, imports []string, err error) {
	var builder strings.Builder
	allImports := make(map[string]bool)

	// Generate struct declaration
	builder.WriteString(fmt.Sprintf("type %s struct {\n", class.Name))

	// Add embedded base types (inheritance)
	for _, baseType := range class.BaseTypes {
		goType, baseImports, err := g.mapper.MapTypeWithContext(baseType, class.Namespace, class.Name)
		if err != nil {
			return "", nil, fmt.Errorf("in class '%s' (namespace: %s), failed to map base type '%s': %w",
				class.Name, class.Namespace, baseType, err)
		}
		for _, imp := range baseImports {
			allImports[imp] = true
		}
		builder.WriteString(fmt.Sprintf("\t%s\n", goType))
	}

	// Add fields
	for _, field := range class.Fields {
		// Skip private fields, compiler-generated backing fields, static fields, and events
		if !g.isPublicMember(field.Modifiers) || g.isStatic(field.Modifiers) || g.isEvent(field.Modifiers) {
			continue
		}

		goType, fieldImports, err := g.mapper.MapTypeWithContext(field.Type, class.Namespace, class.Name)
		if err != nil {
			return "", nil, fmt.Errorf("in class '%s' (namespace: %s), field '%s' has type '%s': %w",
				class.Name, class.Namespace, field.Name, field.Type, err)
		}
		for _, imp := range fieldImports {
			allImports[imp] = true
		}

		// Convert field name to exported Go name
		fieldName := g.toExportedName(field.Name)
		builder.WriteString(fmt.Sprintf("\t%s %s\n", fieldName, goType))
	}

	// Add properties as fields
	for _, prop := range class.Properties {
		// Skip private properties, properties without public getters, static properties, and events
		if !g.isPublicMember(prop.Modifiers) || !prop.HasGetter || g.isStatic(prop.Modifiers) || g.isEvent(prop.Modifiers) {
			continue
		}

		goType, propImports, err := g.mapper.MapTypeWithContext(prop.Type, class.Namespace, class.Name)
		if err != nil {
			return "", nil, fmt.Errorf("in class '%s' (namespace: %s), property '%s' has type '%s': %w",
				class.Name, class.Namespace, prop.Name, prop.Type, err)
		}
		for _, imp := range propImports {
			allImports[imp] = true
		}

		// Convert property name to exported Go name
		propName := g.toExportedName(prop.Name)
		builder.WriteString(fmt.Sprintf("\t%s %s\n", propName, goType))
	}

	builder.WriteString("}\n")

	// Convert imports map to slice
	importsList := make([]string, 0, len(allImports))
	for imp := range allImports {
		importsList = append(importsList, imp)
	}

	return builder.String(), importsList, nil
}

// GenerateMethods generates method stubs for a class
// NOTE: Methods are NOT converted - only struct definitions
func (g *Generator) GenerateMethods(class *types.ClassInfo) (code string, imports []string, err error) {
	// DO NOT convert methods - return empty
	return "", nil, nil
}

// GenerateFile generates a complete Go file with package, imports, and struct
func (g *Generator) GenerateFile(class *types.ClassInfo) (string, error) {
	var builder strings.Builder
	allImports := make(map[string]bool)

	// Generate package declaration
	builder.WriteString(fmt.Sprintf("package %s\n\n", g.packageName))

	// Handle enums specially - generate type alias to int32
	if class.IsEnum {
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

		return builder.String(), nil
	}

	// Generate struct
	structCode, structImports, err := g.GenerateStruct(class)
	if err != nil {
		return "", err
	}
	for _, imp := range structImports {
		allImports[imp] = true
	}

	// Generate methods
	methodsCode, methodImports, err := g.GenerateMethods(class)
	if err != nil {
		return "", err
	}
	for _, imp := range methodImports {
		allImports[imp] = true
	}

	// Add imports section if needed
	if len(allImports) > 0 {
		builder.WriteString("import (\n")
		for imp := range allImports {
			// Check if this import has an alias
			if alias := g.mapper.GetAlias(imp); alias != "" {
				builder.WriteString(fmt.Sprintf("\t%s %q\n", alias, imp))
			} else {
				builder.WriteString(fmt.Sprintf("\t%q\n", imp))
			}
		}
		builder.WriteString(")\n\n")
	}

	// Add struct code
	builder.WriteString(structCode)

	// Add methods code
	if methodsCode != "" {
		builder.WriteString(methodsCode)
	}

	return builder.String(), nil
}

// toExportedName converts a C# name to an exported Go name
func (g *Generator) toExportedName(name string) string {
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

// isStatic checks if a method is static
func (g *Generator) isStatic(modifiers []string) bool {
	for _, mod := range modifiers {
		if strings.ToLower(mod) == "static" {
			return true
		}
	}
	return false
}

// isPublicMember checks if a field or property is public
func (g *Generator) isPublicMember(modifiers []string) bool {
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
func (g *Generator) isEvent(modifiers []string) bool {
	for _, mod := range modifiers {
		if strings.ToLower(mod) == "event" {
			return true
		}
	}
	return false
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
