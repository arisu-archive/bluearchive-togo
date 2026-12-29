package schema

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/memorypack"
)

type mpNormalizeContext struct {
	registry          *csharp.Registry
	selected          map[string]struct{}
	namespaceMappings map[string]string
	index             *memorypack.Index
}

func (c mpNormalizeContext) normalize(class *csharp.ClassInfo) (*Declaration, error) {
	if err := c.validateClass(class); err != nil {
		return nil, err
	}

	bases, err := parseBaseTypes(class)
	if err != nil {
		return nil, err
	}

	unions, err := c.normalizeUnions(class)
	if err != nil {
		return nil, err
	}

	isUnmanaged := c.index.IsUnmanaged(class.QualifiedName())
	members, err := c.normalizeMembers(class, isUnmanaged)
	if err != nil {
		return nil, err
	}

	return &Declaration{
		Name:                   class.Name,
		Namespace:              class.Namespace,
		Usings:                 slices.Clone(class.Usings),
		BaseTypes:              bases,
		Members:                members,
		EnumValues:             slices.Clone(class.EnumValues),
		IsInterface:            class.IsInterface,
		IsEnum:                 class.IsEnum,
		IsStruct:               class.IsStruct,
		IsFlags:                class.IsFlags,
		IsUnmanaged:            isUnmanaged,
		EnumUnderlyingType:     class.EnumUnderlyingType,
		IsAbstract:             class.IsAbstract,
		IsMemoryPackable:       class.IsMemoryPackable,
		MemoryPackGenerateType: class.MemoryPackGenerateType,
		MemoryPackUnions:       unions,
	}, nil
}

func (c mpNormalizeContext) validateClass(class *csharp.ClassInfo) error {
	if class.IsEnum {
		return nil
	}
	if len(class.MemoryPackCustomFormatters) > 0 {
		return fmt.Errorf(
			"normalize class %s: unsupported MemoryPack custom formatter %q",
			class.QualifiedName(),
			class.MemoryPackCustomFormatters[0],
		)
	}
	if attrName, ok := c.index.HasCustomFormatterAttribute(class.Attributes, class.Scope()); ok {
		return fmt.Errorf(
			"normalize class %s: unsupported MemoryPack custom formatter attribute %q",
			class.QualifiedName(),
			attrName,
		)
	}
	if class.MemoryPackGenerateType != "" &&
		class.MemoryPackGenerateType != "Object" &&
		class.MemoryPackGenerateType != "Collection" {
		return fmt.Errorf(
			"normalize class %s: unsupported MemoryPack GenerateType.%s",
			class.QualifiedName(),
			class.MemoryPackGenerateType,
		)
	}
	return nil
}

func (c mpNormalizeContext) normalizeUnions(class *csharp.ClassInfo) ([]MemoryPackUnionSpec, error) {
	if len(class.MemoryPackUnions) == 0 {
		return nil, nil
	}
	seenTags := make(map[uint16]string, len(class.MemoryPackUnions))
	unions := make([]MemoryPackUnionSpec, 0, len(class.MemoryPackUnions))
	scope := class.Scope()
	for _, union := range class.MemoryPackUnions {
		if prev, dup := seenTags[union.Tag]; dup {
			return nil, fmt.Errorf(
				"normalize class %s: duplicate [MemoryPackUnion] tag %d (%s and %s)",
				class.QualifiedName(),
				union.Tag,
				prev,
				union.Type,
			)
		}
		target, ok := c.registry.ResolveInNamespaceScope(union.Type, scope, c.namespaceMappings)
		if !ok {
			return nil, fmt.Errorf(
				"normalize class %s: unresolved [MemoryPackUnion(%d, typeof(%s))] target",
				class.QualifiedName(),
				union.Tag,
				union.Type,
			)
		}
		targetKey := target.QualifiedName()
		if _, inSelected := c.selected[targetKey]; !inSelected {
			return nil, fmt.Errorf(
				"normalize class %s: [MemoryPackUnion(%d, typeof(%s))] target %s is not selected",
				class.QualifiedName(),
				union.Tag,
				union.Type,
				targetKey,
			)
		}
		seenTags[union.Tag] = targetKey
		unions = append(unions, MemoryPackUnionSpec{
			Tag:           union.Tag,
			QualifiedName: targetKey,
			ClassName:     target.Name,
			IsAbstract:    target.IsAbstract,
		})
	}
	slices.SortFunc(unions, func(a, b MemoryPackUnionSpec) int {
		return cmp.Compare(a.Tag, b.Tag)
	})
	return unions, nil
}

func (c mpNormalizeContext) normalizeMembers(class *csharp.ClassInfo, isUnmanaged bool) ([]Member, error) {
	rawMembers := memorypack.CollectRawMembers(class, isUnmanaged)
	if isUnmanaged && len(rawMembers) == 0 {
		return nil, fmt.Errorf(
			"normalize unmanaged struct %s: zero-field unmanaged struct is not supported",
			class.QualifiedName(),
		)
	}
	members := make([]Member, 0, len(rawMembers))
	scope := class.Scope()
	for _, raw := range rawMembers {
		member, err := c.normalizeRawMember(class, scope, raw, isUnmanaged)
		if err != nil {
			return nil, err
		}
		members = append(members, member)
	}
	return members, nil
}

func (c mpNormalizeContext) normalizeRawMember(
	class *csharp.ClassInfo,
	scope csharp.Scope,
	raw memorypack.RawMember,
	isUnmanaged bool,
) (Member, error) {
	if raw.HasOrder {
		return Member{}, fmt.Errorf(
			"normalize member %s.%s: unsupported [MemoryPackOrder(%d)]",
			class.QualifiedName(),
			raw.Name,
			raw.Order,
		)
	}
	if raw.CustomFormatter != "" {
		return Member{}, fmt.Errorf(
			"normalize member %s.%s: unsupported MemoryPack custom formatter %q",
			class.QualifiedName(),
			raw.Name,
			raw.CustomFormatter,
		)
	}
	if attrName, ok := c.index.HasCustomFormatterAttribute(raw.Attributes, scope); ok {
		return Member{}, fmt.Errorf(
			"normalize member %s.%s: unsupported MemoryPack custom formatter attribute %q",
			class.QualifiedName(),
			raw.Name,
			attrName,
		)
	}
	expression, err := csharp.ParseTypeExpr(raw.SourceType)
	if err != nil {
		return Member{}, fmt.Errorf("normalize member %s.%s type %q: %w", class.QualifiedName(), raw.Name, raw.SourceType, err)
	}
	if isUnmanaged {
		if _, isNullable := expression.UnwrapNullable(); isNullable {
			return Member{}, fmt.Errorf(
				"normalize unmanaged struct %s.%s: unsupported nullable field %q",
				class.QualifiedName(),
				raw.Name,
				raw.SourceType,
			)
		}
	}
	member := Member{
		Name:       raw.Name,
		SourceType: raw.SourceType,
		WireName:   raw.Name,
		Type:       expression,
		IsGetOnly:  raw.IsGetOnly,
		JsonIgnore: raw.JsonIgnore,
	}
	if raw.ExplicitWire != nil {
		member.WireName = *raw.ExplicitWire
		member.HasWireName = true
	}
	return member, nil
}
