package golang

import (
	"fmt"
	"strings"
	"unicode"
)

func toExportedName(name string) string {
	runes := []rune(name)
	if len(runes) == 0 {
		return ""
	}
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

func shouldSkipBaseType(goType string) bool {
	return strings.HasPrefix(goType, "map[") || strings.HasPrefix(goType, "[]")
}

// DerivePackageName derives a Go package name from a C# namespace or output directory.
func DerivePackageName(namespace, outputDir string) string {
	if namespace != "" {
		parts := strings.Split(namespace, ".")
		return sanitizePackageName(strings.ToLower(parts[len(parts)-1]))
	}

	parts := strings.Split(strings.ReplaceAll(outputDir, "\\", "/"), "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if parts[i] != "" && parts[i] != "." {
			return sanitizePackageName(strings.ToLower(parts[i]))
		}
	}
	return "main"
}

func sanitizePackageName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, name)
	if name != "" && unicode.IsDigit([]rune(name)[0]) {
		name = "pkg" + name
	}
	if name == "" {
		return "main"
	}
	return name
}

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

func isOmitEmptyNoOpType(goType string) bool {
	switch goType {
	case "MxTime", "time.Time", "time.Duration",
		"Vector2", "Vector3", "Vector4", "Quaternion", "Color":
		return true
	default:
		return false
	}
}
