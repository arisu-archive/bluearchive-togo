package golang

import (
	"fmt"
	"slices"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/schema"
)

var memoryPackPrimitiveTypes = map[string]string{
	goTypeBool: goTypeBool, "System.Boolean": goTypeBool,
	goTypeByte: goTypeByte, "System.Byte": goTypeByte,
	csTypeSByte: goTypeInt8, "System.SByte": goTypeInt8,
	csTypeShort: goTypeInt16, "System.Int16": goTypeInt16,
	csTypeUshort: goTypeUint16, "System.UInt16": goTypeUint16,
	csTypeInt: goTypeInt32, "System.Int32": goTypeInt32,
	csTypeUint: goTypeUint32, "System.UInt32": goTypeUint32,
	csTypeLong: goTypeInt64, "System.Int64": goTypeInt64,
	csTypeUlong: goTypeUint64, "System.UInt64": goTypeUint64,
	csTypeFloat: goTypeFloat32, "System.Single": goTypeFloat32,
	csTypeDouble: goTypeFloat64, "System.Double": goTypeFloat64,
	csTypeChar: goTypeUint16, "System.Char": goTypeUint16,
	goTypeString: "*string", "System.String": "*string",
	"UnityEngine.Vector2": unityTypeVector2, unityTypeVector2: unityTypeVector2,
	"UnityEngine.Vector3": unityTypeVector3, unityTypeVector3: unityTypeVector3,
	"UnityEngine.Vector4": unityTypeVector4, unityTypeVector4: unityTypeVector4,
	"UnityEngine.Quaternion": unityTypeQuaternion, unityTypeQuaternion: unityTypeQuaternion,
	"UnityEngine.Color": unityTypeColor, unityTypeColor: unityTypeColor,
}

func (c *memoryPackContext) mapElement(
	expression csharp.TypeExpr,
	scope csharp.Scope,
) (string, []string, error) {
	if def, ok := c.resolveOpaqueElement(expression, scope); ok {
		if err := c.registerOpaqueMarker(def, def.QualifiedName()); err != nil {
			return "", nil, err
		}
		return def.Name, nil, nil
	}
	return c.mapType(expression, scope)
}

func (c *memoryPackContext) resolveOpaqueElement(
	expression csharp.TypeExpr,
	scope csharp.Scope,
) (*schema.TypeDefinition, bool) {
	if expression.Kind != csharp.TypeNamed || len(expression.Arguments) > 0 {
		return nil, false
	}
	if _, isPrimitive := memoryPackPrimitiveTypes[expression.Name]; isPrimitive || csharp.IsGenericTypeParameter(expression.Name) {
		return nil, false
	}
	def, err := c.schema.Resolve(expression.Name, scope, c.namespaceMappings)
	if err != nil {
		return nil, false
	}
	if _, mapped := c.namespaceMappings[def.Namespace]; mapped {
		return nil, false
	}
	if _, selected := c.declByKey[def.QualifiedName()]; selected || !def.IsMemoryPackOpaque {
		return nil, false
	}
	return def, true
}

func (c *memoryPackContext) registerOpaqueMarker(def *schema.TypeDefinition, key string) error {
	if refBy, usedAsBase := c.baseTypeRefs[key]; usedAsBase {
		return fmt.Errorf(
			"abstract or interface type %s has no [MemoryPackUnion] attributes (used as base of %s)",
			key,
			refBy,
		)
	}
	if refBy, usedAsBase := c.schema.SelectedBaseReferrer(key); usedAsBase {
		return fmt.Errorf(
			"abstract or interface type %s has no [MemoryPackUnion] attributes (used as base of %s)",
			key,
			refBy,
		)
	}
	if prev, dup := c.packageIdents[def.Name]; dup && prev != key {
		return fmt.Errorf("duplicate Go type name %q across %s and %s", def.Name, prev, key)
	}
	lowerFile := strings.ToLower(def.Name + ".go")
	if prev, dup := c.emittedFilesLower[lowerFile]; dup && prev != key {
		return fmt.Errorf("case-insensitive Go filename collision %q across %s and %s", def.Name+".go", prev, key)
	}
	c.packageIdents[def.Name] = key
	c.emittedFilesLower[lowerFile] = key
	c.opaqueMarkers[key] = def
	return nil
}

func (c *memoryPackContext) mapType(
	expression csharp.TypeExpr,
	scope csharp.Scope,
) (string, []string, error) {
	switch expression.Kind {
	case csharp.TypeNullable:
		if expression.Element == nil {
			return "", nil, errMissingNullableElem
		}
		elementType, imports, err := c.mapType(*expression.Element, scope)
		if err != nil {
			return "", nil, err
		}
		if isNullableGoType(elementType) {
			return elementType, imports, nil
		}
		return "*" + elementType, imports, nil
	case csharp.TypeArray:
		if expression.Element == nil {
			return "", nil, errMissingArrayElem
		}
		elementType, imports, err := c.mapElement(*expression.Element, scope)
		if err != nil {
			return "", nil, err
		}
		return "[]" + elementType, imports, nil
	case csharp.TypeNamed:
		if len(expression.Arguments) > 0 {
			return c.mapGeneric(expression, scope)
		}
		if goType, ok := memoryPackPrimitiveTypes[expression.Name]; ok {
			return goType, nil, nil
		}
		return c.mapCustom(expression.Name, scope)
	default:
		return "", nil, fmt.Errorf("map C# type: invalid expression kind %d", expression.Kind)
	}
}

func (c *memoryPackContext) mapGeneric(
	expression csharp.TypeExpr,
	scope csharp.Scope,
) (string, []string, error) {
	args := expression.Arguments
	switch expression.Name {
	case "List", csTypeIEnumerable, csTypeIList, csTypeICollection, csTypeIReadOnlyList, csTypeIReadOnlyCollection,
		csTypeCollection, csTypeObservableCollection, csTypeReadOnlyCollection, csTypeReadOnlyObservableCollection,
		"HashSet", "ISet":
		if err := requireTypeArguments(expression.Name, args, 1); err != nil {
			return "", nil, err
		}
		elem, imports, err := c.mapElement(args[0], scope)
		if err != nil {
			return "", nil, err
		}
		return "[]" + elem, imports, nil
	case csTypeKeyedCollection:
		if err := requireTypeArguments(expression.Name, args, 2); err != nil {
			return "", nil, err
		}
		elem, imports, err := c.mapElement(args[1], scope)
		if err != nil {
			return "", nil, err
		}
		return "[]" + elem, imports, nil
	case "Dictionary", csTypeIDictionary, csTypeIReadOnlyDictionary:
		return c.mapDictionary(expression.Name, args, scope)
	case csTypeNullable, "System.Nullable":
		if err := requireTypeArguments(expression.Name, args, 1); err != nil {
			return "", nil, err
		}
		elem, imports, err := c.mapType(args[0], scope)
		if err != nil {
			return "", nil, err
		}
		if isNullableGoType(elem) {
			return elem, imports, nil
		}
		return "*" + elem, imports, nil
	default:
		return "", nil, fmt.Errorf("unsupported generic type %q", expression.String())
	}
}

func (c *memoryPackContext) mapDictionary(
	name string,
	args []csharp.TypeExpr,
	scope csharp.Scope,
) (string, []string, error) {
	if err := requireTypeArguments(name, args, 2); err != nil {
		return "", nil, err
	}
	var (
		keyType    string
		keyImports []string
		err        error
	)
	if args[0].Kind == csharp.TypeNamed && len(args[0].Arguments) == 0 && (args[0].Name == goTypeString || args[0].Name == "System.String") {
		// C# Dictionary keys cannot be null; Go map[string]V matches MemoryPack map encoding.
		keyType = goTypeString
	} else {
		keyType, keyImports, err = c.mapElement(args[0], scope)
		if err != nil {
			return "", nil, fmt.Errorf("map %s key type: %w", name, err)
		}
	}
	valType, valImports, err := c.mapElement(args[1], scope)
	if err != nil {
		return "", nil, fmt.Errorf("map %s value type: %w", name, err)
	}
	return fmt.Sprintf("map[%s]%s", keyType, valType), slices.Concat(keyImports, valImports), nil
}

func (c *memoryPackContext) mapCustom(
	name string,
	scope csharp.Scope,
) (string, []string, error) {
	if csharp.IsGenericTypeParameter(name) {
		return "", nil, fmt.Errorf("generic type parameter %q cannot be resolved without concrete type", name)
	}
	def, err := c.schema.Resolve(name, scope, c.namespaceMappings)
	if err != nil {
		return "", nil, fmt.Errorf("unresolved type %q: %w", name, err)
	}

	if importPath, mapped := c.namespaceMappings[def.Namespace]; mapped {
		goName := resolveImportName(importPath, c.importAliases) + "." + def.Name
		if !def.IsEnum && !def.IsStruct && !def.IsInterface && !def.IsCollectionSubclass {
			goName = "*" + goName
		}
		return goName, []string{importPath}, nil
	}

	decl, selected := c.declByKey[def.QualifiedName()]
	if !selected {
		return "", nil, fmt.Errorf("unresolved type %s (not in selected schema or --map)", def.QualifiedName())
	}

	switch {
	case decl.IsEnum, decl.IsStruct, c.isUnion(decl), isMemoryPackCollectionDecl(decl):
		return decl.Name, nil, nil
	case decl.IsAbstract || decl.IsInterface:
		return "", nil, fmt.Errorf("abstract or interface type %s has no [MemoryPackUnion] attributes", decl.QualifiedName())
	default:
		return "*" + decl.Name, nil, nil
	}
}

func isNullableGoType(goType string) bool {
	return strings.HasPrefix(goType, "*") || strings.HasPrefix(goType, "[]") || strings.HasPrefix(goType, "map[")
}

func isMemoryPackCollectionDecl(decl *schema.Declaration) bool {
	if decl.MemoryPackGenerateType == csTypeCollection {
		return true
	}
	for _, base := range decl.BaseTypes {
		if base.Kind != csharp.TypeNamed {
			continue
		}
		switch base.Name {
		case csTypeKeyedCollection:
			if len(base.Arguments) == 2 {
				return true
			}
		case csTypeCollection, csTypeObservableCollection, csTypeReadOnlyCollection, csTypeReadOnlyObservableCollection:
			if len(base.Arguments) == 1 {
				return true
			}
		}
	}
	return false
}

func isMemoryPackFrameworkBase(name string) bool {
	switch csharp.ShortName(name) {
	case "IMemoryPackable", "IMemoryPackFormatterRegister",
		"IComparable", "IEquatable", "ICloneable", "IDisposable",
		"IFormattable", "ISerializable",
		csTypeIEnumerable, csTypeIList, csTypeICollection, csTypeIDictionary,
		csTypeIReadOnlyList, csTypeIReadOnlyCollection, csTypeIReadOnlyDictionary, "ISet",
		"IObservable", "IObserver", "IProgress":
		return true
	default:
		return false
	}
}
