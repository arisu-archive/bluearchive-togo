package generator

import (
	"errors"
	"fmt"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/jsonconv"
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
	var convertedFieldWrappers []string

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

	emit := func(memberName, csType string, tags, modifiers []string, defaultValue *string, jsonConverter string,
		jsonNameOverride *string, nullHandling, defaultHandling string) error {
		goType, memberImports, err := g.mapper.MapTypeWithContext(csType, class.Namespace, class.Name)
		if err != nil {
			if errors.Is(err, types.ErrEmptyInterface) {
				return nil
			}
			return fmt.Errorf("in class '%s' (namespace: %s), member '%s' has type '%s': %w",
				class.Name, class.Namespace, memberName, csType, err)
		}
		// Skip abstract-typed fields by default, but make an exception when a
		// FieldHandler is registered for the field's JsonConverter — the handler
		// supplies a concrete Go type (typically a polymorphic wrapper) that
		// rescues the field from being dropped.
		if isAbstractType(csType, g.mapper.Registry(), class.Namespace, g.mapper.NamespaceMappings()) {
			if jsonConverter == "" {
				return nil
			}
			if _, ok := jsonconv.LookupField(jsonConverter); !ok {
				return nil
			}
		}
		for _, imp := range memberImports {
			allImports[imp] = true
		}

		// [JsonConverter(typeof(StringEnumConverter))] field-level override:
		// wire format is the enum member's string name, so the Go field becomes string.
		if jsonConverter == "StringEnumConverter" {
			goType = "string"
		}

		fieldName := toExportedName(memberName)
		jsonName := ""
		switch {
		case jsonNameOverride != nil:
			jsonName = *jsonNameOverride
		case !isPublicMember(modifiers) && hasTag(tags, "JsonProperty"):
			jsonName = toLowerCamelName(memberName)
		}

		// Per-field omit-policy overrides from [JsonProperty] named args.
		// Include short-circuits all omission (no wrapper, no flags); Ignore
		// upgrades the field tag even when the global flags are off.
		forceInclude := nullHandling == "Include" || defaultHandling == "Include"
		forceOmit := nullHandling == "Ignore" ||
			defaultHandling == "Ignore" ||
			defaultHandling == "IgnoreAndPopulate"

		// Synthesize DefaultValue from the 0-th enum member when the wire form
		// is a string-typed enum and no explicit DefaultValue exists. Covers:
		//   H1: [StringEnumConverter] field override (goType forced to "string")
		//   H6: enum declared with [JsonConverter(typeof(StringEnumConverter))]
		//       at the type level — the registry marks the enum's JsonConverter.
		// Without this, Go's "" never matches the enum's 0-th member name and
		// omitzero never fires for the field's natural default state.
		// Skipped under forceInclude — explicit DefaultValueHandling.Include
		// forbids any omit-on-default behavior.
		if defaultValue == nil && !forceInclude {
			if synth := g.synthesizeStringEnumDefault(csType, jsonConverter); synth != nil {
				defaultValue = synth
			}
		}

		applyOmit := shouldApplyOmitTags(csType, g.mapper.Registry(), class.Namespace, g.mapper.NamespaceMappings())

		// DefaultValue path: per-field wrapper type with IsZero + UnmarshalJSON
		// populate. forceInclude (DefaultValueHandling.Include) drops the wrapper
		// entirely — Newtonsoft Include disables omit-on-default and never populates
		// either (Populate is a separate enum value). Strict-C# alignment: no
		// IsZero, no populate.
		if defaultValue != nil && !forceInclude {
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

		// Field-level JsonConverter wrapper path: a registered FieldHandler
		// emits a per-field wrapper type with custom Marshal/Unmarshal, and the
		// field's Go type is swapped to that wrapper. Skipped for StringEnumConverter
		// (handled inline above as a plain type substitution, no wrapper needed).
		// A handler may return an empty Result.Code when the wrapper type is
		// emitted centrally elsewhere (e.g. the polymorphic TBGEncounterDBPoly
		// emitted by a ClassPostProcessor) — in that case only swap the type.
		if jsonConverter != "" && jsonConverter != "StringEnumConverter" {
			if fh, ok := jsonconv.LookupField(jsonConverter); ok {
				// Wrappers cannot be defined as `type X *T` and have methods,
				// so strip pointer prefix before passing into the handler and
				// restore it onto the wrapper name afterwards. Preserves the
				// original field's nullability semantics.
				isPtr := strings.HasPrefix(goType, "*")
				inner := strings.TrimPrefix(goType, "*")
				wrapper, res, err := fh.Wrap(class.Name+fieldName, inner)
				if err != nil {
					return fmt.Errorf("in class '%s', member '%s': %w", class.Name, memberName, err)
				}
				if res.Code != "" {
					convertedFieldWrappers = append(convertedFieldWrappers, res.Code)
				}
				for _, imp := range res.Imports {
					allImports[imp] = true
				}
				if isPtr {
					goType = "*" + wrapper
				} else {
					goType = wrapper
				}
			}
		}

		jsonTag := g.buildJSONTagWithOverride(jsonName, applyOmit, goType, forceInclude, forceOmit)
		builder.WriteString(fmt.Sprintf("\t%s %s%s\n", fieldName, goType, jsonTag))
		return nil
	}

	if err := iteratePublicFields(class, func(field types.FieldInfo) error {
		return emit(field.Name, field.Type, field.Tags, field.Modifiers, field.DefaultValue, field.JsonConverter,
			field.JsonName, field.JsonNullHandling, field.JsonDefaultHandling)
	}); err != nil {
		return nil, err
	}
	if err := iteratePublicProperties(class, func(prop types.PropertyInfo) error {
		return emit(prop.Name, prop.Type, prop.Tags, prop.Modifiers, prop.DefaultValue, prop.JsonConverter,
			prop.JsonName, prop.JsonNullHandling, prop.JsonDefaultHandling)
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

	// Wrapper types from field-level [JsonConverter(typeof(X))] handlers.
	for _, code := range convertedFieldWrappers {
		builder.WriteString("\n")
		builder.WriteString(code)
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
// member of the enum referenced by csType (or by a [StringEnumConverter] applied
// at the field level), or nil if no synthesis applies.
func (g *StructGenerator) synthesizeStringEnumDefault(csType string, fieldConverter string) *string {
	reg := g.mapper.Registry()
	if reg == nil {
		return nil
	}
	class, err := reg.LookupByNameWithMappings(csType, "", g.mapper.NamespaceMappings())
	if err != nil || class == nil || !class.IsEnum || len(class.EnumValues) == 0 {
		return nil
	}
	if class.JsonConverter != "StringEnumConverter" && fieldConverter != "StringEnumConverter" {
		return nil
	}
	lit := fmt.Sprintf("%q", class.EnumValues[0].Name)
	return &lit
}

// buildJSONTagWithOverride generates a JSON struct tag. jsonName is the explicit
// wire name (empty == use Go default); applyOmit gates the global omitempty/omitzero
// flags for this field (false on non-nullable reference types). goType is consulted
// for H2: encoding/json's omitempty is a no-op on non-pointer struct types (MxTime,
// time.Duration, Vector*, ...), so omitempty there is promoted to omitzero.
//
// forceInclude / forceOmit are per-field overrides from [JsonProperty(NullValueHandling=...)]
// / [JsonProperty(DefaultValueHandling=...)]. Include drops all omit flags (name only);
// Ignore upgrades the tag to include an omit flag even when the global flags are off.
func (g *StructGenerator) buildJSONTagWithOverride(jsonName string, applyOmit bool, goType string,
	forceInclude, forceOmit bool) string {
	if forceInclude {
		return buildExplicitJSONTag(jsonName, nil)
	}

	wantEmpty := applyOmit && g.omitEmpty
	wantZero := applyOmit && g.omitZero
	// Per-field upgrade: at least one omit flag must be present. Prefer whatever
	// the global flags chose; if both are off, default to omitempty (which the
	// value-type promotion below converts to omitzero where appropriate).
	if forceOmit && !wantEmpty && !wantZero {
		wantEmpty = true
	}
	if wantEmpty && !wantZero && isOmitEmptyNoOpType(goType) {
		// Promote: omitempty is silently useless here, omitzero does the job.
		wantEmpty = false
		wantZero = true
	}
	if jsonName == "" && !wantEmpty && !wantZero {
		return ""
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
