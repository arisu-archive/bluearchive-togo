package types

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"unicode"
)

// LiteralKind identifies the semantic value of a C# default literal.
type LiteralKind uint8

const (
	LiteralInvalid LiteralKind = iota
	LiteralNull
	LiteralBool
	LiteralString
	LiteralRune
	LiteralInteger
	LiteralFloat
	LiteralEnum
)

// Literal is a parsed C# default value independent of output language.
type Literal struct {
	Kind       LiteralKind
	Raw        string
	Value      string
	EnumType   string
	EnumMember string
}

// ParseLiteral parses a C# literal supported by the generators.
func ParseLiteral(raw string) (Literal, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return Literal{}, fmt.Errorf("parse C# literal: empty value")
	}

	switch strings.ToLower(value) {
	case "null":
		return Literal{Kind: LiteralNull, Raw: value}, nil
	case "true", "false":
		return Literal{Kind: LiteralBool, Raw: value, Value: strings.ToLower(value)}, nil
	}

	if strings.HasPrefix(value, `"`) {
		decoded, err := strconv.Unquote(value)
		if err != nil {
			return Literal{}, fmt.Errorf("parse C# string literal %q: %w", value, err)
		}
		return Literal{Kind: LiteralString, Raw: value, Value: decoded}, nil
	}
	if strings.HasPrefix(value, "'") {
		decoded, err := strconv.Unquote(value)
		if err != nil || len([]rune(decoded)) != 1 {
			return Literal{}, fmt.Errorf("parse C# character literal %q", value)
		}
		return Literal{Kind: LiteralRune, Raw: value, Value: decoded}, nil
	}
	if literal, ok := parseNumericLiteral(value); ok {
		return literal, nil
	}
	if enumType, enumMember, ok := parseEnumLiteral(value); ok {
		return Literal{
			Kind:       LiteralEnum,
			Raw:        value,
			EnumType:   enumType,
			EnumMember: enumMember,
		}, nil
	}
	return Literal{}, fmt.Errorf("unsupported C# literal %q", raw)
}

func parseNumericLiteral(raw string) (Literal, bool) {
	value, isFloat := trimNumericSuffix(raw)
	if !hasValidNumericSeparators(value) {
		return Literal{}, false
	}
	value = strings.ReplaceAll(value, "_", "")
	if value == "" {
		return Literal{}, false
	}

	prefixCandidate := strings.TrimPrefix(strings.TrimPrefix(value, "+"), "-")
	isBasePrefixed := strings.HasPrefix(strings.ToLower(prefixCandidate), "0x") ||
		strings.HasPrefix(strings.ToLower(prefixCandidate), "0b")
	if !isBasePrefixed && (isFloat || strings.ContainsAny(value, ".eE")) {
		parsed, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return Literal{}, false
		}
		return Literal{
			Kind:  LiteralFloat,
			Raw:   raw,
			Value: strconv.FormatFloat(parsed, 'g', -1, 64),
		}, true
	}

	integer := new(big.Int)
	base := 10
	if isBasePrefixed {
		base = 0
	}
	if _, ok := integer.SetString(value, base); !ok {
		return Literal{}, false
	}
	return Literal{Kind: LiteralInteger, Raw: raw, Value: integer.String()}, true
}

func hasValidNumericSeparators(value string) bool {
	for i := range value {
		if value[i] != '_' {
			continue
		}
		if i == 0 || i == len(value)-1 || !isASCIIAlphaNumeric(value[i-1]) || !isASCIIAlphaNumeric(value[i+1]) {
			return false
		}
	}
	return true
}

func isASCIIAlphaNumeric(value byte) bool {
	return value >= '0' && value <= '9' || value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z'
}

func trimNumericSuffix(value string) (string, bool) {
	lower := strings.ToLower(value)
	for _, suffix := range []string{"ul", "lu"} {
		if strings.HasSuffix(lower, suffix) {
			return value[:len(value)-len(suffix)], false
		}
	}
	if value == "" {
		return value, false
	}
	prefixCandidate := strings.TrimPrefix(strings.TrimPrefix(lower, "+"), "-")
	if strings.HasPrefix(prefixCandidate, "0x") || strings.HasPrefix(prefixCandidate, "0b") {
		switch lower[len(lower)-1] {
		case 'u', 'l':
			return value[:len(value)-1], false
		default:
			return value, false
		}
	}
	switch lower[len(lower)-1] {
	case 'f', 'd', 'm':
		return value[:len(value)-1], true
	case 'u', 'l':
		return value[:len(value)-1], false
	default:
		return value, false
	}
}

func parseEnumLiteral(value string) (string, string, bool) {
	parts := strings.Split(value, ".")
	if len(parts) < 2 {
		return "", "", false
	}
	for _, part := range parts {
		if !isCSharpIdentifier(part) {
			return "", "", false
		}
	}
	return strings.Join(parts[:len(parts)-1], "."), parts[len(parts)-1], true
}

func isCSharpIdentifier(value string) bool {
	if value == "" {
		return false
	}
	for i, r := range value {
		if r == '_' || unicode.IsLetter(r) || i > 0 && unicode.IsDigit(r) {
			continue
		}
		return false
	}
	return true
}
