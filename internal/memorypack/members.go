package memorypack

import (
	"cmp"
	"slices"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
)

// RawMember is a pre-normalization MemoryPack-serializable field or property.
type RawMember struct {
	Name            string
	SourceType      string
	DeclOrder       int
	IsGetOnly       bool
	JsonIgnore      bool
	ExplicitWire    *string
	HasOrder        bool
	Order           int
	CustomFormatter string
	Attributes      []string
}

// UnbackedProperty pairs an unbacked serializable property with its index on ClassInfo.Properties.
type UnbackedProperty struct {
	PropIndex int
	HasSetter bool
	Raw       RawMember
}

// IsVisible reports whether a member's modifiers and [MemoryPackInclude] opt-in
// make it visible to MemoryPack serialization.
func IsVisible(modifiers []string, include bool) bool {
	if csharp.IsNonInstanceMember(modifiers) {
		return false
	}
	if include {
		return true
	}
	for _, mod := range modifiers {
		if strings.EqualFold(mod, "public") {
			return true
		}
	}
	return false
}

// PartitionMembers selects MemoryPack-serialized members for class using a single
// set of visibility, static/override, backing-field, and ignore rules.
// It returns serialized field-derived members (including backed properties at
// their backing-field DeclOrder) and, for managed types, unbacked serializable properties.
func PartitionMembers(class *csharp.ClassInfo, isUnmanaged bool) ([]RawMember, []UnbackedProperty) {
	if class == nil || class.IsEnum {
		return nil, nil
	}
	propsByName := make(map[string]csharp.PropertyInfo, len(class.Properties))
	for _, prop := range class.Properties {
		propsByName[prop.Name] = prop
	}
	consumedProps := make(map[string]bool, len(class.Properties))
	fieldMembers := make([]RawMember, 0, len(class.Fields))

	for _, field := range class.Fields {
		if csharp.IsNonInstanceMember(field.Modifiers) {
			continue
		}
		if isUnmanaged {
			fieldMembers = append(fieldMembers, partitionUnmanagedField(field, propsByName, consumedProps))
			continue
		}
		if member, ok := partitionManagedField(field, propsByName, consumedProps); ok {
			fieldMembers = append(fieldMembers, member)
		}
	}

	if isUnmanaged {
		return fieldMembers, nil
	}
	return fieldMembers, collectUnbackedProperties(class.Properties, consumedProps)
}

// CollectRawMembers returns the MemoryPack-serialized members of class in
// interleaved declaration order.
func CollectRawMembers(class *csharp.ClassInfo, isUnmanaged bool) []RawMember {
	fieldMembers, unbackedProps := PartitionMembers(class, isUnmanaged)
	members := make([]RawMember, 0, len(fieldMembers)+len(unbackedProps))
	members = append(members, fieldMembers...)
	for _, prop := range unbackedProps {
		members = append(members, prop.Raw)
	}
	slices.SortStableFunc(members, func(a, b RawMember) int {
		return cmp.Compare(a.DeclOrder, b.DeclOrder)
	})
	return members
}

func partitionUnmanagedField(
	field csharp.FieldInfo,
	propsByName map[string]csharp.PropertyInfo,
	consumedProps map[string]bool,
) RawMember {
	if !field.IsBackingField {
		return RawMember{
			Name:         field.Name,
			SourceType:   field.Type,
			DeclOrder:    field.DeclOrder,
			JsonIgnore:   field.JsonIgnore,
			ExplicitWire: field.JsonName,
		}
	}
	if prop, ok := propsByName[field.BackingPropertyName]; ok {
		consumedProps[prop.Name] = true
		sourceType := prop.Type
		if sourceType == "" {
			sourceType = field.Type
		}
		return RawMember{
			Name:         prop.Name,
			SourceType:   sourceType,
			DeclOrder:    field.DeclOrder,
			IsGetOnly:    !prop.HasSetter,
			JsonIgnore:   prop.JsonIgnore,
			ExplicitWire: prop.JsonName,
		}
	}
	name := field.BackingPropertyName
	if name == "" {
		name = field.Name
	}
	return RawMember{
		Name:         name,
		SourceType:   field.Type,
		DeclOrder:    field.DeclOrder,
		JsonIgnore:   field.JsonIgnore,
		ExplicitWire: field.JsonName,
	}
}

func partitionManagedField(
	field csharp.FieldInfo,
	propsByName map[string]csharp.PropertyInfo,
	consumedProps map[string]bool,
) (RawMember, bool) {
	if field.IsBackingField {
		return partitionManagedBackingField(field, propsByName, consumedProps)
	}
	if field.MemoryPackIgnore || !IsVisible(field.Modifiers, field.MemoryPackInclude) {
		return RawMember{}, false
	}
	return RawMember{
		Name:            field.Name,
		SourceType:      field.Type,
		DeclOrder:       field.DeclOrder,
		JsonIgnore:      field.JsonIgnore,
		ExplicitWire:    field.JsonName,
		HasOrder:        field.HasMemoryPackOrder,
		Order:           field.MemoryPackOrder,
		CustomFormatter: field.MemoryPackCustomFormatter,
		Attributes:      slices.Clone(field.Attributes),
	}, true
}

func partitionManagedBackingField(
	field csharp.FieldInfo,
	propsByName map[string]csharp.PropertyInfo,
	consumedProps map[string]bool,
) (RawMember, bool) {
	if prop, ok := propsByName[field.BackingPropertyName]; ok {
		consumedProps[prop.Name] = true
		if field.MemoryPackIgnore || prop.MemoryPackIgnore || !prop.HasGetter {
			return RawMember{}, false
		}
		if !IsVisible(prop.Modifiers, prop.MemoryPackInclude || field.MemoryPackInclude) {
			return RawMember{}, false
		}
		order := prop.MemoryPackOrder
		if field.HasMemoryPackOrder {
			order = field.MemoryPackOrder
		}
		formatter := prop.MemoryPackCustomFormatter
		if formatter == "" {
			formatter = field.MemoryPackCustomFormatter
		}
		return RawMember{
			Name:            prop.Name,
			SourceType:      prop.Type,
			DeclOrder:       field.DeclOrder,
			IsGetOnly:       !prop.HasSetter,
			JsonIgnore:      prop.JsonIgnore,
			ExplicitWire:    prop.JsonName,
			HasOrder:        field.HasMemoryPackOrder || prop.HasMemoryPackOrder,
			Order:           order,
			CustomFormatter: formatter,
			Attributes:      append(slices.Clone(field.Attributes), prop.Attributes...),
		}, true
	}
	if field.MemoryPackIgnore || !field.MemoryPackInclude {
		return RawMember{}, false
	}
	return RawMember{
		Name:            field.BackingPropertyName,
		SourceType:      field.Type,
		DeclOrder:       field.DeclOrder,
		JsonIgnore:      field.JsonIgnore,
		ExplicitWire:    field.JsonName,
		HasOrder:        field.HasMemoryPackOrder,
		Order:           field.MemoryPackOrder,
		CustomFormatter: field.MemoryPackCustomFormatter,
		Attributes:      slices.Clone(field.Attributes),
	}, true
}

func collectUnbackedProperties(
	properties []csharp.PropertyInfo,
	consumedProps map[string]bool,
) []UnbackedProperty {
	var unbackedProps []UnbackedProperty
	for idx, prop := range properties {
		if consumedProps[prop.Name] {
			continue
		}
		if csharp.IsNonInstanceMember(prop.Modifiers) || prop.MemoryPackIgnore || !prop.HasGetter {
			continue
		}
		if !IsVisible(prop.Modifiers, prop.MemoryPackInclude) {
			continue
		}
		unbackedProps = append(unbackedProps, UnbackedProperty{
			PropIndex: idx,
			HasSetter: prop.HasSetter,
			Raw: RawMember{
				Name:            prop.Name,
				SourceType:      prop.Type,
				DeclOrder:       prop.DeclOrder,
				IsGetOnly:       !prop.HasSetter,
				JsonIgnore:      prop.JsonIgnore,
				ExplicitWire:    prop.JsonName,
				HasOrder:        prop.HasMemoryPackOrder,
				Order:           prop.MemoryPackOrder,
				CustomFormatter: prop.MemoryPackCustomFormatter,
				Attributes:      slices.Clone(prop.Attributes),
			},
		})
	}
	return unbackedProps
}
