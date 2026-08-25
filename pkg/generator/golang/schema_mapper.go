package golang

import (
	"errors"
	"fmt"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

const orderedMapImportPath = "github.com/arisu-archive/mapx"

var errEmptyInterface = errors.New("empty interface")

type schemaMapper struct {
	schema            *types.Schema
	namespaceMappings map[string]string
	importAliases     map[string]string
}

func newSchemaMapper(
	schema *types.Schema,
	namespaceMappings map[string]string,
	importAliases map[string]string,
) *schemaMapper {
	return &schemaMapper{
		schema:            schema,
		namespaceMappings: namespaceMappings,
		importAliases:     importAliases,
	}
}

func (m *schemaMapper) mapType(
	expression types.TypeExpr,
	currentNamespace string,
	currentClass string,
) (string, []string, error) {
	switch expression.Kind {
	case types.TypeNullable:
		if expression.Element == nil {
			return "", nil, fmt.Errorf("map nullable C# type: missing element")
		}
		elementType, imports, err := m.mapType(*expression.Element, currentNamespace, currentClass)
		if err != nil {
			return "", nil, err
		}
		if strings.HasPrefix(elementType, "*") {
			return elementType, imports, nil
		}
		return "*" + elementType, imports, nil
	case types.TypeArray:
		if expression.Element == nil {
			return "", nil, fmt.Errorf("map array C# type: missing element")
		}
		elementType, imports, err := m.mapType(*expression.Element, currentNamespace, currentClass)
		if err != nil {
			return "", nil, err
		}
		return "[]" + elementType, imports, nil
	case types.TypeNamed:
		if len(expression.Arguments) > 0 {
			return m.mapGeneric(expression, currentNamespace, currentClass)
		}
		if goType, ok := schemaPrimitiveTypes[expression.Name]; ok {
			if goType == "time.Duration" {
				return goType, []string{"time"}, nil
			}
			return goType, nil, nil
		}
		return m.mapCustom(expression.Name, currentNamespace, currentClass)
	default:
		return "", nil, fmt.Errorf("map C# type: invalid expression kind %d", expression.Kind)
	}
}

func (m *schemaMapper) mapGeneric(
	expression types.TypeExpr,
	currentNamespace string,
	currentClass string,
) (string, []string, error) {
	arguments := expression.Arguments
	switch expression.Name {
	case "List", "IEnumerable", "IList", "ICollection", "IReadOnlyList", "IReadOnlyCollection",
		"Collection", "ObservableCollection", "ReadOnlyCollection", "ReadOnlyObservableCollection":
		if err := requireTypeArguments(expression.Name, arguments, 1); err != nil {
			return "", nil, err
		}
		element, imports, err := m.mapType(arguments[0], currentNamespace, currentClass)
		return "[]" + element, imports, err
	case "KeyedCollection":
		if err := requireTypeArguments(expression.Name, arguments, 2); err != nil {
			return "", nil, err
		}
		element, imports, err := m.mapType(arguments[1], currentNamespace, currentClass)
		return "[]" + element, imports, err
	case "Dictionary", "IDictionary", "IReadOnlyDictionary":
		return m.mapDictionary(expression.Name, arguments, currentNamespace, currentClass)
	case "KeyValuePair":
		return m.mapKeyValuePair(arguments, currentNamespace, currentClass)
	case "Nullable":
		if err := requireTypeArguments(expression.Name, arguments, 1); err != nil {
			return "", nil, err
		}
		element, imports, err := m.mapType(arguments[0], currentNamespace, currentClass)
		if err != nil || strings.HasPrefix(element, "*") {
			return element, imports, err
		}
		return "*" + element, imports, nil
	case "TypedJsonWrapper":
		if err := requireTypeArguments(expression.Name, arguments, 1); err != nil {
			return "", nil, err
		}
		return m.mapType(arguments[0], currentNamespace, currentClass)
	case "Tuple", "ValueTuple":
		return m.mapTuple(expression.Name, arguments, currentNamespace, currentClass)
	default:
		return m.mapCustom(expression.Name, currentNamespace, currentClass)
	}
}

func (m *schemaMapper) mapDictionary(
	name string,
	arguments []types.TypeExpr,
	currentNamespace string,
	currentClass string,
) (string, []string, error) {
	if err := requireTypeArguments(name, arguments, 2); err != nil {
		return "", nil, err
	}

	keyType := "string"
	var keyImports []string
	if !m.isEnum(arguments[0], currentNamespace, currentClass) {
		var err error
		keyType, keyImports, err = m.mapType(arguments[0], currentNamespace, currentClass)
		if err != nil {
			return "", nil, fmt.Errorf("map %s key type: %w", name, err)
		}
	}
	valueType, valueImports, err := m.mapType(arguments[1], currentNamespace, currentClass)
	if err != nil {
		return "", nil, fmt.Errorf("map %s value type: %w", name, err)
	}
	imports := append(keyImports, valueImports...)
	imports = append(imports, orderedMapImportPath)
	return fmt.Sprintf("*mapx.OrderedMap[%s, %s]", keyType, valueType), imports, nil
}

func (m *schemaMapper) mapKeyValuePair(
	arguments []types.TypeExpr,
	currentNamespace string,
	currentClass string,
) (string, []string, error) {
	if err := requireTypeArguments("KeyValuePair", arguments, 2); err != nil {
		return "", nil, err
	}
	keyType, keyImports, err := m.mapType(arguments[0], currentNamespace, currentClass)
	if err != nil {
		return "", nil, err
	}
	valueType, valueImports, err := m.mapType(arguments[1], currentNamespace, currentClass)
	if err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("struct { Key %s; Value %s }", keyType, valueType), append(keyImports, valueImports...), nil
}

func (m *schemaMapper) mapTuple(
	name string,
	arguments []types.TypeExpr,
	currentNamespace string,
	currentClass string,
) (string, []string, error) {
	if len(arguments) == 0 {
		return "", nil, fmt.Errorf("%s requires at least 1 type argument", name)
	}
	fields := make([]string, len(arguments))
	var imports []string
	for i, argument := range arguments {
		fieldType, fieldImports, err := m.mapType(argument, currentNamespace, currentClass)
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
	currentNamespace string,
	currentClass string,
) (string, []string, error) {
	if isGenericTypeParameter(name) {
		return "", nil, fmt.Errorf("generic type parameter %q cannot be resolved without concrete type", name)
	}
	if definition, ok := m.schema.Lookup(name); ok {
		return m.mapCustomDefinition(definition)
	}
	if currentClass != "" {
		nested := currentClass + "_" + name
		if definition, err := m.schema.LookupByNameWithMappings(
			nested,
			currentNamespace,
			m.namespaceMappings,
		); err == nil {
			return m.mapCustomDefinition(definition)
		}
	}
	definition, err := m.schema.LookupByNameWithMappings(name, currentNamespace, m.namespaceMappings)
	if err != nil {
		return "", nil, fmt.Errorf("type %q not found: %w", name, err)
	}
	return m.mapCustomDefinition(definition)
}

func (m *schemaMapper) mapCustomDefinition(definition *types.TypeDefinition) (string, []string, error) {
	if definition.IsInterface && !definition.HasSerializableMembers {
		return "", nil, errEmptyInterface
	}
	return m.mapDefinition(definition)
}

func (m *schemaMapper) mapDefinition(definition *types.TypeDefinition) (string, []string, error) {
	goName := definition.Name
	var imports []string
	if importPath, ok := m.namespaceMappings[definition.Namespace]; ok {
		goName = m.importName(importPath) + "." + definition.Name
		imports = []string{importPath}
	}
	if isReferenceDefinition(definition) {
		goName = "*" + goName
	}
	return goName, imports, nil
}

func (m *schemaMapper) lookup(
	expression types.TypeExpr,
	currentNamespace string,
) (*types.TypeDefinition, error) {
	if expression.Kind != types.TypeNamed || len(expression.Arguments) > 0 {
		return nil, fmt.Errorf("type expression does not name a declaration")
	}
	return m.schema.LookupByNameWithMappings(expression.Name, currentNamespace, m.namespaceMappings)
}

func (m *schemaMapper) isEnum(
	expression types.TypeExpr,
	currentNamespace string,
	currentClass string,
) bool {
	if expression.Kind != types.TypeNamed || len(expression.Arguments) > 0 {
		return false
	}
	if _, ok := schemaPrimitiveTypes[expression.Name]; ok || isGenericTypeParameter(expression.Name) {
		return false
	}
	if currentClass != "" {
		if definition, err := m.schema.LookupByNameWithMappings(
			currentClass+"_"+expression.Name,
			currentNamespace,
			m.namespaceMappings,
		); err == nil {
			return definition.IsEnum
		}
	}
	definition, err := m.schema.LookupByNameWithMappings(
		expression.Name,
		currentNamespace,
		m.namespaceMappings,
	)
	return err == nil && definition.IsEnum
}

func (m *schemaMapper) isAbstract(expression types.TypeExpr, currentNamespace string) bool {
	definition, err := m.lookup(expression, currentNamespace)
	return err == nil && definition.IsAbstract
}

func (m *schemaMapper) shouldApplyOmit(expression types.TypeExpr, currentNamespace string) bool {
	if expression.Kind == types.TypeNullable {
		return true
	}
	if expression.Kind == types.TypeNamed && expression.Name == "Nullable" && len(expression.Arguments) == 1 {
		return true
	}
	if expression.Kind != types.TypeNamed || len(expression.Arguments) > 0 {
		return false
	}
	if schemaValueTypes[expression.Name] || expression.Name == "string" || expression.Name == "object" {
		return true
	}
	definition, err := m.schema.LookupByNameWithMappings(expression.Name, currentNamespace, m.namespaceMappings)
	if err != nil {
		return false
	}
	return definition.IsEnum || isReferenceDefinition(definition)
}

func (m *schemaMapper) importName(importPath string) string {
	if alias := m.importAliases[importPath]; alias != "" {
		return alias
	}
	parts := strings.Split(importPath, "/")
	name := parts[len(parts)-1]
	if index := strings.LastIndex(name, "-"); index >= 0 {
		name = name[index+1:]
	}
	return name
}

func isReferenceDefinition(definition *types.TypeDefinition) bool {
	return !definition.IsEnum && !definition.IsInterface && !definition.IsAbstract && !definition.IsCollectionSubclass
}

func isGenericTypeParameter(name string) bool {
	if len(name) == 1 && name[0] >= 'A' && name[0] <= 'Z' {
		return true
	}
	switch name {
	case "TKey", "TValue", "TResult", "TSource", "TElement":
		return true
	default:
		return false
	}
}

func requireTypeArguments(name string, arguments []types.TypeExpr, want int) error {
	if len(arguments) != want {
		return fmt.Errorf("expected %d type arguments for %s, got %d", want, name, len(arguments))
	}
	return nil
}

var schemaValueTypes = map[string]bool{
	"int": true, "long": true, "short": true, "byte": true, "sbyte": true,
	"uint": true, "ulong": true, "ushort": true,
	"float": true, "double": true, "decimal": true,
	"bool": true, "char": true,
	"DateTime": true, "System.DateTime": true,
	"TimeSpan": true, "System.TimeSpan": true,
}

var schemaPrimitiveTypes = map[string]string{
	"int": "int32", "long": "int64", "short": "int16", "byte": "byte", "sbyte": "int8",
	"uint": "uint32", "ulong": "uint64", "ushort": "uint16",
	"float": "float32", "double": "float64", "decimal": "float64",
	"bool": "bool", "string": "string", "char": "rune", "object": "any", "void": "",
	"DateTime": "MxTime", "System.DateTime": "MxTime",
	"TimeSpan": "time.Duration", "System.TimeSpan": "time.Duration",
	"UnityEngine.Vector2": "Vector2", "Vector2": "Vector2",
	"UnityEngine.Vector3": "Vector3", "Vector3": "Vector3",
	"UnityEngine.Vector4": "Vector4", "Vector4": "Vector4",
	"UnityEngine.Quaternion": "Quaternion", "Quaternion": "Quaternion",
	"UnityEngine.Color": "Color", "Color": "Color",
}
