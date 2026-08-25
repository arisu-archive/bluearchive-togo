package types

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
)

const tbgRewardFieldName = "RewardUniqueIdByIndex"

// Schema is the normalized, target-neutral input consumed by generators.
type Schema struct {
	Declarations []*Declaration
	definitions  map[string]*TypeDefinition
}

// TypeDefinition is immutable type metadata used for cross-reference resolution.
type TypeDefinition struct {
	Name                   string
	Namespace              string
	IsInterface            bool
	IsEnum                 bool
	IsAbstract             bool
	IsCollectionSubclass   bool
	HasSerializableMembers bool
	Converter              ConverterKind
	EnumValues             []EnumValue
}

// QualifiedName returns the definition's registry key.
func (d *TypeDefinition) QualifiedName() string {
	if d.Namespace == "" {
		return "." + d.Name
	}
	return d.Namespace + "." + d.Name
}

// Declaration is one normalized C# type declaration.
type Declaration struct {
	Name        string
	Namespace   string
	BaseTypes   []TypeExpr
	Members     []Member
	EnumValues  []EnumValue
	IsInterface bool
	IsEnum      bool
	IsAbstract  bool
	Converter   ConverterKind
	Polymorphic *PolymorphicSpec
}

// QualifiedName returns the declaration's registry key.
func (d *Declaration) QualifiedName() string {
	if d.Namespace == "" {
		return "." + d.Name
	}
	return d.Namespace + "." + d.Name
}

// Member is one normalized serializable field or property.
type Member struct {
	Name            string
	SourceType      string
	WireName        string
	HasWireName     bool
	Type            TypeExpr
	Default         *Literal
	Converter       ConverterKind
	AlwaysInclude   bool
	OmitNull        bool
	OmitDefault     bool
	PopulateDefault bool
}

// PolymorphicSpec describes discriminator-based subtype selection.
type PolymorphicSpec struct {
	Cases []PolymorphicCase
}

// PolymorphicCase maps wire discriminator values to a concrete class.
type PolymorphicCase struct {
	ClassName      string
	Discriminators []int
}

// BuildSchema normalizes selected parser metadata without mutating it.
func BuildSchema(classes []*ClassInfo, registry *Registry) (*Schema, error) {
	if registry == nil {
		return nil, fmt.Errorf("build schema: registry is nil")
	}

	declarations := make(map[string]*Declaration, len(classes))
	selected := make(map[string]struct{}, len(classes))
	for i, class := range classes {
		if class == nil {
			return nil, fmt.Errorf("build schema: class at index %d is nil", i)
		}
		key := qualifiedClassName(class)
		if _, exists := selected[key]; exists {
			return nil, fmt.Errorf("build schema: duplicate selected class %s", key)
		}
		selected[key] = struct{}{}

		declaration, err := normalizeDeclaration(class)
		if err != nil {
			return nil, err
		}
		declarations[key] = declaration
	}

	for key, declaration := range declarations {
		if declaration.Converter != ConverterTBGEncounterDB {
			continue
		}
		declaration.Polymorphic = buildPolymorphicSpec(declaration, registry, selected)
		if declaration.Polymorphic != nil && len(declaration.Polymorphic.Cases) == 0 {
			declaration.Polymorphic = nil
		}
		declarations[key] = declaration
	}

	ordered, err := orderDeclarations(declarations, registry)
	if err != nil {
		return nil, err
	}
	definitions := make(map[string]*TypeDefinition)
	for _, class := range registry.GetAllClasses() {
		converter, err := ParseConverter(class.JsonConverter)
		if err != nil {
			// Unsupported converters on types outside the selected schema do not
			// affect generation. Selected declarations were validated above.
			converter = ConverterNone
		}
		definition := &TypeDefinition{
			Name:                   class.Name,
			Namespace:              class.Namespace,
			IsInterface:            class.IsInterface,
			IsEnum:                 class.IsEnum,
			IsAbstract:             class.IsAbstract,
			IsCollectionSubclass:   class.IsCollectionSubclass(),
			HasSerializableMembers: class.HasSerializableMembers(),
			Converter:              converter,
			EnumValues:             append([]EnumValue(nil), class.EnumValues...),
		}
		definitions[definition.QualifiedName()] = definition
	}
	return &Schema{Declarations: ordered, definitions: definitions}, nil
}

// Lookup returns normalized metadata for a fully qualified type name.
func (s *Schema) Lookup(fullyQualifiedName string) (*TypeDefinition, bool) {
	definition, ok := s.definitions[fullyQualifiedName]
	if !ok {
		return nil, false
	}
	return cloneTypeDefinition(definition), true
}

// TypeDefinitions returns a deterministic copy of all normalized lookup metadata.
func (s *Schema) TypeDefinitions() []TypeDefinition {
	keys := make([]string, 0, len(s.definitions))
	for key := range s.definitions {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	definitions := make([]TypeDefinition, 0, len(keys))
	for _, key := range keys {
		definitions = append(definitions, *cloneTypeDefinition(s.definitions[key]))
	}
	return definitions
}

// LookupByNameWithMappings resolves a contextual name using the immutable schema snapshot.
func (s *Schema) LookupByNameWithMappings(
	name string,
	currentNamespace string,
	namespaceMappings map[string]string,
) (*TypeDefinition, error) {
	if definition, ok := s.Lookup(name); ok {
		return definition, nil
	}

	normalizedName := name
	if strings.Contains(name, ".") && !strings.Contains(name, "<") {
		normalizedName = strings.ReplaceAll(name, ".", "_")
	}
	for _, candidate := range []string{
		qualifiedTypeName(currentNamespace, name),
		qualifiedTypeName(currentNamespace, normalizedName),
		qualifiedTypeName("", name),
		qualifiedTypeName("", normalizedName),
	} {
		if definition, ok := s.Lookup(candidate); ok {
			return definition, nil
		}
	}

	matches := make([]*TypeDefinition, 0, 1)
	for _, definition := range s.definitions {
		if definition.Name == name || definition.Name == normalizedName ||
			len(definition.Name) > len(name)+1 && strings.HasSuffix(definition.Name, "_"+name) {
			matches = append(matches, cloneTypeDefinition(definition))
		}
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf(
			"type %q not found in schema (namespace %q)",
			name,
			currentNamespace,
		)
	}
	sort.Slice(matches, func(i, j int) bool {
		return matches[i].QualifiedName() < matches[j].QualifiedName()
	})
	if len(matches) > 1 && len(namespaceMappings) > 0 {
		mapped := make([]*TypeDefinition, 0, len(matches))
		for _, match := range matches {
			if _, ok := namespaceMappings[match.Namespace]; ok {
				mapped = append(mapped, match)
			}
		}
		if len(mapped) == 1 {
			return mapped[0], nil
		}
	}
	if len(matches) > 1 {
		names := make([]string, len(matches))
		for i, match := range matches {
			names[i] = match.QualifiedName()
		}
		return nil, fmt.Errorf("ambiguous type reference %q: %s", name, strings.Join(names, ", "))
	}
	return matches[0], nil
}

func cloneTypeDefinition(definition *TypeDefinition) *TypeDefinition {
	clone := *definition
	clone.EnumValues = append([]EnumValue(nil), definition.EnumValues...)
	return &clone
}

func qualifiedTypeName(namespace, name string) string {
	if namespace == "" {
		return "." + name
	}
	return namespace + "." + name
}

func normalizeDeclaration(class *ClassInfo) (*Declaration, error) {
	converter, err := ParseConverter(class.JsonConverter)
	if err != nil {
		return nil, fmt.Errorf("normalize class %s: %w", qualifiedClassName(class), err)
	}

	bases := make([]TypeExpr, 0, len(class.BaseTypes))
	for _, raw := range class.BaseTypes {
		base, err := ParseTypeExpr(raw)
		if err != nil {
			return nil, fmt.Errorf("normalize class %s base %q: %w", qualifiedClassName(class), raw, err)
		}
		bases = append(bases, base)
	}

	members := make([]Member, 0, len(class.Fields)+len(class.Properties))
	for _, field := range class.Fields {
		if !isSerializableMember(field.Modifiers, field.Tags) {
			continue
		}
		member, err := normalizeMember(
			class,
			field.Name,
			field.Type,
			field.DefaultValue,
			field.JsonConverter,
			effectiveWireName(field.Name, field.Modifiers, field.JsonName),
			field.JsonNullHandling,
			field.JsonDefaultHandling,
		)
		if err != nil {
			return nil, err
		}
		members = append(members, member)
	}
	for _, property := range class.Properties {
		if !property.HasGetter || !isSerializableMember(property.Modifiers, property.Tags) {
			continue
		}
		member, err := normalizeMember(
			class,
			property.Name,
			property.Type,
			property.DefaultValue,
			property.JsonConverter,
			effectiveWireName(property.Name, property.Modifiers, property.JsonName),
			property.JsonNullHandling,
			property.JsonDefaultHandling,
		)
		if err != nil {
			return nil, err
		}
		members = append(members, member)
	}

	return &Declaration{
		Name:        class.Name,
		Namespace:   class.Namespace,
		BaseTypes:   bases,
		Members:     members,
		EnumValues:  append([]EnumValue(nil), class.EnumValues...),
		IsInterface: class.IsInterface,
		IsEnum:      class.IsEnum,
		IsAbstract:  class.IsAbstract,
		Converter:   converter,
	}, nil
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

func normalizeMember(
	class *ClassInfo,
	name string,
	sourceType string,
	defaultValue *string,
	converterName string,
	wireName *string,
	nullHandling string,
	defaultHandling string,
) (Member, error) {
	expression, err := ParseTypeExpr(sourceType)
	if err != nil {
		return Member{}, fmt.Errorf("normalize member %s.%s type %q: %w", qualifiedClassName(class), name, sourceType, err)
	}
	if class.JsonConverter == "TBGEncounterDBConverter" && name == tbgRewardFieldName {
		converterName = "JsonStringConverter"
	}
	converter, err := ParseConverter(converterName)
	if err != nil {
		return Member{}, fmt.Errorf("normalize member %s.%s: %w", qualifiedClassName(class), name, err)
	}

	member := Member{
		Name:            name,
		SourceType:      sourceType,
		WireName:        name,
		Type:            expression,
		Converter:       converter,
		AlwaysInclude:   nullHandling == "Include" || defaultHandling == "Include",
		OmitNull:        nullHandling == "Ignore",
		OmitDefault:     defaultHandling == "Ignore" || defaultHandling == "IgnoreAndPopulate",
		PopulateDefault: defaultHandling == "Populate" || defaultHandling == "IgnoreAndPopulate",
	}
	if wireName != nil {
		member.WireName = *wireName
		member.HasWireName = true
	}
	if defaultValue != nil {
		literal, err := ParseLiteral(*defaultValue)
		if err != nil {
			return Member{}, fmt.Errorf("normalize member %s.%s default: %w", qualifiedClassName(class), name, err)
		}
		member.Default = &literal
	}
	return member, nil
}

func buildPolymorphicSpec(
	declaration *Declaration,
	registry *Registry,
	selected map[string]struct{},
) *PolymorphicSpec {
	byClass := map[string][]int{
		"TBGBattleEncounterDB":      {1, 2},
		"TBGRandomEncounterDB":      {3},
		"TBGFacilityEncounterDB":    {4},
		"TBGTreasureBoxEncounterDB": {5},
	}

	cases := make([]PolymorphicCase, 0, len(byClass))
	for _, candidate := range registry.GetAllClasses() {
		if !directlyExtends(candidate, declaration.Name) {
			continue
		}
		if _, ok := selected[qualifiedClassName(candidate)]; !ok {
			continue
		}
		discriminators, ok := byClass[candidate.Name]
		if !ok {
			continue
		}
		cases = append(cases, PolymorphicCase{
			ClassName:      candidate.Name,
			Discriminators: append([]int(nil), discriminators...),
		})
	}
	sort.Slice(cases, func(i, j int) bool {
		return cases[i].ClassName < cases[j].ClassName
	})
	return &PolymorphicSpec{Cases: cases}
}

func orderDeclarations(
	declarations map[string]*Declaration,
	registry *Registry,
) ([]*Declaration, error) {
	keys := make([]string, 0, len(declarations))
	for key := range declarations {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	state := make(map[string]uint8, len(declarations))
	stack := make([]string, 0, len(declarations))
	ordered := make([]*Declaration, 0, len(declarations))
	var visit func(string) error
	visit = func(key string) error {
		switch state[key] {
		case 2:
			return nil
		case 1:
			cycleStart := 0
			for i, stacked := range stack {
				if stacked == key {
					cycleStart = i
					break
				}
			}
			cycle := append(append([]string(nil), stack[cycleStart:]...), key)
			return fmt.Errorf("inheritance cycle: %s", strings.Join(cycle, " -> "))
		}

		state[key] = 1
		stack = append(stack, key)
		declaration := declarations[key]
		dependencySet := make(map[string]struct{}, len(declaration.BaseTypes))
		for _, base := range declaration.BaseTypes {
			if base.Kind != TypeNamed || len(base.Arguments) != 0 {
				continue
			}
			baseClass, err := registry.LookupByName(base.Name, declaration.Namespace)
			if err != nil {
				continue
			}
			baseKey := qualifiedClassName(baseClass)
			if _, ok := declarations[baseKey]; ok {
				dependencySet[baseKey] = struct{}{}
			}
		}
		for _, member := range declaration.Members {
			if member.Default == nil || member.Default.Kind != LiteralEnum {
				continue
			}
			dependency, err := registry.LookupByName(member.Default.EnumType, declaration.Namespace)
			if err != nil {
				continue
			}
			dependencyKey := qualifiedClassName(dependency)
			if _, ok := declarations[dependencyKey]; ok {
				dependencySet[dependencyKey] = struct{}{}
			}
		}
		dependencyKeys := make([]string, 0, len(dependencySet))
		for dependencyKey := range dependencySet {
			dependencyKeys = append(dependencyKeys, dependencyKey)
		}
		sort.Strings(dependencyKeys)
		for _, dependencyKey := range dependencyKeys {
			if err := visit(dependencyKey); err != nil {
				return err
			}
		}
		stack = stack[:len(stack)-1]
		state[key] = 2
		ordered = append(ordered, declaration)
		return nil
	}

	for _, key := range keys {
		if err := visit(key); err != nil {
			return nil, err
		}
	}
	return ordered, nil
}
