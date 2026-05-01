package generator

import (
	"fmt"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

// defaultedField captures everything the generator needs about a struct field
// that carries [DefaultValue(...)]. One value is produced per such field.
type defaultedField struct {
	StructName string // owning Go struct name
	FieldName  string // exported Go field name
	GoType     string // original mapped Go type (e.g. "int32", "string", "MyEnum", "*Bar")
	GoLiteral  string // declared default expressed as a Go literal
}

// wrapperTypeName returns the per-field wrapper type name. Underscore prefix
// signals "internal generator-emitted helper type" without breaking exporting
// rules (json.Marshal works on unexported types — but Go forbids unexported
// methods on exported types in some contexts, and the wrapper itself does not
// need to be exported because it only appears as a field type).
//
// We export the wrapper (no leading underscore on the second segment) so that
// downstream packages importing the generated code can reference the field
// type for casts. Naming pattern: `<Struct>_<Field>Default`.
func wrapperTypeName(structName, fieldName string) string {
	return structName + "_" + fieldName + "Default"
}

// emitDefaultWrapper renders the wrapper type and its IsZero method.
// Output is a self-contained Go declaration block, ready to drop into the
// generated file alongside the owning struct.
//
//	type <Struct>_<Field>Default <GoType>
//
//	func (s <Struct>_<Field>Default) IsZero() bool {
//		return s == <Struct>_<Field>Default(<lit>)
//	}
//
// Multi-line body keeps long wrapper-name + qualified-literal combinations
// under typical revive line-length-limit (120 chars).
func emitDefaultWrapper(d defaultedField) string {
	name := wrapperTypeName(d.StructName, d.FieldName)
	cmp := castedDefaultLiteral(name, d.GoLiteral)
	return fmt.Sprintf("type %s %s\n\nfunc (s %s) IsZero() bool {\n\treturn s == %s\n}\n",
		name, d.GoType, name, cmp)
}

// castedDefaultLiteral produces a comparison RHS that always type-checks against
// the wrapper. For nil literals on pointer/interface types we emit `nil` directly
// since `WrapperType(nil)` is awkward and `s == nil` reads naturally.
func castedDefaultLiteral(wrapper, lit string) string {
	if lit == "nil" {
		return "nil"
	}
	return fmt.Sprintf("%s(%s)", wrapper, lit)
}

// emitUnmarshalJSON generates a struct-level UnmarshalJSON that pre-populates
// declared defaults before decoding. Behavior matches Newtonsoft's
// DefaultValueHandling.IgnoreAndPopulate read semantics: a missing JSON key
// leaves the field at its declared default.
//
//	func (x *<Struct>) UnmarshalJSON(data []byte) error {
//		type alias<Struct> <Struct>
//		v := alias<Struct>{
//			<Field>: <Wrapper>(<lit>),
//			...
//		}
//		if err := json.Unmarshal(data, &v); err != nil { return err }
//		*x = <Struct>(v)
//		return nil
//	}
func emitUnmarshalJSON(structName string, defaults []defaultedField) string {
	if len(defaults) == 0 {
		return ""
	}
	var b strings.Builder
	alias := "alias" + structName
	fmt.Fprintf(&b, "func (x *%s) UnmarshalJSON(data []byte) error {\n", structName)
	fmt.Fprintf(&b, "\ttype %s %s\n", alias, structName)
	fmt.Fprintf(&b, "\tv := %s{\n", alias)
	for _, d := range defaults {
		fmt.Fprintf(&b, "\t\t%s: %s,\n", d.FieldName, castedDefaultLiteral(wrapperTypeName(d.StructName, d.FieldName), d.GoLiteral))
	}
	b.WriteString("\t}\n")
	// musttag false positive: alias inherits tags from the original struct via
	// `type aliasFoo Foo`, but the linter walks the AST and doesn't see them.
	b.WriteString("\tif err := json.Unmarshal(data, &v); err != nil { //nolint:musttag // alias inherits json tags from the source struct via `type aliasT T`; linter walks the AST and misses the inheritance.\n")
	fmt.Fprintf(&b, "\t\treturn fmt.Errorf(\"unmarshal %s: %%w\", err)\n", structName)
	b.WriteString("\t}\n")
	fmt.Fprintf(&b, "\t*x = %s(v)\n", structName)
	b.WriteString("\treturn nil\n")
	b.WriteString("}\n")
	return b.String()
}

// convertCSDefaultLiteralToGo translates a raw C# literal (as it appears inside
// `[DefaultValue(...)]`) into an equivalent Go literal usable as the wrapper
// type's IsZero comparison RHS and as the alias struct initializer in
// UnmarshalJSON.
//
// Supported forms:
//   - numeric: `-1`, `42`, `0.5`, `0.5f`/`0.5F` (suffix stripped),
//     `42L`/`42l`/`42UL`/`42u`/`42M`/`42m`/`42d`/`42D`
//   - bool: `true`, `false`
//   - string: `"foo"` (kept verbatim — Go accepts the same escapes for the
//     subset Newtonsoft attributes can express)
//   - char: `'a'` -> `'a'` (Go rune literal, same syntax)
//   - null: -> `nil`
//   - enum member: `EnumName.Member` -> `EnumName_Member`, with the enum
//     resolved via the mapper so cross-package references emerge correctly
//     qualified (e.g., `flatdata.EnumName_Member`) and the relevant import
//     path is reported back to the caller.
//
// Returns an error for any form we don't recognize so generation surfaces a
// loud failure rather than silently emitting wrong code.
func convertCSDefaultLiteralToGo(raw, csType string, mapper *types.Mapper, currentNamespace string) (string, []string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil, fmt.Errorf("empty DefaultValue literal")
	}

	switch s {
	case "null":
		return "nil", nil, nil
	case "true", "false":
		return s, nil, nil
	}

	// String literal: starts and ends with a double quote.
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s, nil, nil
	}

	// Char literal: 'x' or '\n' etc. Go uses the same single-quote rune syntax.
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return s, nil, nil
	}

	// Enum member: PascalCase identifier with a dot. Convert dots to underscores
	// to match enum_generator.go emission ("EnumName_Member"). Reject if the
	// stem doesn't look like a valid identifier chain.
	if strings.Contains(s, ".") && !strings.ContainsAny(s, "()[]{}") {
		parts := strings.Split(s, ".")
		for _, p := range parts {
			if !isGoIdent(p) {
				return "", nil, fmt.Errorf("DefaultValue %q: dotted form has non-identifier segment %q", raw, p)
			}
		}
		// Enum naming convention depends on the package where the enum lives:
		//   - external mapped packages (e.g. plana-flatbuffers): no separator,
		//     `EchelonExtensionTypeBase` (FlatBuffers Go output convention).
		//   - internal generator (`enum_generator.go`): underscore separator,
		//     `MyEnum_Other` (matches existing emission at lines 45 and 103).
		// Distinguish by whether the mapper returned a package-qualified type
		// (containing `.`).
		enumName := parts[0]
		memberPath := parts[1:]
		if mapper != nil {
			goType, imports, err := mapper.MapTypeWithContext(enumName, currentNamespace, "")
			if err == nil {
				goType = strings.TrimPrefix(goType, "*")
				if strings.Contains(goType, ".") {
					return goType + strings.Join(memberPath, ""), imports, nil
				}
				return goType + "_" + strings.Join(memberPath, "_"), imports, nil
			}
		}
		return enumName + "_" + strings.Join(memberPath, "_"), nil, nil
	}

	// Numeric literal: digit prefix or minus-then-digit.
	if isNumericLiteral(s) {
		return stripCSNumericSuffix(s), nil, nil
	}

	return "", nil, fmt.Errorf("DefaultValue %q (csType %s): unsupported literal form", raw, csType)
}

// isNumericLiteral checks whether s parses syntactically as a C#/Go numeric
// literal: optional sign, digits, optional decimal and exponent, optional 0x
// prefix, optional underscore separators, optional C# numeric suffix.
func isNumericLiteral(s string) bool {
	if s == "" {
		return false
	}
	i := 0
	if s[0] == '-' || s[0] == '+' {
		i++
	}
	if i >= len(s) {
		return false
	}
	// Hex
	if i+1 < len(s) && s[i] == '0' && (s[i+1] == 'x' || s[i+1] == 'X') {
		return true
	}
	for ; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			return true
		}
		if c == '.' {
			continue
		}
		break
	}
	return false
}

// stripCSNumericSuffix removes one trailing C# numeric suffix character so the
// literal is valid Go. Recognized suffixes: l/L (long), f/F (float), d/D
// (double), m/M (decimal), u/U (uint), ul/UL/uL/Ul (ulong, two chars).
func stripCSNumericSuffix(s string) string {
	for _, suf := range []string{"UL", "Ul", "uL", "ul", "LU", "Lu", "lU", "lu"} {
		if rest, ok := strings.CutSuffix(s, suf); ok {
			return rest
		}
	}
	if len(s) == 0 {
		return s
	}
	last := s[len(s)-1]
	switch last {
	case 'l', 'L', 'f', 'F', 'd', 'D', 'm', 'M', 'u', 'U':
		return s[:len(s)-1]
	}
	return s
}

func isGoIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, c := range s {
		if i == 0 {
			if !(c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
				return false
			}
			continue
		}
		if !(c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}
