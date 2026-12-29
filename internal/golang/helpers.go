package golang

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
)

const (
	goTypeString   = "string"
	goTypeInt8     = "int8"
	goTypeInt16    = "int16"
	goTypeInt32    = "int32"
	goTypeInt64    = "int64"
	goTypeUint16   = "uint16"
	goTypeUint32   = "uint32"
	goTypeUint64   = "uint64"
	goTypeFloat32  = "float32"
	goTypeFloat64  = "float64"
	goTypeByte     = "byte"
	goTypeBool     = "bool"
	goTypeDuration = "time.Duration"
	goLiteralNil   = "nil"

	csTypeInt                          = "int"
	csTypeLong                         = "long"
	csTypeShort                        = "short"
	csTypeSByte                        = "sbyte"
	csTypeUint                         = "uint"
	csTypeUlong                        = "ulong"
	csTypeUshort                       = "ushort"
	csTypeFloat                        = "float"
	csTypeDouble                       = "double"
	csTypeChar                         = "char"
	csTypeCollection                   = "Collection"
	csTypeObservableCollection         = "ObservableCollection"
	csTypeReadOnlyCollection           = "ReadOnlyCollection"
	csTypeReadOnlyObservableCollection = "ReadOnlyObservableCollection"
	csTypeKeyedCollection              = "KeyedCollection"
	csTypeIEnumerable                  = "IEnumerable"
	csTypeIList                        = "IList"
	csTypeICollection                  = "ICollection"
	csTypeIReadOnlyList                = "IReadOnlyList"
	csTypeIReadOnlyCollection          = "IReadOnlyCollection"
	csTypeIDictionary                  = "IDictionary"
	csTypeIReadOnlyDictionary          = "IReadOnlyDictionary"
	csTypeNullable                     = "Nullable"

	unityTypeVector2    = "Vector2"
	unityTypeVector3    = "Vector3"
	unityTypeVector4    = "Vector4"
	unityTypeQuaternion = "Quaternion"
	unityTypeColor      = "Color"
	mxTypeTime          = "MxTime"

	stdImportJSON      = "encoding/json"
	stdImportFmt       = "fmt"
	stdImportStrconv   = "strconv"
	unityTypesFileName = "unity_types.go"
	unionsFileName     = "unions.go"
	decodeFileName     = "decode.go"
)

// DerivePackageName derives a Go package name from a C# namespace or output directory.
func DerivePackageName(namespace, outputDir string) string {
	if namespace != "" {
		parts := strings.Split(namespace, ".")
		return sanitizePackageName(strings.ToLower(parts[len(parts)-1]))
	}

	parts := strings.Split(strings.ReplaceAll(outputDir, "\\", "/"), "/")
	for _, part := range slices.Backward(parts) {
		if part != "" && part != "." {
			return sanitizePackageName(strings.ToLower(part))
		}
	}
	return "main"
}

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
	case mxTypeTime, "time.Time", goTypeDuration,
		unityTypeVector2, unityTypeVector3, unityTypeVector4, unityTypeQuaternion, unityTypeColor:
		return true
	default:
		return false
	}
}

func addImports(destination map[string]bool, imports []string) {
	for _, path := range imports {
		destination[path] = true
	}
}

func importList(imports map[string]bool) []string {
	result := make([]string, 0, len(imports))
	for path := range imports {
		result = append(result, path)
	}
	return result
}

func cloneStringMap(source map[string]string) map[string]string {
	if source == nil {
		return nil
	}
	return maps.Clone(source)
}

func resolveImportName(importPath string, aliases map[string]string) string {
	if alias := aliases[importPath]; alias != "" {
		return alias
	}
	parts := strings.Split(importPath, "/")
	name := parts[len(parts)-1]
	if index := strings.LastIndex(name, "-"); index >= 0 {
		name = name[index+1:]
	}
	return name
}
