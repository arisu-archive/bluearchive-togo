package parser

import (
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
)

type jsonPropertyArgs struct {
	name            *string
	nullHandling    string
	defaultHandling string
}

func parseJsonPropertyArgs(arg string) jsonPropertyArgs {
	var parsed jsonPropertyArgs
	for _, chunk := range splitTopLevelCommas(arg) {
		chunk = strings.TrimSpace(chunk)
		if chunk == "" {
			continue
		}
		if chunk[0] == '"' {
			if s, ok := decodeCSStringLiteral(chunk); ok {
				parsed.name = &s
			}
			continue
		}
		rawKey, rawVal, ok := strings.Cut(chunk, "=")
		if !ok {
			continue
		}
		key := strings.TrimSpace(rawKey)
		val := strings.TrimSpace(rawVal)
		switch key {
		case "PropertyName":
			if s, ok := decodeCSStringLiteral(val); ok {
				parsed.name = &s
			}
		case "NullValueHandling":
			parsed.nullHandling = stripEnumQualifier(val)
		case "DefaultValueHandling":
			parsed.defaultHandling = stripEnumQualifier(val)
		}
	}
	return parsed
}

func splitTopLevelCommas(text string) []string {
	var parts []string
	depth := 0
	inStr := byte(0)
	start := 0
	for i := 0; i < len(text); i++ {
		c := text[i]
		if inStr != 0 {
			if c == '\\' && i+1 < len(text) {
				i++
				continue
			}
			if c == inStr {
				inStr = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			inStr = c
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, text[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, text[start:])
	return parts
}

func decodeCSStringLiteral(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return "", false
	}
	body := s[1 : len(s)-1]
	var b strings.Builder
	b.Grow(len(body))
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c != '\\' || i+1 >= len(body) {
			b.WriteByte(c)
			continue
		}
		i++
		switch body[i] {
		case '"':
			b.WriteByte('"')
		case '\\':
			b.WriteByte('\\')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case '0':
			b.WriteByte(0)
		default:
			b.WriteByte('\\')
			b.WriteByte(body[i])
		}
	}
	return b.String(), true
}

func stripEnumQualifier(s string) string {
	return csharp.ShortName(s)
}
