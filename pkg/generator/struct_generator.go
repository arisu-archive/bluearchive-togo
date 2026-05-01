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
	var defaults []defaultedField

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

		// Strip pointer prefix — the mapper adds * for concrete classes,
		// but Go struct embedding should use value types, not pointers.
		goType = strings.TrimPrefix(goType, "*")

		// Skip map/slice base types - Go doesn't support embedding them
		if shouldSkipBaseType(goType) {
			continue
		}

		for _, imp := range baseImports {
			allImports[imp] = true
		}
		builder.WriteString(fmt.Sprintf("\t%s\n", goType))
	}

	emit := func(memberName, csType string, tags, modifiers []string, defaultValue *string) error {
		goType, memberImports, err := g.mapper.MapTypeWithContext(csType, class.Namespace, class.Name)
		if err != nil {
			if errors.Is(err, types.ErrEmptyInterface) {
				return nil
			}
			return fmt.Errorf("in class '%s' (namespace: %s), member '%s' has type '%s': %w",
				class.Name, class.Namespace, memberName, csType, err)
		}
		if isAbstractType(csType, g.mapper.Registry(), class.Namespace, g.mapper.NamespaceMappings()) {
			return nil
		}
		for _, imp := range memberImports {
			allImports[imp] = true
		}

		// [JsonConverter(typeof(StringEnumConverter))] field-level override:
		// wire format is the enum member's string name, so the Go field becomes string.
		if hasTag(tags, "StringEnumConverter") {
			goType = "string"
		}

		fieldName := toExportedName(memberName)
		jsonName := ""
		if !isPublicMember(modifiers) && hasTag(tags, "JsonProperty") {
			jsonName = toLowerCamelName(memberName)
		}

		// Synthesize DefaultValue from the 0-th enum member when the wire form
		// is a string-typed enum and no explicit DefaultValue exists. Covers:
		//   H1: [StringEnumConverter] field override (goType forced to "string")
		//   H6: enum declared with [JsonConverter(typeof(StringEnumConverter))]
		//       at the type level — the registry marks it IsStringEnum.
		// Without this, Go's "" never matches the enum's 0-th member name and
		// omitzero never fires for the field's natural default state.
		if defaultValue == nil {
			if synth := g.synthesizeStringEnumDefault(csType, tags); synth != nil {
				defaultValue = synth
			}
		}

		applyOmit := shouldApplyOmitTags(csType, g.mapper.Registry(), class.Namespace, g.mapper.NamespaceMappings())

		// DefaultValue path: per-field wrapper type with IsZero, force ,omitzero tag.
		// The wrapper carries the comparison; the existing omit-flag logic doesn't apply.
		if defaultValue != nil {
			lit, litImports, err := convertCSDefaultLiteralToGo(*defaultValue, csType, g.mapper, class.Namespace)
			if err != nil {
				return fmt.Errorf("in class '%s', member '%s': %w", class.Name, memberName, err)
			}
			for _, imp := range litImports {
				allImports[imp] = true
			}
			d := defaultedField{
				StructName: class.Name,
				FieldName:  fieldName,
				GoType:     goType,
				GoLiteral:  lit,
			}
			defaults = append(defaults, d)
			wrapper := wrapperTypeName(class.Name, fieldName)
			tag := buildExplicitJSONTag(jsonName, []string{"omitzero"})
			builder.WriteString(fmt.Sprintf("\t%s %s%s\n", fieldName, wrapper, tag))
			return nil
		}

		jsonTag := g.buildJSONTag(jsonName, applyOmit, goType)
		builder.WriteString(fmt.Sprintf("\t%s %s%s\n", fieldName, goType, jsonTag))
		return nil
	}

	if err := iteratePublicFields(class, func(field types.FieldInfo) error {
		return emit(field.Name, field.Type, field.Tags, field.Modifiers, field.DefaultValue)
	}); err != nil {
		return nil, err
	}
	if err := iteratePublicProperties(class, func(prop types.PropertyInfo) error {
		return emit(prop.Name, prop.Type, prop.Tags, prop.Modifiers, prop.DefaultValue)
	}); err != nil {
		return nil, err
	}

	builder.WriteString("}\n")

	// Wrapper types + UnmarshalJSON for any DefaultValue-bearing fields.
	for _, d := range defaults {
		builder.WriteString("\n")
		builder.WriteString(emitDefaultWrapper(d))
	}
	if len(defaults) > 0 {
		builder.WriteString("\n")
		builder.WriteString(emitUnmarshalJSON(class.Name, defaults))
		allImports["encoding/json"] = true
		allImports["fmt"] = true
	}

	importsList := make([]string, 0, len(allImports))
	for imp := range allImports {
		importsList = append(importsList, imp)
	}

	return &GeneratedCode{
		Code:    builder.String(),
		Imports: importsList,
	}, nil
}

// synthesizeStringEnumDefault returns a quoted string literal for the 0-th
// member of the enum referenced by csType (or by a [StringEnumConverter] tag
// applied at the field level), or nil if no synthesis applies.
func (g *StructGenerator) synthesizeStringEnumDefault(csType string, tags []string) *string {
	reg := g.mapper.Registry()
	if reg == nil {
		return nil
	}
	class, err := reg.LookupByNameWithMappings(csType, "", g.mapper.NamespaceMappings())
	if err != nil || class == nil || !class.IsEnum || len(class.EnumValues) == 0 {
		return nil
	}
	if !class.IsStringEnum && !hasTag(tags, "StringEnumConverter") {
		return nil
	}
	lit := fmt.Sprintf("%q", class.EnumValues[0].Name)
	return &lit
}

// buildJSONTag generates a JSON struct tag. If jsonName is empty, it will emit
// `json:",omitempty"` style tags (no explicit name). If jsonName is non-empty,
// it will emit `json:"name,omitempty"`. The applyOmit parameter controls whether
// omitempty/omitzero flags are included; when false, only the explicit name (if any)
// is emitted. This prevents non-nullable reference types from being omitted.
//
// goType is consulted only for H2: encoding/json's omitempty is a no-op on
// non-pointer struct types (MxTime, time.Duration, Vector*, ...), so when the
// caller asked for omitempty on such a type we substitute omitzero, which honors
// IsZero or reflect.Value.IsZero (Go 1.24+).
func (g *StructGenerator) buildJSONTag(jsonName string, applyOmit bool, goType string) string {
	if jsonName == "" && (!applyOmit || (!g.omitEmpty && !g.omitZero)) {
		return "" // No JSON tags needed
	}

	wantEmpty := applyOmit && g.omitEmpty
	wantZero := applyOmit && g.omitZero
	if wantEmpty && !wantZero && isOmitEmptyNoOpType(goType) {
		// Promote: omitempty is silently useless here, omitzero does the job.
		wantEmpty = false
		wantZero = true
	}
	var flags []string
	if wantEmpty {
		flags = append(flags, "omitempty")
	}
	if wantZero {
		flags = append(flags, "omitzero")
	}

	return buildExplicitJSONTag(jsonName, flags)
}

// buildExplicitJSONTag formats a `json:"..."` struct tag from an explicit name
// and an explicit flag list. Both may be empty independently.
func buildExplicitJSONTag(jsonName string, flags []string) string {
	if jsonName == "" && len(flags) == 0 {
		return ""
	}
	if jsonName == "" {
		return fmt.Sprintf(" `json:\",%s\"`", strings.Join(flags, ","))
	}
	if len(flags) == 0 {
		return fmt.Sprintf(" `json:\"%s\"`", jsonName)
	}
	return fmt.Sprintf(" `json:\"%s,%s\"`", jsonName, strings.Join(flags, ","))
}

// isOmitEmptyNoOpType reports whether `omitempty` is silently ignored for the
// given Go type — true for non-pointer struct value types whose JSON output
// can never be "empty" by encoding/json's definition.
func isOmitEmptyNoOpType(goType string) bool {
	switch goType {
	case "MxTime", "time.Time", "time.Duration",
		"Vector2", "Vector3", "Vector4", "Quaternion", "Color":
		return true
	}
	return false
}
