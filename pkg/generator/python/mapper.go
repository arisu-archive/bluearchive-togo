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
	registry *types.Registry
}

// NewMapper returns a Mapper that resolves custom C# types through registry.
func NewMapper(registry *types.Registry) *Mapper {
	return &Mapper{registry: registry}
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

var genericType = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)<(.+)>$`)

// MapType converts a C# type string into a Python type expression.
func (m *Mapper) MapType(csType, currentNamespace, currentClass string) (TypeRef, error) {
	csType = strings.TrimSpace(csType)
	if strings.HasSuffix(csType, "?") {
		inner, err := m.MapType(strings.TrimSuffix(csType, "?"), currentNamespace, currentClass)
		if err != nil {
			return TypeRef{}, err
		}
		inner.Expr += " | None"
		return inner, nil
	}
	if strings.HasSuffix(csType, "[]") {
		inner, err := m.MapType(strings.TrimSuffix(csType, "[]"), currentNamespace, currentClass)
		if err != nil {
			return TypeRef{}, err
		}
		inner.Expr = "list[" + inner.Expr + "]"
		return inner, nil
	}
	if ref, ok := pythonPrimitiveTypes[csType]; ok {
		return ref, nil
	}
	if strings.Contains(csType, "<") {
		return m.mapGeneric(csType, currentNamespace, currentClass)
	}
	class, err := m.registry.LookupByNameWithMappings(csType, currentNamespace, nil)
	if err != nil {
		return TypeRef{}, fmt.Errorf("map C# type %q: %w", csType, err)
	}
	return TypeRef{Expr: class.Name}, nil
}

func (m *Mapper) mapGeneric(csType, currentNamespace, currentClass string) (TypeRef, error) {
	match := genericType.FindStringSubmatch(csType)
	if len(match) != 3 {
		return TypeRef{}, fmt.Errorf("parse generic C# type %q", csType)
	}

	name := match[1]
	args, err := splitGenericArgs(match[2])
	if err != nil {
		return TypeRef{}, fmt.Errorf("parse generic C# type %q: %w", csType, err)
	}
	if err := validateGenericArity(name, len(args)); err != nil {
		return TypeRef{}, err
	}

	refs := make([]TypeRef, len(args))
	for i, arg := range args {
		ref, err := m.MapType(arg, currentNamespace, currentClass)
		if err != nil {
			return TypeRef{}, fmt.Errorf("map %s type argument %q: %w", name, arg, err)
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
		return m.MapType(name, currentNamespace, currentClass)
	}
}

func splitGenericArgs(input string) ([]string, error) {
	args := make([]string, 0, 1)
	depth := 0
	start := 0
	for i, r := range input {
		switch r {
		case '<':
			depth++
		case '>':
			depth--
			if depth < 0 {
				return nil, fmt.Errorf("unbalanced angle brackets")
			}
		case ',':
			if depth == 0 {
				arg := strings.TrimSpace(input[start:i])
				if arg == "" {
					return nil, fmt.Errorf("empty generic argument")
				}
				args = append(args, arg)
				start = i + 1
			}
		}
	}
	if depth != 0 {
		return nil, fmt.Errorf("unbalanced angle brackets")
	}
	arg := strings.TrimSpace(input[start:])
	if arg == "" {
		return nil, fmt.Errorf("empty generic argument")
	}
	return append(args, arg), nil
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

// MapDefault converts a supported C# default literal into Python source.
func (m *Mapper) MapDefault(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	switch strings.ToLower(value) {
	case "null":
		return "None", nil
	case "true":
		return "True", nil
	case "false":
		return "False", nil
	}
	if strings.HasPrefix(value, "\"") && strings.HasSuffix(value, "\"") {
		decoded, err := strconv.Unquote(value)
		if err != nil {
			return "", fmt.Errorf("decode C# string default %s: %w", value, err)
		}
		return strconv.Quote(decoded), nil
	}
	if normalized, ok := normalizeCSharpNumericLiteral(value); ok {
		return normalized, nil
	}
	if parts := strings.Split(value, "."); len(parts) == 2 &&
		pythonDeclarationIdentifier.MatchString(parts[0]) && pythonDeclarationIdentifier.MatchString(parts[1]) {
		return parts[0] + "." + pythonEnumMember(parts[1]), nil
	}
	return "", fmt.Errorf("unsupported C# default literal %q", raw)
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
		if strings.HasPrefix(digits, "_") {
			digits = digits[1:]
		}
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
