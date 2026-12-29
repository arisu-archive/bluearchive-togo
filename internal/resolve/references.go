package resolve

import (
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/memorypack"
)

func (r *Resolver) collectReferencedTypes(class *csharp.ClassInfo) []string {
	if r.mpIndex != nil {
		return r.collectMemoryPackReferencedTypes(class)
	}
	typeNames := make([]string, 0)

	for _, baseType := range class.BaseTypes {
		typeNames = append(typeNames, r.extractTypeNames(baseType)...)
	}
	for _, field := range class.Fields {
		if field.JsonIgnore || field.IsBackingField {
			continue
		}
		if len(field.Modifiers) > 0 && !csharp.IsSerializableMember(field.Modifiers, field.Tags) {
			continue
		}
		typeNames = append(typeNames, r.extractTypeNames(field.Type)...)
	}
	for _, prop := range class.Properties {
		if prop.JsonIgnore {
			continue
		}
		if len(prop.Modifiers) > 0 && !csharp.IsSerializableMember(prop.Modifiers, prop.Tags) {
			continue
		}
		typeNames = append(typeNames, r.extractTypeNames(prop.Type)...)
	}

	return typeNames
}

func (r *Resolver) collectMemoryPackReferencedTypes(class *csharp.ClassInfo) []string {
	typeNames := make([]string, 0)
	scope := class.Scope()

	for _, baseType := range class.BaseTypes {
		typeNames = append(typeNames, r.collectMemoryPackBaseRefs(baseType, scope)...)
	}

	isUnmanaged := r.mpIndex.IsUnmanaged(class.QualifiedName())
	for _, member := range memorypack.CollectRawMembers(class, isUnmanaged) {
		expr, err := csharp.ParseTypeExpr(member.SourceType)
		if err != nil {
			continue
		}
		typeNames = append(typeNames, r.extractTypeNamesFromExpr(expr, scope, false)...)
	}

	return typeNames
}

func (r *Resolver) collectMemoryPackBaseRefs(baseType string, scope csharp.Scope) []string {
	expr, err := csharp.ParseTypeExpr(baseType)
	if err != nil || expr.Kind != csharp.TypeNamed {
		return nil
	}
	if memorypack.IsFrameworkInterface(expr.Name) {
		return nil
	}
	switch csharp.ShortName(expr.Name) {
	case "KeyedCollection":
		if len(expr.Arguments) == 2 {
			return r.extractTypeNamesFromExpr(expr.Arguments[1], scope, true)
		}
	case "Collection", "ObservableCollection", "ReadOnlyCollection", "ReadOnlyObservableCollection":
		if len(expr.Arguments) == 1 {
			return r.extractTypeNamesFromExpr(expr.Arguments[0], scope, true)
		}
	}
	target, ok := r.registry.ResolveScoped(expr.Name, scope, r.namespaceMappings)
	if !ok || (target.IsInterface && len(target.MemoryPackUnions) == 0) {
		return nil
	}
	return []string{target.QualifiedName()}
}

func (r *Resolver) extractTypeNamesFromExpr(
	expr csharp.TypeExpr,
	scope csharp.Scope,
	allowOpaque bool,
) []string {
	switch expr.Kind {
	case csharp.TypeNullable:
		if expr.Element == nil {
			return nil
		}
		return r.extractTypeNamesFromExpr(*expr.Element, scope, false)
	case csharp.TypeArray:
		if expr.Element == nil {
			return nil
		}
		return r.extractTypeNamesFromExpr(*expr.Element, scope, true)
	case csharp.TypeNamed:
		return r.extractNamedTypeExpr(expr, scope, allowOpaque)
	case csharp.TypeInvalid:
		return nil
	}
	return nil
}

func (r *Resolver) extractNamedTypeExpr(
	expr csharp.TypeExpr,
	scope csharp.Scope,
	allowOpaque bool,
) []string {
	if len(expr.Arguments) > 0 {
		if expr.Name == "KeyedCollection" && len(expr.Arguments) == 2 {
			return r.extractTypeNamesFromExpr(expr.Arguments[1], scope, true)
		}
		isCollection := csharp.IsMemoryPackCollectionGeneric(expr.Name)
		var out []string
		if !isCollection && !csharp.IsGenericCollectionType(expr.Name) && expr.Name != "System.Nullable" {
			if target, ok := r.registry.ResolveInNamespaceScope(expr.Name, scope, r.namespaceMappings); ok {
				out = append(out, target.QualifiedName())
			}
		}
		for _, arg := range expr.Arguments {
			out = append(out, r.extractTypeNamesFromExpr(arg, scope, isCollection)...)
		}
		return out
	}
	if csharp.IsPrimitiveType(expr.Name) || csharp.IsUnityBuiltinType(expr.Name) {
		return nil
	}
	target, ok := r.registry.ResolveScoped(expr.Name, scope, r.namespaceMappings)
	if !ok {
		return nil
	}
	if allowOpaque && r.mpIndex.IsOpaque(target) {
		return nil
	}
	return []string{target.QualifiedName()}
}

func (r *Resolver) extractTypeNames(typeStr string) []string {
	typeNames := make([]string, 0)
	typeStr = strings.TrimSuffix(strings.TrimSuffix(typeStr, "?"), "[]")

	if genericName, rawArgs, isGeneric := strings.Cut(typeStr, "<"); isGeneric {
		if !csharp.IsGenericCollectionType(genericName) {
			if class, err := r.registry.LookupByName(genericName, ""); err == nil {
				typeNames = append(typeNames, class.QualifiedName())
			}
		}
		for _, arg := range parseTypeArguments(strings.TrimSuffix(rawArgs, ">")) {
			typeNames = append(typeNames, r.extractTypeNames(arg)...)
		}
		return typeNames
	}

	if strings.Contains(typeStr, ".") {
		if class, exists := r.registry.Lookup(typeStr); exists {
			return append(typeNames, class.QualifiedName())
		}
		if className := csharp.ShortName(typeStr); className != "" {
			if class, err := r.registry.LookupByName(className, ""); err == nil {
				typeNames = append(typeNames, class.QualifiedName())
			}
		}
		return typeNames
	}

	if class, err := r.registry.LookupByName(typeStr, ""); err == nil {
		typeNames = append(typeNames, class.QualifiedName())
	}
	return typeNames
}

func parseTypeArguments(argsStr string) []string {
	args := make([]string, 0)
	depth := 0
	var current strings.Builder

	for _, ch := range argsStr {
		switch ch {
		case '<':
			depth++
			current.WriteRune(ch)
		case '>':
			depth--
			current.WriteRune(ch)
		case ',':
			if depth == 0 {
				args = append(args, strings.TrimSpace(current.String()))
				current.Reset()
			} else {
				current.WriteRune(ch)
			}
		default:
			current.WriteRune(ch)
		}
	}
	if current.Len() > 0 {
		args = append(args, strings.TrimSpace(current.String()))
	}
	return args
}
