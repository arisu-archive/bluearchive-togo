package csharp

import (
	"slices"
	"strings"
)

var (
	infraNamespaces = []string{
		"MemoryPack",
		"System",
		"Microsoft",
		"Newtonsoft.Json",
		"UnityEngine.Events",
		"Vuplex",
		"UnityEngine.UI",
		"UnityEngine.Rendering",
		"System.Type",
	}

	commonGenericParams = []string{
		"TKey", "TValue", "TResult", "TSource", "TElement", "TItem",
	}
)

// IsPrimitiveType reports whether name is a built-in C# primitive or DateTime type.
func IsPrimitiveType(name string) bool {
	switch name {
	case "int", "long", "short", "byte",
		"sbyte", "uint", "ulong", "ushort",
		"float", "double", "decimal",
		"bool", "string", "char",
		"object", "void", "DateTime":
		return true
	default:
		return false
	}
}

// IsUnmanagedPrimitiveType reports whether name is a C# unmanaged primitive type.
func IsUnmanagedPrimitiveType(name string) bool {
	switch name {
	case "bool", "System.Boolean",
		"byte", "System.Byte",
		"sbyte", "System.SByte",
		"short", "System.Int16",
		"ushort", "System.UInt16",
		"int", "System.Int32",
		"uint", "System.UInt32",
		"long", "System.Int64",
		"ulong", "System.UInt64",
		"float", "System.Single",
		"double", "System.Double",
		"char", "System.Char":
		return true
	default:
		return false
	}
}

// IsUnityBuiltinType reports whether name is one of the built-in UnityEngine math structs.
func IsUnityBuiltinType(name string) bool {
	switch name {
	case "Vector2", "UnityEngine.Vector2",
		"Vector3", "UnityEngine.Vector3",
		"Vector4", "UnityEngine.Vector4",
		"Quaternion", "UnityEngine.Quaternion",
		"Color", "UnityEngine.Color":
		return true
	default:
		return false
	}
}

// IsGenericCollectionType reports whether name is a .NET generic collection or wrapper type.
func IsGenericCollectionType(name string) bool {
	switch name {
	case "List", "Dictionary", "IEnumerable",
		"IList", "ICollection", "IDictionary",
		"Nullable", "TypedJsonWrapper", "ValueTuple", "Tuple",
		"KeyValuePair", "IReadOnlyList", "IReadOnlyDictionary",
		"IReadOnlyCollection", "HashSet", "ISet",
		"IEqualityComparer", "IComparer", "Comparer",
		"EqualityComparer", "IEnumerator", "IAsyncEnumerable":
		return true
	default:
		return false
	}
}

// IsMemoryPackCollectionGeneric reports whether name is a collection generic whose
// element type may be an opaque MemoryPack abstract class or interface.
func IsMemoryPackCollectionGeneric(name string) bool {
	switch name {
	case "List", "IEnumerable", "IList", "ICollection", "IReadOnlyList", "IReadOnlyCollection",
		"Collection", "ObservableCollection", "ReadOnlyCollection", "ReadOnlyObservableCollection",
		"HashSet", "ISet", "KeyedCollection",
		"Dictionary", "IDictionary", "IReadOnlyDictionary":
		return true
	default:
		return false
	}
}

// IsGenericTypeParameter reports whether name looks like an unbound C# generic parameter.
func IsGenericTypeParameter(name string) bool {
	if len(name) == 1 && name[0] >= 'A' && name[0] <= 'Z' {
		return true
	}
	return slices.Contains(commonGenericParams, name)
}

// IsInfrastructureNamespace reports whether namespace belongs to a framework
// or runtime namespace that should never be emitted as generated models.
func IsInfrastructureNamespace(namespace string) bool {
	for _, infra := range infraNamespaces {
		if namespace == infra || strings.HasPrefix(namespace, infra+".") {
			return true
		}
	}
	return false
}

// DirectlyExtends reports whether class lists parentName as a direct base type.
func DirectlyExtends(class *ClassInfo, parentName string) bool {
	for _, base := range class.BaseTypes {
		expression, err := ParseTypeExpr(base)
		if err == nil && expression.Kind == TypeNamed && expression.Name == parentName {
			return true
		}
	}
	return false
}
