package schema

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
)

type rawJSONMember struct {
	name            string
	sourceType      string
	defaultValue    *string
	converterName   string
	wireName        *string
	nullHandling    string
	defaultHandling string
}

const (
	tbgRewardFieldName = "RewardUniqueIdByIndex"
	handlingInclude    = "Include"
	handlingIgnore     = "Ignore"
	handlingPopulate   = "Populate"
	handlingIgnorePop  = "IgnoreAndPopulate"
)

func normalizeJSONDeclaration(class *csharp.ClassInfo) (*Declaration, error) {
	converter, err := ParseConverter(class.JsonConverter)
	if err != nil {
		return nil, fmt.Errorf("normalize class %s: %w", class.QualifiedName(), err)
	}

	bases, err := parseBaseTypes(class)
	if err != nil {
		return nil, err
	}

	members, err := normalizeJSONMembers(class)
	if err != nil {
		return nil, err
	}

	return &Declaration{
		Name:               class.Name,
		Namespace:          class.Namespace,
		Usings:             slices.Clone(class.Usings),
		BaseTypes:          bases,
		Members:            members,
		EnumValues:         slices.Clone(class.EnumValues),
		IsInterface:        class.IsInterface,
		IsEnum:             class.IsEnum,
		IsStruct:           class.IsStruct,
		IsFlags:            class.IsFlags,
		EnumUnderlyingType: class.EnumUnderlyingType,
		IsAbstract:         class.IsAbstract,
		Converter:          converter,
	}, nil
}

func parseBaseTypes(class *csharp.ClassInfo) ([]csharp.TypeExpr, error) {
	bases := make([]csharp.TypeExpr, 0, len(class.BaseTypes))
	for _, raw := range class.BaseTypes {
		base, err := csharp.ParseTypeExpr(raw)
		if err != nil {
			return nil, fmt.Errorf("normalize class %s base %q: %w", class.QualifiedName(), raw, err)
		}
		bases = append(bases, base)
	}
	return bases, nil
}

func normalizeJSONMembers(class *csharp.ClassInfo) ([]Member, error) {
	members := make([]Member, 0, len(class.Fields)+len(class.Properties))
	for _, field := range class.Fields {
		if field.JsonIgnore || field.IsBackingField || !csharp.IsSerializableMember(field.Modifiers, field.Tags) {
			continue
		}
		member, err := normalizeMember(class, rawJSONMember{
			name:            field.Name,
			sourceType:      field.Type,
			defaultValue:    field.DefaultValue,
			converterName:   field.JsonConverter,
			wireName:        effectiveWireName(field.Name, field.Modifiers, field.JsonName),
			nullHandling:    field.JsonNullHandling,
			defaultHandling: field.JsonDefaultHandling,
		})
		if err != nil {
			return nil, err
		}
		members = append(members, member)
	}
	for _, property := range class.Properties {
		if property.JsonIgnore || !property.HasGetter || !csharp.IsSerializableMember(property.Modifiers, property.Tags) {
			continue
		}
		member, err := normalizeMember(class, rawJSONMember{
			name:            property.Name,
			sourceType:      property.Type,
			defaultValue:    property.DefaultValue,
			converterName:   property.JsonConverter,
			wireName:        effectiveWireName(property.Name, property.Modifiers, property.JsonName),
			nullHandling:    property.JsonNullHandling,
			defaultHandling: property.JsonDefaultHandling,
		})
		if err != nil {
			return nil, err
		}
		members = append(members, member)
	}
	return members, nil
}

func normalizeMember(class *csharp.ClassInfo, raw rawJSONMember) (Member, error) {
	expression, err := csharp.ParseTypeExpr(raw.sourceType)
	if err != nil {
		return Member{}, fmt.Errorf("normalize member %s.%s type %q: %w", class.QualifiedName(), raw.name, raw.sourceType, err)
	}
	converterName := raw.converterName
	if class.JsonConverter == "TBGEncounterDBConverter" && raw.name == tbgRewardFieldName {
		converterName = "JsonStringConverter"
	}
	converter, err := ParseConverter(converterName)
	if err != nil {
		return Member{}, fmt.Errorf("normalize member %s.%s: %w", class.QualifiedName(), raw.name, err)
	}

	member := Member{
		Name:            raw.name,
		SourceType:      raw.sourceType,
		WireName:        raw.name,
		Type:            expression,
		Converter:       converter,
		AlwaysInclude:   raw.nullHandling == handlingInclude || raw.defaultHandling == handlingInclude,
		OmitNull:        raw.nullHandling == handlingIgnore,
		OmitDefault:     raw.defaultHandling == handlingIgnore || raw.defaultHandling == handlingIgnorePop,
		PopulateDefault: raw.defaultHandling == handlingPopulate || raw.defaultHandling == handlingIgnorePop,
	}
	if raw.wireName != nil {
		member.WireName = *raw.wireName
		member.HasWireName = true
	}
	if raw.defaultValue != nil {
		literal, err := csharp.ParseLiteral(*raw.defaultValue)
		if err != nil {
			return Member{}, fmt.Errorf("normalize member %s.%s default: %w", class.QualifiedName(), raw.name, err)
		}
		member.Default = &literal
	}
	return member, nil
}

func effectiveWireName(name string, modifiers []string, explicit *string) *string {
	if explicit != nil {
		return explicit
	}
	for _, modifier := range modifiers {
		if strings.EqualFold(modifier, "public") {
			return nil
		}
	}
	runes := []rune(name)
	if len(runes) > 0 {
		runes[0] = unicode.ToLower(runes[0])
	}
	wireName := string(runes)
	return &wireName
}
