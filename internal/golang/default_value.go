package golang

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
)

type defaultedField struct {
	structName string
	fieldName  string
	goType     string
	goLiteral  string
}

var errIncompleteEnumLiteral = errors.New("normalized enum literal is incomplete")

func mapLiteralToGo(
	literal csharp.Literal,
	mapper *schemaMapper,
	scope csharp.Scope,
) (string, []string, error) {
	switch literal.Kind {
	case csharp.LiteralNull:
		return goLiteralNil, nil, nil
	case csharp.LiteralBool, csharp.LiteralInteger, csharp.LiteralFloat:
		if literal.Value == "" {
			return "", nil, fmt.Errorf("normalized literal kind %d has no value", literal.Kind)
		}
		return literal.Value, nil, nil
	case csharp.LiteralString:
		return strconv.Quote(literal.Value), nil, nil
	case csharp.LiteralRune:
		runes := []rune(literal.Value)
		if len(runes) != 1 {
			return "", nil, fmt.Errorf("normalized rune literal has %d runes", len(runes))
		}
		return strconv.QuoteRune(runes[0]), nil, nil
	case csharp.LiteralEnum:
		return mapEnumLiteral(literal, mapper, scope)
	default:
		return "", nil, fmt.Errorf("unsupported normalized literal kind %d", literal.Kind)
	}
}

func mapEnumLiteral(
	literal csharp.Literal,
	mapper *schemaMapper,
	scope csharp.Scope,
) (string, []string, error) {
	if literal.EnumType == "" || literal.EnumMember == "" {
		return "", nil, errIncompleteEnumLiteral
	}
	goType, imports, err := mapper.mapType(
		csharp.TypeExpr{Kind: csharp.TypeNamed, Name: literal.EnumType},
		scope,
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
	if literal == goLiteralNil {
		return goLiteralNil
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
