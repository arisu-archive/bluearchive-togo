package golang

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/schema"
)

type schemaMapper struct {
	schema            *schema.Schema
	namespaceMappings map[string]string
	importAliases     map[string]string
}

const orderedMapImportPath = "github.com/arisu-archive/mapx"

var (
	errEmptyInterface      = errors.New("empty interface")
	errMissingNullableElem = errors.New("map nullable C# type: missing element")
	errMissingArrayElem    = errors.New("map array C# type: missing element")
	errNotNamedDeclaration = errors.New("type expression does not name a declaration")
	schemaValueTypes       = map[string]bool{
		csTypeInt: true, csTypeLong: true, csTypeShort: true, goTypeByte: true, csTypeSByte: true,
		csTypeUint: true, csTypeUlong: true, csTypeUshort: true,
		csTypeFloat: true, csTypeDouble: true, "decimal": true,
		goTypeBool: true, csTypeChar: true,
		"DateTime": true, "System.DateTime": true,
		"TimeSpan": true, "System.TimeSpan": true,
	}
	schemaPrimitiveTypes = map[string]string{
		csTypeInt: goTypeInt32, csTypeLong: goTypeInt64, csTypeShort: goTypeInt16, goTypeByte: goTypeByte, csTypeSByte: goTypeInt8,
		csTypeUint: goTypeUint32, csTypeUlong: goTypeUint64, csTypeUshort: goTypeUint16,
		csTypeFloat: goTypeFloat32, csTypeDouble: goTypeFloat64, "decimal": goTypeFloat64,
		goTypeBool: goTypeBool, goTypeString: goTypeString, csTypeChar: "rune", "object": "any", "void": "",
		"DateTime": mxTypeTime, "System.DateTime": mxTypeTime,
		"TimeSpan": goTypeDuration, "System.TimeSpan": goTypeDuration,
		"UnityEngine.Vector2": unityTypeVector2, unityTypeVector2: unityTypeVector2,
		"UnityEngine.Vector3": unityTypeVector3, unityTypeVector3: unityTypeVector3,
		"UnityEngine.Vector4": unityTypeVector4, unityTypeVector4: unityTypeVector4,
		"UnityEngine.Quaternion": unityTypeQuaternion, unityTypeQuaternion: unityTypeQuaternion,
		"UnityEngine.Color": unityTypeColor, unityTypeColor: unityTypeColor,
	}
)

func newSchemaMapper(
	s *schema.Schema,
	namespaceMappings, importAliases map[string]string,
) *schemaMapper {
	return &schemaMapper{
		schema:            s,
		namespaceMappings: namespaceMappings,
		importAliases:     importAliases,
	}
}

func (m *schemaMapper) mapType(
	expression csharp.TypeExpr,
	scope csharp.Scope,
) (string, []string, error) {
	switch expression.Kind {
	case csharp.TypeNullable:
		if expression.Element == nil {
			return "", nil, errMissingNullableElem
		}
		elementType, imports, err := m.mapType(*expression.Element, scope)
		if err != nil {
			return "", nil, err
		}
		if strings.HasPrefix(elementType, "*") {
			return elementType, imports, nil
		}
		return "*" + elementType, imports, nil
	case csharp.TypeArray:
		if expression.Element == nil {
			return "", nil, errMissingArrayElem
		}
		elementType, imports, err := m.mapType(*expression.Element, scope)
		if err != nil {
			return "", nil, err
		}
		return "[]" + elementType, imports, nil
	case csharp.TypeNamed:
		if len(expression.Arguments) > 0 {
			return m.mapGeneric(expression, scope)
		}
		if goType, ok := schemaPrimitiveTypes[expression.Name]; ok {
			if goType == goTypeDuration {
				return goType, []string{"time"}, nil
			}
			return goType, nil, nil
		}
		return m.mapCustom(expression.Name, scope)
	default:
		return "", nil, fmt.Errorf("map C# type: invalid expression kind %d", expression.Kind)
	}
}

func (m *schemaMapper) mapGeneric(
	expression csharp.TypeExpr,
	scope csharp.Scope,
) (string, []string, error) {
	arguments := expression.Arguments
	switch expression.Name {
	case "List", csTypeIEnumerable, csTypeIList, csTypeICollection, csTypeIReadOnlyList, csTypeIReadOnlyCollection,
		csTypeCollection, csTypeObservableCollection, csTypeReadOnlyCollection, csTypeReadOnlyObservableCollection:
		if err := requireTypeArguments(expression.Name, arguments, 1); err != nil {
			return "", nil, err
		}
		element, imports, err := m.mapType(arguments[0], scope)
		return "[]" + element, imports, err
	case csTypeKeyedCollection:
		if err := requireTypeArguments(expression.Name, arguments, 2); err != nil {
			return "", nil, err
		}
		element, imports, err := m.mapType(arguments[1], scope)
		return "[]" + element, imports, err
	case "Dictionary", csTypeIDictionary, csTypeIReadOnlyDictionary:
		return m.mapDictionary(expression.Name, arguments, scope)
	case "KeyValuePair":
		return m.mapKeyValuePair(arguments, scope)
	case csTypeNullable:
		if err := requireTypeArguments(expression.Name, arguments, 1); err != nil {
			return "", nil, err
		}
		element, imports, err := m.mapType(arguments[0], scope)
		if err != nil || strings.HasPrefix(element, "*") {
			return element, imports, err
		}
		return "*" + element, imports, nil
	case "TypedJsonWrapper":
		if err := requireTypeArguments(expression.Name, arguments, 1); err != nil {
			return "", nil, err
		}
		return m.mapType(arguments[0], scope)
	case "Tuple", "ValueTuple":
		return m.mapTuple(expression.Name, arguments, scope)
	default:
		return m.mapCustom(expression.Name, scope)
	}
}

func (m *schemaMapper) mapDictionary(
	name string,
	arguments []csharp.TypeExpr,
	scope csharp.Scope,
) (string, []string, error) {
	if err := requireTypeArguments(name, arguments, 2); err != nil {
		return "", nil, err
	}

	keyType := goTypeString
	var keyImports []string
	if !m.isEnum(arguments[0], scope) {
		var err error
		keyType, keyImports, err = m.mapType(arguments[0], scope)
		if err != nil {
			return "", nil, fmt.Errorf("map %s key type: %w", name, err)
		}
	}
	valueType, valueImports, err := m.mapType(arguments[1], scope)
	if err != nil {
		return "", nil, fmt.Errorf("map %s value type: %w", name, err)
	}
	imports := slices.Concat(keyImports, valueImports, []string{orderedMapImportPath})
	return fmt.Sprintf("*mapx.OrderedMap[%s, %s]", keyType, valueType), imports, nil
}

func (m *schemaMapper) mapKeyValuePair(
	arguments []csharp.TypeExpr,
	scope csharp.Scope,
) (string, []string, error) {
	if err := requireTypeArguments("KeyValuePair", arguments, 2); err != nil {
		return "", nil, err
	}
	keyType, keyImports, err := m.mapType(arguments[0], scope)
	if err != nil {
		return "", nil, err
	}
	valueType, valueImports, err := m.mapType(arguments[1], scope)
	if err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("struct { Key %s; Value %s }", keyType, valueType), append(keyImports, valueImports...), nil
}

func (m *schemaMapper) mapTuple(
	name string,
	arguments []csharp.TypeExpr,
	scope csharp.Scope,
) (string, []string, error) {
	if len(arguments) == 0 {
		return "", nil, fmt.Errorf("%s requires at least 1 type argument", name)
	}
	fields := make([]string, len(arguments))
	var imports []string
	for i, argument := range arguments {
		fieldType, fieldImports, err := m.mapType(argument, scope)
		if err != nil {
			return "", nil, fmt.Errorf("map %s type argument %d: %w", name, i+1, err)
		}
		fields[i] = fmt.Sprintf("Item%d %s", i+1, fieldType)
		imports = append(imports, fieldImports...)
	}
	return "struct { " + strings.Join(fields, "; ") + " }", imports, nil
}

func (m *schemaMapper) mapCustom(
	name string,
	scope csharp.Scope,
) (string, []string, error) {
	if csharp.IsGenericTypeParameter(name) {
		return "", nil, fmt.Errorf("generic type parameter %q cannot be resolved without concrete type", name)
	}
	if definition, ok := m.schema.Lookup(name); ok {
		return m.mapCustomDefinition(definition)
	}
	definition, err := m.schema.Resolve(name, scope, m.namespaceMappings)
	if err != nil {
		return "", nil, fmt.Errorf("type %q not found: %w", name, err)
	}
	return m.mapCustomDefinition(definition)
}

func (m *schemaMapper) mapCustomDefinition(definition *schema.TypeDefinition) (string, []string, error) {
	if definition.IsInterface && !definition.HasSerializableMembers {
		return "", nil, errEmptyInterface
	}
	return m.mapDefinition(definition)
}

func (m *schemaMapper) mapDefinition(definition *schema.TypeDefinition) (string, []string, error) {
	goName := definition.Name
	var imports []string
	if importPath, ok := m.namespaceMappings[definition.Namespace]; ok {
		goName = resolveImportName(importPath, m.importAliases) + "." + definition.Name
		imports = []string{importPath}
	}
	if isReferenceDefinition(definition) {
		goName = "*" + goName
	}
	return goName, imports, nil
}

func (m *schemaMapper) lookup(
	expression csharp.TypeExpr,
	scope csharp.Scope,
) (*schema.TypeDefinition, error) {
	if expression.Kind != csharp.TypeNamed || len(expression.Arguments) > 0 {
		return nil, errNotNamedDeclaration
	}
	def, err := m.schema.Resolve(expression.Name, scope, m.namespaceMappings)
	if err != nil {
		return nil, fmt.Errorf("resolve %q: %w", expression.Name, err)
	}
	return def, nil
}

func (m *schemaMapper) isEnum(
	expression csharp.TypeExpr,
	scope csharp.Scope,
) bool {
	if expression.Kind != csharp.TypeNamed || len(expression.Arguments) > 0 {
		return false
	}
	if _, ok := schemaPrimitiveTypes[expression.Name]; ok || csharp.IsGenericTypeParameter(expression.Name) {
		return false
	}
	definition, err := m.schema.Resolve(expression.Name, scope, m.namespaceMappings)
	return err == nil && definition.IsEnum
}

func (m *schemaMapper) isAbstract(expression csharp.TypeExpr, scope csharp.Scope) bool {
	definition, err := m.lookup(expression, scope)
	return err == nil && definition.IsAbstract
}

func (m *schemaMapper) shouldApplyOmit(expression csharp.TypeExpr, scope csharp.Scope) bool {
	if expression.Kind == csharp.TypeNullable {
		return true
	}
	if expression.Kind == csharp.TypeNamed && expression.Name == csTypeNullable && len(expression.Arguments) == 1 {
		return true
	}
	if expression.Kind != csharp.TypeNamed || len(expression.Arguments) > 0 {
		return false
	}
	if schemaValueTypes[expression.Name] || expression.Name == goTypeString || expression.Name == "object" {
		return true
	}
	definition, err := m.schema.Resolve(expression.Name, scope, m.namespaceMappings)
	if err != nil {
		return false
	}
	return definition.IsEnum || isReferenceDefinition(definition)
}

func isReferenceDefinition(definition *schema.TypeDefinition) bool {
	return !definition.IsEnum && !definition.IsInterface && !definition.IsAbstract && !definition.IsCollectionSubclass
}

func requireTypeArguments(name string, arguments []csharp.TypeExpr, want int) error {
	if len(arguments) != want {
		return fmt.Errorf("expected %d type arguments for %s, got %d", want, name, len(arguments))
	}
	return nil
}
