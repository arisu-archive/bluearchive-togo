package python

import (
	"regexp"
	"strings"
)

var (
	acronymBoundary             = regexp.MustCompile(`([A-Z]+)([A-Z][a-z])`)
	wordBoundary                = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	invalidPython               = regexp.MustCompile(`[^a-zA-Z0-9_]`)
	pythonDeclarationIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	pythonKeywords              = map[string]bool{
		"and": true, "as": true, "assert": true, "async": true, "await": true,
		"break": true, "case": true, "class": true, "continue": true, "def": true,
		"del": true, "elif": true, "else": true, "except": true, "False": true,
		"finally": true, "for": true, "from": true, "global": true, "if": true,
		"import": true, "in": true, "is": true, "lambda": true, "match": true,
		"None": true, "nonlocal": true, "not": true, "or": true, "pass": true,
		"raise": true, "return": true, "True": true, "try": true, "while": true,
		"with": true, "yield": true,
	}
)

func isPythonDeclarationIdentifier(name string) bool {
	return pythonDeclarationIdentifier.MatchString(name) && !pythonKeywords[name]
}

func toSnake(name string) string {
	name = invalidPython.ReplaceAllString(name, "_")
	name = acronymBoundary.ReplaceAllString(name, `${1}_${2}`)
	name = wordBoundary.ReplaceAllString(name, `${1}_${2}`)
	return strings.ToLower(strings.Trim(name, "_"))
}

func pythonIdentifier(name string) string {
	result := toSnake(name)
	if result == "" {
		result = "field"
	}
	if result[0] >= '0' && result[0] <= '9' {
		result = "field_" + result
	}
	if pythonKeywords[result] {
		result += "_"
	}
	return result
}

func pythonEnumMember(name string) string {
	result := invalidPython.ReplaceAllString(strings.TrimSpace(name), "_")
	if result == "" {
		result = "Value"
	}
	if result[0] >= '0' && result[0] <= '9' {
		result = "Value_" + result
	}
	if pythonKeywords[result] {
		result += "_"
	}
	return result
}
