package python

import (
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

// TypeRef is a Python type expression and the imports required to use it.
type TypeRef struct {
	Expr    string
	Imports []string
}

// Mapper converts C# type and default literals into Python source equivalents.
type Mapper struct {
	schema *types.Schema
}

// NewMapper returns a Mapper that resolves custom C# types through schema.
func NewMapper(schema *types.Schema) *Mapper {
	return &Mapper{schema: schema}
}

var pythonPrimitiveTypes = map[string]TypeRef{
	"int":                    {Expr: "int"},
	"Int32":                  {Expr: "int"},
	"long":                   {Expr: "int"},
	"Int64":                  {Expr: "int"},
	"short":                  {Expr: "int"},
	"byte":                   {Expr: "int"},
	"sbyte":                  {Expr: "int"},
	"uint":                   {Expr: "int"},
	"ulong":                  {Expr: "int"},
	"ushort":                 {Expr: "int"},
	"float":                  {Expr: "float"},
	"double":                 {Expr: "float"},
	"decimal":                {Expr: "float"},
	"bool":                   {Expr: "bool"},
	"string":                 {Expr: "str"},
	"char":                   {Expr: "str"},
	"object":                 {Expr: "Any", Imports: []string{"from typing import Any"}},
	"DateTime":               {Expr: "datetime", Imports: []string{"from datetime import datetime"}},
	"System.DateTime":        {Expr: "datetime", Imports: []string{"from datetime import datetime"}},
	"TimeSpan":               {Expr: "timedelta", Imports: []string{"from datetime import timedelta"}},
	"System.TimeSpan":        {Expr: "timedelta", Imports: []string{"from datetime import timedelta"}},
	"UnityEngine.Vector2":    {Expr: "Vector2"},
	"Vector2":                {Expr: "Vector2"},
	"UnityEngine.Vector3":    {Expr: "Vector3"},
	"Vector3":                {Expr: "Vector3"},
	"UnityEngine.Vector4":    {Expr: "Vector4"},
	"Vector4":                {Expr: "Vector4"},
	"UnityEngine.Quaternion": {Expr: "Quaternion"},
	"Quaternion":             {Expr: "Quaternion"},
	"UnityEngine.Color":      {Expr: "Color"},
	"Color":                  {Expr: "Color"},
}

// MapType parses and maps a C# type. Generators should call MapTypeExpr with
// the expression already normalized by the shared schema.
func (m *Mapper) MapType(csType, currentNamespace, currentClass string) (TypeRef, error) {
	expression, err := types.ParseTypeExpr(csType)
	if err != nil {
		return TypeRef{}, err
	}
	return m.MapTypeExpr(expression, currentNamespace, currentClass)
}

// MapTypeExpr maps a normalized type expression into a Python type expression.
func (m *Mapper) MapTypeExpr(
	expression types.TypeExpr,
	currentNamespace string,
	currentClass string,
) (TypeRef, error) {
	switch expression.Kind {
	case types.TypeNullable:
		if expression.Element == nil {
			return TypeRef{}, fmt.Errorf("map nullable C# type: missing element")
		}
		inner, err := m.MapTypeExpr(*expression.Element, currentNamespace, currentClass)
		if err != nil {
			return TypeRef{}, err
		}
		inner.Expr += " | None"
		return inner, nil
	case types.TypeArray:
		if expression.Element == nil {
			return TypeRef{}, fmt.Errorf("map array C# type: missing element")
		}
		inner, err := m.MapTypeExpr(*expression.Element, currentNamespace, currentClass)
		if err != nil {
			return TypeRef{}, err
		}
		inner.Expr = "list[" + inner.Expr + "]"
		return inner, nil
	case types.TypeNamed:
		return m.mapNamedType(expression, currentNamespace, currentClass)
	default:
		return TypeRef{}, fmt.Errorf("map C# type: invalid expression kind %d", expression.Kind)
	}
}

func (m *Mapper) mapNamedType(
	expression types.TypeExpr,
	currentNamespace string,
	currentClass string,
) (TypeRef, error) {
	name := expression.Name
	if len(expression.Arguments) == 0 {
		if ref, ok := pythonPrimitiveTypes[name]; ok {
			return ref, nil
		}
		if m.schema == nil {
			return TypeRef{}, fmt.Errorf("map C# type %q: schema is nil", name)
		}
		definition, err := m.schema.LookupByNameWithMappings(name, currentNamespace, nil)
		if err != nil {
			return TypeRef{}, fmt.Errorf("map C# type %q: %w", name, err)
		}
		return TypeRef{Expr: definition.Name}, nil
	}
	if err := validateGenericArity(name, len(expression.Arguments)); err != nil {
		return TypeRef{}, err
	}
	refs := make([]TypeRef, len(expression.Arguments))
	for i, argument := range expression.Arguments {
		ref, err := m.MapTypeExpr(argument, currentNamespace, currentClass)
		if err != nil {
			return TypeRef{}, fmt.Errorf("map %s type argument %d: %w", name, i+1, err)
		}
		refs[i] = ref
	}

	switch name {
	case "List", "IEnumerable", "IList", "ICollection", "IReadOnlyList", "IReadOnlyCollection",
		"Collection", "ObservableCollection", "ReadOnlyCollection", "ReadOnlyObservableCollection":
		return TypeRef{Expr: "list[" + refs[0].Expr + "]", Imports: mergeImports(refs)}, nil
	case "KeyedCollection":
		return TypeRef{Expr: "list[" + refs[1].Expr + "]", Imports: mergeImports(refs)}, nil
	case "Dictionary", "IDictionary", "IReadOnlyDictionary":
		return TypeRef{Expr: "dict[" + refs[0].Expr + ", " + refs[1].Expr + "]", Imports: mergeImports(refs)}, nil
	case "KeyValuePair":
		return TypeRef{Expr: "tuple[" + refs[0].Expr + ", " + refs[1].Expr + "]", Imports: mergeImports(refs)}, nil
	case "Nullable":
		return TypeRef{Expr: refs[0].Expr + " | None", Imports: mergeImports(refs)}, nil
	case "TypedJsonWrapper":
		return refs[0], nil
	case "Tuple", "ValueTuple":
		return TypeRef{Expr: "tuple[" + joinExprs(refs) + "]", Imports: mergeImports(refs)}, nil
	default:
		return m.mapNamedType(types.TypeExpr{Kind: types.TypeNamed, Name: name}, currentNamespace, currentClass)
	}
}

func validateGenericArity(name string, count int) error {
	var want int
	switch name {
	case "List", "IEnumerable", "IList", "ICollection", "IReadOnlyList", "IReadOnlyCollection",
		"Collection", "ObservableCollection", "ReadOnlyCollection", "ReadOnlyObservableCollection", "Nullable", "TypedJsonWrapper":
		want = 1
	case "KeyedCollection", "Dictionary", "IDictionary", "IReadOnlyDictionary", "KeyValuePair":
		want = 2
	case "Tuple", "ValueTuple":
		if count > 0 {
			return nil
		}
		return fmt.Errorf("invalid generic arity for %s: got %d type arguments, want at least 1", name, count)
	default:
		return nil
	}
	if count != want {
		return fmt.Errorf("invalid generic arity for %s: got %d type arguments, want %d", name, count, want)
	}
	return nil
}

func mergeImports(refs []TypeRef) []string {
	seen := make(map[string]bool)
	var imports []string
	for _, ref := range refs {
		for _, importLine := range ref.Imports {
			if !seen[importLine] {
				seen[importLine] = true
				imports = append(imports, importLine)
			}
		}
	}
	return imports
}

func joinExprs(refs []TypeRef) string {
	expressions := make([]string, len(refs))
	for i, ref := range refs {
		expressions[i] = ref.Expr
	}
	return strings.Join(expressions, ", ")
}

var decimalNumericLiteral = regexp.MustCompile(`^(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

// MapDefault parses and maps a C# default. Generators should call MapLiteral.
func (m *Mapper) MapDefault(raw string) (string, error) {
	literal, err := types.ParseLiteral(raw)
	if err != nil {
		return "", fmt.Errorf("unsupported C# default literal %q: %w", raw, err)
	}
	return m.MapLiteral(literal)
}

// MapLiteral maps a normalized literal into Python source.
func (m *Mapper) MapLiteral(literal types.Literal) (string, error) {
	switch literal.Kind {
	case types.LiteralNull:
		return "None", nil
	case types.LiteralBool:
		if literal.Value == "true" {
			return "True", nil
		}
		return "False", nil
	case types.LiteralString, types.LiteralRune:
		return strconv.Quote(literal.Value), nil
	case types.LiteralInteger, types.LiteralFloat:
		if normalized, ok := normalizeCSharpNumericLiteral(literal.Raw); ok {
			return normalized, nil
		}
	case types.LiteralEnum:
		return literal.EnumType + "." + pythonEnumMember(literal.EnumMember), nil
	}
	return "", fmt.Errorf("unsupported C# default literal %q", literal.Raw)
}

func normalizeCSharpNumericLiteral(value string) (string, bool) {
	sign := ""
	body := value
	if strings.HasPrefix(body, "+") || strings.HasPrefix(body, "-") {
		sign = body[:1]
		body = body[1:]
	}
	if body == "" {
		return "", false
	}

	lower := strings.ToLower(body)
	if strings.HasPrefix(lower, "0x") || strings.HasPrefix(lower, "0b") {
		base := 16
		digits := body[2:]
		if strings.HasPrefix(lower, "0b") {
			base = 2
		}
		digits, _ = stripIntegralSuffix(digits)
		digits = strings.TrimPrefix(digits, "_")
		if !validDigitSeparators(digits, func(b byte) bool { return digitValue(b) < base }) {
			return "", false
		}
		return normalizeInteger(sign, strings.ReplaceAll(digits, "_", ""), base)
	}

	realSuffix := false
	integralSuffix := false
	if last := body[len(body)-1]; strings.ContainsRune("fFdDmM", rune(last)) {
		realSuffix = true
		body = body[:len(body)-1]
	} else {
		body, integralSuffix = stripIntegralSuffix(body)
	}
	if !validDigitSeparators(body, isDecimalDigit) {
		return "", false
	}
	clean := strings.ReplaceAll(body, "_", "")
	if !decimalNumericLiteral.MatchString(clean) {
		return "", false
	}

	isReal := realSuffix || strings.ContainsAny(clean, ".eE")
	if integralSuffix && isReal {
		return "", false
	}
	if !isReal {
		return normalizeInteger(sign, clean, 10)
	}
	if _, err := strconv.ParseFloat(sign+clean, 64); err != nil {
		return "", false
	}
	return normalizeReal(sign, clean), true
}

func stripIntegralSuffix(value string) (string, bool) {
	lower := strings.ToLower(value)
	for _, suffix := range []string{"ul", "lu", "u", "l"} {
		if strings.HasSuffix(lower, suffix) {
			return value[:len(value)-len(suffix)], true
		}
	}
	return value, false
}

func validDigitSeparators(value string, isDigit func(byte) bool) bool {
	if value == "" {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] != '_' {
			continue
		}
		if i == 0 || i == len(value)-1 || !isDigit(value[i-1]) || !isDigit(value[i+1]) {
			return false
		}
	}
	return true
}

func digitValue(value byte) int {
	switch {
	case value >= '0' && value <= '9':
		return int(value - '0')
	case value >= 'a' && value <= 'f':
		return int(value-'a') + 10
	case value >= 'A' && value <= 'F':
		return int(value-'A') + 10
	default:
		return 16
	}
}

func isDecimalDigit(value byte) bool {
	return value >= '0' && value <= '9'
}

func normalizeInteger(sign, digits string, base int) (string, bool) {
	value := new(big.Int)
	if _, ok := value.SetString(digits, base); !ok {
		return "", false
	}
	if sign == "-" {
		value.Neg(value)
	}
	return value.String(), true
}

func normalizeReal(sign, value string) string {
	mantissa := value
	exponent := ""
	if index := strings.IndexAny(value, "eE"); index >= 0 {
		mantissa = value[:index]
		exponent = value[index+1:]
		exponentSign := ""
		if strings.HasPrefix(exponent, "+") || strings.HasPrefix(exponent, "-") {
			exponentSign = exponent[:1]
			exponent = exponent[1:]
		}
		exponent = strings.TrimLeft(exponent, "0")
		if exponent == "" {
			exponent = "0"
		}
		exponent = "e" + exponentSign + exponent
	}

	if dot := strings.IndexByte(mantissa, '.'); dot >= 0 {
		integer := strings.TrimLeft(mantissa[:dot], "0")
		if integer == "" {
			integer = "0"
		}
		fraction := mantissa[dot+1:]
		if fraction == "" {
			fraction = "0"
		}
		mantissa = integer + "." + fraction
	} else {
		mantissa = strings.TrimLeft(mantissa, "0")
		if mantissa == "" {
			mantissa = "0"
		}
		if exponent == "" {
			mantissa += ".0"
		}
	}
	if sign == "-" {
		mantissa = "-" + mantissa
	}
	return mantissa + exponent
}
