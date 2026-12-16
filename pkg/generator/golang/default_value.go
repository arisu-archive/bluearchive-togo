package golang

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

type defaultedField struct {
	structName string
	fieldName  string
	goType     string
	goLiteral  string
}

func mapLiteralToGo(
	literal types.Literal,
	mapper *schemaMapper,
	currentNamespace string,
) (string, []string, error) {
	switch literal.Kind {
	case types.LiteralNull:
		return "nil", nil, nil
	case types.LiteralBool, types.LiteralInteger, types.LiteralFloat:
		if literal.Value == "" {
			return "", nil, fmt.Errorf("normalized literal kind %d has no value", literal.Kind)
		}
		return literal.Value, nil, nil
	case types.LiteralString:
		return strconv.Quote(literal.Value), nil, nil
	case types.LiteralRune:
		runes := []rune(literal.Value)
		if len(runes) != 1 {
			return "", nil, fmt.Errorf("normalized rune literal has %d runes", len(runes))
		}
		return strconv.QuoteRune(runes[0]), nil, nil
	case types.LiteralEnum:
		return mapEnumLiteral(literal, mapper, currentNamespace)
	default:
		return "", nil, fmt.Errorf("unsupported normalized literal kind %d", literal.Kind)
	}
}

func mapEnumLiteral(
	literal types.Literal,
	mapper *schemaMapper,
	currentNamespace string,
) (string, []string, error) {
	if literal.EnumType == "" || literal.EnumMember == "" {
		return "", nil, fmt.Errorf("normalized enum literal is incomplete")
	}
	goType, imports, err := mapper.mapType(
		types.TypeExpr{Kind: types.TypeNamed, Name: literal.EnumType},
		currentNamespace,
		"",
	)
	if err != nil {
		return "", nil, fmt.Errorf("map enum type %q: %w", literal.EnumType, err)
	}
	goType = strings.TrimPrefix(goType, "*")
	if strings.Contains(goType, ".") {
		return goType + strings.ReplaceAll(literal.EnumMember, ".", ""), imports, nil
	}
	return goType + "_" + strings.ReplaceAll(literal.EnumMember, ".", "_"), imports, nil
}

func wrapperTypeName(structName, fieldName string) string {
	return structName + fieldName + "Default"
}

func emitDefaultWrapper(field defaultedField) string {
	name := wrapperTypeName(field.structName, field.fieldName)
	comparison := castedDefaultLiteral(name, field.goLiteral)
	return fmt.Sprintf(
		"type %s %s\n\nfunc (s %s) IsZero() bool {\n\treturn s == %s\n}\n",
		name,
		field.goType,
		name,
		comparison,
	)
}

func castedDefaultLiteral(wrapper, literal string) string {
	if literal == "nil" {
		return "nil"
	}
	return fmt.Sprintf("%s(%s)", wrapper, literal)
}

func emitUnmarshalJSON(structName string, defaults []defaultedField) string {
	if len(defaults) == 0 {
		return ""
	}

	var builder strings.Builder
	alias := "alias" + structName
	fmt.Fprintf(&builder, "func (x *%s) UnmarshalJSON(data []byte) error {\n", structName)
	fmt.Fprintf(&builder, "\ttype %s %s\n", alias, structName)
	fmt.Fprintf(&builder, "\tv := %s{\n", alias)
	for _, field := range defaults {
		fmt.Fprintf(
			&builder,
			"\t\t%s: %s,\n",
			field.fieldName,
			castedDefaultLiteral(wrapperTypeName(field.structName, field.fieldName), field.goLiteral),
		)
	}
	builder.WriteString("\t}\n")
	builder.WriteString("\tif err := json.Unmarshal(data, &v); err != nil { //nolint:musttag // The alias inherits the source struct's JSON tags.\n")
	fmt.Fprintf(&builder, "\t\treturn fmt.Errorf(\"unmarshal %s: %%w\", err)\n", structName)
	builder.WriteString("\t}\n")
	fmt.Fprintf(&builder, "\t*x = %s(v)\n", structName)
	builder.WriteString("\treturn nil\n")
	builder.WriteString("}\n")
	return builder.String()
}
