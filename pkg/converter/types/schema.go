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
	Declarations          []*Declaration
	Roots                 []string
	definitions           map[string]*TypeDefinition
	selectedBaseReferrers map[string]string // base QualifiedName -> referencing selected class QualifiedName
}

// TypeDefinition is immutable type metadata used for cross-reference resolution.
type TypeDefinition struct {
	Name                   string
	Namespace              string
	IsInterface            bool
	IsEnum                 bool
	IsStruct               bool
	IsFlags                bool
	IsUnmanaged            bool
	EnumUnderlyingType     string
	IsAbstract             bool
	IsCollectionSubclass   bool
	HasSerializableMembers bool
	IsMemoryPackable       bool
	IsMemoryPackUnion      bool
	IsMemoryPackOpaque     bool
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

// MemoryPackUnionSpec describes one normalized [MemoryPackUnion(tag, typeof(Sub))] entry.
type MemoryPackUnionSpec struct {
	Tag           uint16
	QualifiedName string
	ClassName     string
	IsAbstract    bool
}

// Declaration is one normalized C# type declaration.
type Declaration struct {
	Name                   string
	Namespace              string
	Usings                 []string
	BaseTypes              []TypeExpr
	Members                []Member
	EnumValues             []EnumValue
	IsInterface            bool
	IsEnum                 bool
	IsStruct               bool
	IsFlags                bool
	IsUnmanaged            bool
	EnumUnderlyingType     string
	IsAbstract             bool
	IsMemoryPackable       bool
	MemoryPackGenerateType string
	MemoryPackUnions       []MemoryPackUnionSpec
	Converter              ConverterKind
	Polymorphic            *PolymorphicSpec
}

// Scope returns the place from which the declaration's own source names other types.
func (d *Declaration) Scope() Scope {
	return Scope{Namespace: d.Namespace, Class: d.Name, Usings: d.Usings}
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
	IsGetOnly       bool
	JsonIgnore      bool
}

// SchemaOption configures BuildSchemaWithOptions.
type SchemaOption func(*schemaBuildConfig)

type schemaBuildConfig struct {
	memoryPack        bool
	roots             []string
	namespaceMappings map[string]string
	unmanagedStructs  map[string]bool
}

// WithMemoryPackSchema enables MemoryPack member ordering, backing-field
// interleaving, union normalization, and transitive unmanaged struct classification.
func WithMemoryPackSchema() SchemaOption {
	return func(c *schemaBuildConfig) {
		c.memoryPack = true
	}
}

// WithSchemaRoots records the requested root C# type names on the built Schema.
func WithSchemaRoots(roots []string) SchemaOption {
	return func(c *schemaBuildConfig) {
		c.roots = append([]string(nil), roots...)
	}
}

// WithSchemaNamespaceMappings supplies mapped external namespaces for lookup
// disambiguation during schema normalization.
func WithSchemaNamespaceMappings(mappings map[string]string) SchemaOption {
	return func(c *schemaBuildConfig) {
		c.namespaceMappings = mappings
	}
}

// WithSchemaUnmanagedStructs supplies a precomputed unmanaged struct classification
// map (such as from Resolver.UnmanagedStructs) to avoid rescanning the registry.
func WithSchemaUnmanagedStructs(unmanaged map[string]bool) SchemaOption {
	return func(c *schemaBuildConfig) {
		if unmanaged == nil {
			c.unmanagedStructs = nil
			return
		}
		cloned := make(map[string]bool, len(unmanaged))
		for k, v := range unmanaged {
			cloned[k] = v
		}
		c.unmanagedStructs = cloned
	}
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
	return BuildSchemaWithOptions(classes, registry)
}

// BuildSchemaWithOptions normalizes selected parser metadata using target-aware options.
func BuildSchemaWithOptions(classes []*ClassInfo, registry *Registry, options ...SchemaOption) (*Schema, error) {
	if registry == nil {
		return nil, fmt.Errorf("build schema: registry is nil")
	}
	var cfg schemaBuildConfig
	for _, option := range options {
		if option != nil {
			option(&cfg)
		}
	}

	selectedClasses := make(map[string]*ClassInfo, len(classes))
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
		selectedClasses[key] = class
	}

	var (
		unmanaged            map[string]bool
		customFormatterAttrs map[string]bool
	)
	if cfg.memoryPack {
		customFormatterAttrs = collectCustomFormatterAttributeTypes(registry, cfg.namespaceMappings)
		if cfg.unmanagedStructs != nil {
			unmanaged = cfg.unmanagedStructs
		} else {
			unmanaged = computeUnmanagedStructs(registry, cfg.namespaceMappings, customFormatterAttrs)
		}
	}

	declarations := make(map[string]*Declaration, len(classes))
	for _, class := range classes {
		key := qualifiedClassName(class)
		var (
			declaration *Declaration
			err         error
		)
		if cfg.memoryPack {
			declaration, err = normalizeMemoryPackDeclaration(class, registry, selected, unmanaged[key], cfg.namespaceMappings, customFormatterAttrs)
		} else {
			declaration, err = normalizeDeclaration(class)
		}
		if err != nil {
			return nil, err
		}
		declarations[key] = declaration
	}

	if !cfg.memoryPack {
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
		key := qualifiedClassName(class)
		definition := &TypeDefinition{
			Name:                   class.Name,
			Namespace:              class.Namespace,
			IsInterface:            class.IsInterface,
			IsEnum:                 class.IsEnum,
			IsStruct:               class.IsStruct,
			IsFlags:                class.IsFlags,
			IsUnmanaged:            unmanaged[key],
			EnumUnderlyingType:     class.EnumUnderlyingType,
			IsAbstract:             class.IsAbstract,
			IsCollectionSubclass:   class.IsCollectionSubclass(),
			HasSerializableMembers: class.HasSerializableMembers(),
			IsMemoryPackable:       class.IsMemoryPackable,
			IsMemoryPackUnion:      len(class.MemoryPackUnions) > 0,
			IsMemoryPackOpaque:     isMemoryPackOpaque(class, registry, cfg.namespaceMappings, customFormatterAttrs),
			Converter:              converter,
			EnumValues:             append([]EnumValue(nil), class.EnumValues...),
		}
		definitions[definition.QualifiedName()] = definition
	}

	var selectedBaseReferrers map[string]string
	if cfg.memoryPack {
		selectedBaseReferrers = collectSelectedBaseReferrers(classes, registry, cfg.namespaceMappings)
	}

	resolvedRoots := make([]string, 0, len(cfg.roots))
	for _, rawRoot := range cfg.roots {
		root := strings.TrimSpace(rawRoot)
		if root == "" {
			continue
		}
		if target, ok := registry.Lookup(root); ok {
			resolvedRoots = append(resolvedRoots, qualifiedClassName(target))
			continue
		}
		if !strings.Contains(root, ".") {
			if target, ok := registry.Lookup("." + root); ok {
				resolvedRoots = append(resolvedRoots, qualifiedClassName(target))
				continue
			}
		}
		return nil, fmt.Errorf("build schema: root type %q not found in registry", root)
	}
	return &Schema{
		Declarations:          ordered,
		Roots:                 resolvedRoots,
		definitions:           definitions,
		selectedBaseReferrers: selectedBaseReferrers,
	}, nil
}

// SelectedBaseReferrer returns the selected declaration qualified name that
// directly or transitively lists qualifiedName as a non-framework base class or
// interface, if any.
func (s *Schema) SelectedBaseReferrer(qualifiedName string) (string, bool) {
	if s == nil || len(s.selectedBaseReferrers) == 0 {
		return "", false
	}
	ref, ok := s.selectedBaseReferrers[qualifiedName]
	return ref, ok
}

func collectSelectedBaseReferrers(
	classes []*ClassInfo,
	registry *Registry,
	namespaceMappings map[string]string,
) map[string]string {
	sortedClasses := append([]*ClassInfo(nil), classes...)
	sort.Slice(sortedClasses, func(i, j int) bool {
		return qualifiedClassName(sortedClasses[i]) < qualifiedClassName(sortedClasses[j])
	})

	referrers := make(map[string]string)
	for _, root := range sortedClasses {
		if root == nil || root.IsEnum {
			continue
		}
		rootKey := qualifiedClassName(root)
		visited := make(map[string]bool)
		var walk func(*ClassInfo)
		walk = func(cur *ClassInfo) {
			for _, rawBase := range cur.BaseTypes {
				expr, err := ParseTypeExpr(rawBase)
				if err != nil || expr.Kind != TypeNamed {
					continue
				}
				if isMemoryPackFrameworkInterface(expr.Name) {
					continue
				}
				if isGenericCollectionBaseExpr(expr) {
					continue
				}
				target, ok := resolveScopedTarget(registry, expr.Name, cur.Namespace, cur.Usings, cur.Name, namespaceMappings)
				if !ok {
					continue
				}
				targetKey := qualifiedClassName(target)
				if _, exists := referrers[targetKey]; !exists {
					referrers[targetKey] = rootKey
				}
				if visited[targetKey] {
					continue
				}
				visited[targetKey] = true
				walk(target)
			}
		}
		walk(root)
	}
	return referrers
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

// Scope is the place in the C# source where a type name is written.
type Scope struct {
	Namespace string
	Class     string
	Usings    []string
}

// Resolve finds the type that a name means where it is written, in the order of C#: nested in the
// class, the namespace and those around it, the global namespace, the using directives. Mapped
// namespaces count as if every file used them. A name that none of these declares is an error.
func (s *Schema) Resolve(
	name string,
	scope Scope,
	namespaceMappings map[string]string,
) (*TypeDefinition, error) {
	if definition, ok := s.Lookup(name); ok {
		return definition, nil
	}
	flatName := name
	if !strings.Contains(name, "<") {
		flatName = strings.ReplaceAll(name, ".", "_")
	}
	for class := scope.Class; class != ""; class = enclosing(class, "_") {
		if definition, ok := s.Lookup(qualifiedTypeName(scope.Namespace, class+"_"+flatName)); ok {
			return definition, nil
		}
	}
	for namespace := scope.Namespace; namespace != ""; namespace = enclosing(namespace, ".") {
		if definition, ok := s.Lookup(qualifiedTypeName(namespace, flatName)); ok {
			return definition, nil
		}
	}
	if definition, ok := s.Lookup(qualifiedTypeName("", flatName)); ok {
		return definition, nil
	}
	mapped := make([]string, 0, len(namespaceMappings))
	for namespace := range namespaceMappings {
		mapped = append(mapped, namespace)
	}
	for _, namespaces := range [][]string{scope.Usings, mapped} {
		matches := make(map[string]*TypeDefinition)
		for _, namespace := range namespaces {
			if definition, ok := s.Lookup(qualifiedTypeName(namespace, flatName)); ok {
				matches[definition.QualifiedName()] = definition
			}
		}
		if len(matches) > 1 {
			names := make([]string, 0, len(matches))
			for match := range matches {
				names = append(names, match)
			}
			sort.Strings(names)
			return nil, fmt.Errorf("ambiguous type reference %q: %s", name, strings.Join(names, ", "))
		}
		for _, definition := range matches {
			return definition, nil
		}
	}
	return nil, fmt.Errorf(
		"type %q not found in schema (namespace %q, class %q)",
		name,
		scope.Namespace,
		scope.Class,
	)
}

// enclosing cuts the last part off a name, or returns "" when nothing is around it.
func enclosing(name, separator string) string {
	return name[:max(strings.LastIndex(name, separator), 0)]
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
		if field.JsonIgnore || field.IsBackingField || !isSerializableMember(field.Modifiers, field.Tags) {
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
		if property.JsonIgnore || !property.HasGetter || !isSerializableMember(property.Modifiers, property.Tags) {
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
		Name:               class.Name,
		Namespace:          class.Namespace,
		Usings:             append([]string(nil), class.Usings...),
		BaseTypes:          bases,
		Members:            members,
		EnumValues:         append([]EnumValue(nil), class.EnumValues...),
		IsInterface:        class.IsInterface,
		IsEnum:             class.IsEnum,
		IsStruct:           class.IsStruct,
		IsFlags:            class.IsFlags,
		EnumUnderlyingType: class.EnumUnderlyingType,
		IsAbstract:         class.IsAbstract,
		Converter:          converter,
	}, nil
}

type memoryPackRawMember struct {
	name            string
	sourceType      string
	declOrder       int
	isGetOnly       bool
	jsonIgnore      bool
	explicitWire    *string
	hasOrder        bool
	order           int
	customFormatter string
	attributes      []string
}

func normalizeMemoryPackDeclaration(
	class *ClassInfo,
	registry *Registry,
	selected map[string]struct{},
	isUnmanaged bool,
	namespaceMappings map[string]string,
	customFormatterAttrs map[string]bool,
) (*Declaration, error) {
	if !class.IsEnum {
		if len(class.MemoryPackCustomFormatters) > 0 {
			return nil, fmt.Errorf(
				"normalize class %s: unsupported MemoryPack custom formatter %q",
				qualifiedClassName(class),
				class.MemoryPackCustomFormatters[0],
			)
		}
		if attrName, ok := findCustomFormatterAttribute(class.Attributes, class.Namespace, class.Usings, registry, namespaceMappings, customFormatterAttrs); ok {
			return nil, fmt.Errorf(
				"normalize class %s: unsupported MemoryPack custom formatter attribute %q",
				qualifiedClassName(class),
				attrName,
			)
		}
		if class.MemoryPackGenerateType != "" &&
			class.MemoryPackGenerateType != "Object" &&
			class.MemoryPackGenerateType != "Collection" {
			return nil, fmt.Errorf(
				"normalize class %s: unsupported MemoryPack GenerateType.%s",
				qualifiedClassName(class),
				class.MemoryPackGenerateType,
			)
		}
	}

	bases := make([]TypeExpr, 0, len(class.BaseTypes))
	for _, raw := range class.BaseTypes {
		base, err := ParseTypeExpr(raw)
		if err != nil {
			return nil, fmt.Errorf("normalize class %s base %q: %w", qualifiedClassName(class), raw, err)
		}
		bases = append(bases, base)
	}

	var unions []MemoryPackUnionSpec
	if len(class.MemoryPackUnions) > 0 {
		seenTags := make(map[uint16]string, len(class.MemoryPackUnions))
		unions = make([]MemoryPackUnionSpec, 0, len(class.MemoryPackUnions))
		for _, union := range class.MemoryPackUnions {
			if prev, dup := seenTags[union.Tag]; dup {
				return nil, fmt.Errorf(
					"normalize class %s: duplicate [MemoryPackUnion] tag %d (%s and %s)",
					qualifiedClassName(class),
					union.Tag,
					prev,
					union.Type,
				)
			}
			target, ok := resolveUnionTarget(registry, union.Type, class.Namespace, class.Usings, namespaceMappings)
			if !ok {
				return nil, fmt.Errorf(
					"normalize class %s: unresolved [MemoryPackUnion(%d, typeof(%s))] target",
					qualifiedClassName(class),
					union.Tag,
					union.Type,
				)
			}
			targetKey := qualifiedClassName(target)
			if _, inSelected := selected[targetKey]; !inSelected {
				return nil, fmt.Errorf(
					"normalize class %s: [MemoryPackUnion(%d, typeof(%s))] target %s is not selected",
					qualifiedClassName(class),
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
		sort.Slice(unions, func(i, j int) bool {
			return unions[i].Tag < unions[j].Tag
		})
	}

	rawMembers := collectMemoryPackRawMembers(class, isUnmanaged)
	if isUnmanaged && len(rawMembers) == 0 {
		return nil, fmt.Errorf(
			"normalize unmanaged struct %s: zero-field unmanaged struct is not supported",
			qualifiedClassName(class),
		)
	}
	members := make([]Member, 0, len(rawMembers))
	for _, raw := range rawMembers {
		if raw.hasOrder {
			return nil, fmt.Errorf(
				"normalize member %s.%s: unsupported [MemoryPackOrder(%d)]",
				qualifiedClassName(class),
				raw.name,
				raw.order,
			)
		}
		if raw.customFormatter != "" {
			return nil, fmt.Errorf(
				"normalize member %s.%s: unsupported MemoryPack custom formatter %q",
				qualifiedClassName(class),
				raw.name,
				raw.customFormatter,
			)
		}
		if attrName, ok := findCustomFormatterAttribute(raw.attributes, class.Namespace, class.Usings, registry, namespaceMappings, customFormatterAttrs); ok {
			return nil, fmt.Errorf(
				"normalize member %s.%s: unsupported MemoryPack custom formatter attribute %q",
				qualifiedClassName(class),
				raw.name,
				attrName,
			)
		}
		expression, err := ParseTypeExpr(raw.sourceType)
		if err != nil {
			return nil, fmt.Errorf("normalize member %s.%s type %q: %w", qualifiedClassName(class), raw.name, raw.sourceType, err)
		}
		if isUnmanaged {
			if _, isNullable := unwrapNullableExpr(expression); isNullable {
				return nil, fmt.Errorf(
					"normalize unmanaged struct %s.%s: unsupported nullable field %q",
					qualifiedClassName(class),
					raw.name,
					raw.sourceType,
				)
			}
		}
		member := Member{
			Name:       raw.name,
			SourceType: raw.sourceType,
			WireName:   raw.name,
			Type:       expression,
			IsGetOnly:  raw.isGetOnly,
			JsonIgnore: raw.jsonIgnore,
		}
		if raw.explicitWire != nil {
			member.WireName = *raw.explicitWire
			member.HasWireName = true
		}
		members = append(members, member)
	}

	return &Declaration{
		Name:                   class.Name,
		Namespace:              class.Namespace,
		Usings:                 append([]string(nil), class.Usings...),
		BaseTypes:              bases,
		Members:                members,
		EnumValues:             append([]EnumValue(nil), class.EnumValues...),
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

// RVARange is a single [Start, End) method/accessor RVA interval parsed from an
// Il2CppInspector trailing comment (e.g. "// 0x089EB5DC-0x089EB5EC").
type RVARange struct {
	Start uint64
	End   uint64
}

// MemberRVAMeta pairs trailing RVA intervals parsed on a type body member with
// its index in ClassInfo.Properties or ClassInfo.Methods (-1 when not stored).
type MemberRVAMeta struct {
	PropIndex   int
	MethodIndex int
	Ranges      []RVARange
}

type memoryPackUnbackedProp struct {
	propIndex int
	hasSetter bool
	raw       memoryPackRawMember
}

// partitionMemoryPackMembers selects MemoryPack-serialized members for class
// using a single set of visibility, static/override, backing-field, and ignore
// rules. It returns serialized field-derived members (including backed
// properties at their backing-field DeclOrder) and, for managed types,
// unbacked serializable properties.
func partitionMemoryPackMembers(class *ClassInfo, isUnmanaged bool) ([]memoryPackRawMember, []memoryPackUnbackedProp) {
	if class == nil || class.IsEnum {
		return nil, nil
	}
	propsByName := make(map[string]PropertyInfo, len(class.Properties))
	for _, prop := range class.Properties {
		propsByName[prop.Name] = prop
	}
	consumedProps := make(map[string]bool, len(class.Properties))
	fieldMembers := make([]memoryPackRawMember, 0, len(class.Fields))

	for _, field := range class.Fields {
		if isNonInstanceMember(field.Modifiers) {
			continue
		}
		if isUnmanaged {
			if field.IsBackingField {
				if prop, ok := propsByName[field.BackingPropertyName]; ok {
					consumedProps[prop.Name] = true
					sourceType := prop.Type
					if sourceType == "" {
						sourceType = field.Type
					}
					fieldMembers = append(fieldMembers, memoryPackRawMember{
						name:         prop.Name,
						sourceType:   sourceType,
						declOrder:    field.DeclOrder,
						isGetOnly:    !prop.HasSetter,
						jsonIgnore:   prop.JsonIgnore,
						explicitWire: prop.JsonName,
					})
					continue
				}
				name := field.BackingPropertyName
				if name == "" {
					name = field.Name
				}
				fieldMembers = append(fieldMembers, memoryPackRawMember{
					name:         name,
					sourceType:   field.Type,
					declOrder:    field.DeclOrder,
					jsonIgnore:   field.JsonIgnore,
					explicitWire: field.JsonName,
				})
				continue
			}
			fieldMembers = append(fieldMembers, memoryPackRawMember{
				name:         field.Name,
				sourceType:   field.Type,
				declOrder:    field.DeclOrder,
				jsonIgnore:   field.JsonIgnore,
				explicitWire: field.JsonName,
			})
			continue
		}
		if field.IsBackingField {
			if prop, ok := propsByName[field.BackingPropertyName]; ok {
				consumedProps[prop.Name] = true
				if field.MemoryPackIgnore || prop.MemoryPackIgnore || !prop.HasGetter {
					continue
				}
				if !isMemoryPackVisible(prop.Modifiers, prop.MemoryPackInclude || field.MemoryPackInclude) {
					continue
				}
				hasOrder := field.HasMemoryPackOrder || prop.HasMemoryPackOrder
				order := prop.MemoryPackOrder
				if field.HasMemoryPackOrder {
					order = field.MemoryPackOrder
				}
				formatter := prop.MemoryPackCustomFormatter
				if formatter == "" {
					formatter = field.MemoryPackCustomFormatter
				}
				fieldMembers = append(fieldMembers, memoryPackRawMember{
					name:            prop.Name,
					sourceType:      prop.Type,
					declOrder:       field.DeclOrder,
					isGetOnly:       !prop.HasSetter,
					jsonIgnore:      prop.JsonIgnore,
					explicitWire:    prop.JsonName,
					hasOrder:        hasOrder,
					order:           order,
					customFormatter: formatter,
					attributes:      append(append([]string(nil), field.Attributes...), prop.Attributes...),
				})
				continue
			}
			if !field.MemoryPackIgnore && field.MemoryPackInclude {
				fieldMembers = append(fieldMembers, memoryPackRawMember{
					name:            field.BackingPropertyName,
					sourceType:      field.Type,
					declOrder:       field.DeclOrder,
					jsonIgnore:      field.JsonIgnore,
					explicitWire:    field.JsonName,
					hasOrder:        field.HasMemoryPackOrder,
					order:           field.MemoryPackOrder,
					customFormatter: field.MemoryPackCustomFormatter,
					attributes:      append([]string(nil), field.Attributes...),
				})
			}
			continue
		}
		if field.MemoryPackIgnore {
			continue
		}
		if !isMemoryPackVisible(field.Modifiers, field.MemoryPackInclude) {
			continue
		}
		fieldMembers = append(fieldMembers, memoryPackRawMember{
			name:            field.Name,
			sourceType:      field.Type,
			declOrder:       field.DeclOrder,
			jsonIgnore:      field.JsonIgnore,
			explicitWire:    field.JsonName,
			hasOrder:        field.HasMemoryPackOrder,
			order:           field.MemoryPackOrder,
			customFormatter: field.MemoryPackCustomFormatter,
			attributes:      append([]string(nil), field.Attributes...),
		})
	}

	var unbackedProps []memoryPackUnbackedProp
	if !isUnmanaged {
		for idx, prop := range class.Properties {
			if consumedProps[prop.Name] {
				continue
			}
			if isNonInstanceMember(prop.Modifiers) || prop.MemoryPackIgnore || !prop.HasGetter {
				continue
			}
			if !isMemoryPackVisible(prop.Modifiers, prop.MemoryPackInclude) {
				continue
			}
			unbackedProps = append(unbackedProps, memoryPackUnbackedProp{
				propIndex: idx,
				hasSetter: prop.HasSetter,
				raw: memoryPackRawMember{
					name:            prop.Name,
					sourceType:      prop.Type,
					declOrder:       prop.DeclOrder,
					isGetOnly:       !prop.HasSetter,
					jsonIgnore:      prop.JsonIgnore,
					explicitWire:    prop.JsonName,
					hasOrder:        prop.HasMemoryPackOrder,
					order:           prop.MemoryPackOrder,
					customFormatter: prop.MemoryPackCustomFormatter,
					attributes:      append([]string(nil), prop.Attributes...),
				},
			})
		}
	}

	return fieldMembers, unbackedProps
}

// collectMemoryPackRawMembers returns the MemoryPack-serialized members of class
// in interleaved Il2Cpp declaration order (placing backing-field properties at
// their backing field's position, retaining serializable get-only properties on
// managed types, and excluding computed properties on unmanaged structs).
func collectMemoryPackRawMembers(class *ClassInfo, isUnmanaged bool) []memoryPackRawMember {
	fieldMembers, unbackedProps := partitionMemoryPackMembers(class, isUnmanaged)
	members := make([]memoryPackRawMember, 0, len(fieldMembers)+len(unbackedProps))
	members = append(members, fieldMembers...)
	for _, prop := range unbackedProps {
		members = append(members, prop.raw)
	}
	sort.SliceStable(members, func(i, j int) bool {
		return members[i].declOrder < members[j].declOrder
	})
	return members
}

// InferDiffableStructMemberOrder applies a deliberately conservative inference
// (not a C# language or metadata guarantee) to recover a leading unbacked
// get-only property's MemoryPack position on a [MemoryPackable] struct whose
// DiffableCs dump grouped all fields before properties.
//
// It adjusts DeclOrder only when every check holds:
//   - all declared instance fields appear lexically before the unbacked getters;
//   - partitionMemoryPackMembers selects at least one serialized field-derived
//     member and exactly two unbacked serializable properties, both get-only,
//     each with a single trailing RVA range [g0.Start, g0.End) and
//     [g1.Start, g1.End) in ascending metadata and RVA order with g0.End < g1.Start;
//   - [g0.End, g1.Start) is covered by an exact, gapless, unambiguous chain of
//     >=2 zero-argument instance field helpers (ShouldSerialize<Field> / Get<Field>)
//     referencing distinct instance fields in strictly increasing field order,
//     with no serialized field-derived member after the final helper's field
//     and no other member RVA overlapping [g0.End, g1.Start).
//
// When any condition is absent or broken, lexical DeclOrder is left unchanged.
// Slice order of Fields/Properties is untouched so non-MemoryPack targets are
// unaffected.
func InferDiffableStructMemberOrder(class *ClassInfo, memberMeta []MemberRVAMeta) {
	if class == nil || !class.IsStruct || !class.IsMemoryPackable || class.IsEnum || class.IsInterface {
		return
	}

	fieldMembers, unbackedProps := partitionMemoryPackMembers(class, false)
	if len(fieldMembers) == 0 || len(unbackedProps) != 2 {
		return
	}
	if unbackedProps[0].hasSetter || unbackedProps[1].hasSetter {
		return
	}

	fieldOrderByName := make(map[string]int, len(class.Fields))
	maxInstFieldDeclOrder := -1
	instFieldCount := 0
	for _, f := range class.Fields {
		if isNonInstanceMember(f.Modifiers) {
			continue
		}
		instFieldCount++
		if f.DeclOrder > maxInstFieldDeclOrder {
			maxInstFieldDeclOrder = f.DeclOrder
		}
		if f.IsBackingField {
			continue
		}
		if _, dup := fieldOrderByName[f.Name]; dup {
			return
		}
		fieldOrderByName[f.Name] = f.DeclOrder
	}
	if instFieldCount < 2 {
		return
	}

	propRangeByIdx := make(map[int]RVARange, len(class.Properties))
	for _, m := range memberMeta {
		if m.PropIndex >= 0 && len(m.Ranges) == 1 {
			propRangeByIdx[m.PropIndex] = m.Ranges[0]
		}
	}

	u0, u1 := unbackedProps[0], unbackedProps[1]
	// Require DiffableCs fields-before-properties grouping and ascending metadata order.
	if u0.raw.declOrder <= maxInstFieldDeclOrder || u1.raw.declOrder <= maxInstFieldDeclOrder || u0.raw.declOrder >= u1.raw.declOrder {
		return
	}
	g0, ok0 := propRangeByIdx[u0.propIndex]
	g1, ok1 := propRangeByIdx[u1.propIndex]
	if !ok0 || !ok1 || g0.End >= g1.Start {
		return
	}

	type fieldHelperCandidate struct {
		methodIndex    int
		fieldDeclOrder int
		rva            RVARange
	}
	helpersByStart := make(map[uint64][]fieldHelperCandidate)
	var nonHelperRanges []RVARange

	for _, m := range memberMeta {
		if m.PropIndex == u0.propIndex || m.PropIndex == u1.propIndex {
			continue
		}
		if m.MethodIndex >= 0 && len(m.Ranges) == 1 {
			if fieldDeclOrder, ok := matchInstanceFieldHelper(class.Methods[m.MethodIndex], fieldOrderByName); ok {
				r := m.Ranges[0]
				helpersByStart[r.Start] = append(helpersByStart[r.Start], fieldHelperCandidate{
					methodIndex:    m.MethodIndex,
					fieldDeclOrder: fieldDeclOrder,
					rva:            r,
				})
				continue
			}
		}
		nonHelperRanges = append(nonHelperRanges, m.Ranges...)
	}

	// Reject if any non-helper member overlaps [g0.End, g1.Start).
	for _, r := range nonHelperRanges {
		if r.Start < g1.Start && r.End > g0.End {
			return
		}
	}

	// Walk the exact continuous end-to-start helper chain from g0.End to g1.Start.
	cur := g0.End
	var chain []fieldHelperCandidate
	usedMethods := make(map[int]bool)
	for cur < g1.Start {
		candidates := helpersByStart[cur]
		if len(candidates) != 1 {
			return
		}
		next := candidates[0]
		if usedMethods[next.methodIndex] || next.rva.End > g1.Start {
			return
		}
		usedMethods[next.methodIndex] = true
		chain = append(chain, next)
		cur = next.rva.End
	}
	if cur != g1.Start || len(chain) < 2 {
		return
	}

	// Reject if any unchained helper overlaps [g0.End, g1.Start).
	for _, list := range helpersByStart {
		for _, h := range list {
			if usedMethods[h.methodIndex] {
				continue
			}
			if h.rva.Start < g1.Start && h.rva.End > g0.End {
				return
			}
		}
	}

	// Require helpers to advance strictly in declared field order and cover
	// through the final serialized field-derived member.
	for i := 1; i < len(chain); i++ {
		if chain[i].fieldDeclOrder <= chain[i-1].fieldDeclOrder {
			return
		}
	}
	lastFieldDeclOrder := chain[len(chain)-1].fieldDeclOrder
	for _, fm := range fieldMembers {
		if fm.declOrder > lastFieldDeclOrder {
			return
		}
	}

	// Move the leading unbacked getter before all fields via DeclOrder only.
	for i := range class.Fields {
		class.Fields[i].DeclOrder++
	}
	for i := range class.Properties {
		if i == u0.propIndex {
			class.Properties[i].DeclOrder = 0
		} else {
			class.Properties[i].DeclOrder++
		}
	}
}

func matchInstanceFieldHelper(method MethodInfo, fieldOrderByName map[string]int) (int, bool) {
	if len(method.Parameters) != 0 {
		return 0, false
	}
	for _, mod := range method.Modifiers {
		switch {
		case strings.EqualFold(mod, "static"),
			strings.EqualFold(mod, "override"),
			strings.EqualFold(mod, "abstract"):
			return 0, false
		}
	}
	ret := strings.TrimSpace(method.ReturnType)
	var fieldName string
	switch {
	case strings.HasPrefix(method.Name, "ShouldSerialize"):
		if ret != "bool" && ret != "System.Boolean" {
			return 0, false
		}
		fieldName = strings.TrimPrefix(method.Name, "ShouldSerialize")
	case strings.HasPrefix(method.Name, "Get"):
		if ret == "" || ret == "void" {
			return 0, false
		}
		fieldName = strings.TrimPrefix(method.Name, "Get")
	default:
		return 0, false
	}
	if fieldName == "" {
		return 0, false
	}
	order, ok := fieldOrderByName[fieldName]
	return order, ok
}

func isNonInstanceMember(modifiers []string) bool {
	for _, mod := range modifiers {
		switch {
		case strings.EqualFold(mod, "static"),
			strings.EqualFold(mod, "const"),
			strings.EqualFold(mod, "event"),
			strings.EqualFold(mod, "override"):
			return true
		}
	}
	return false
}

func isMemoryPackVisible(modifiers []string, mpInclude bool) bool {
	if isNonInstanceMember(modifiers) {
		return false
	}
	if mpInclude {
		return true
	}
	for _, mod := range modifiers {
		if strings.EqualFold(mod, "public") {
			return true
		}
	}
	return false
}

func unwrapNullableExpr(expr TypeExpr) (TypeExpr, bool) {
	if expr.Kind == TypeNullable && expr.Element != nil {
		return *expr.Element, true
	}
	if expr.Kind == TypeNamed && (expr.Name == "Nullable" || expr.Name == "System.Nullable") && len(expr.Arguments) == 1 {
		return expr.Arguments[0], true
	}
	return TypeExpr{}, false
}

func computeUnmanagedStructs(registry *Registry, namespaceMappings map[string]string, customFormatterAttrs map[string]bool) map[string]bool {
	memo := make(map[string]bool)
	visiting := make(map[string]bool)

	var isClassUnmanaged func(class *ClassInfo) bool
	var isTypeExprUnmanaged func(expr TypeExpr, currentNamespace string, usings []string, currentClass string) bool

	isTypeExprUnmanaged = func(expr TypeExpr, currentNamespace string, usings []string, currentClass string) bool {
		if inner, ok := unwrapNullableExpr(expr); ok {
			return isTypeExprUnmanaged(inner, currentNamespace, usings, currentClass)
		}
		if expr.Kind != TypeNamed || len(expr.Arguments) > 0 {
			return false
		}
		if isUnmanagedPrimitiveType(expr.Name) || isUnityBuiltinType(expr.Name) {
			return true
		}
		target, ok := resolveScopedTarget(registry, expr.Name, currentNamespace, usings, currentClass, namespaceMappings)
		if !ok {
			return false
		}
		if target.IsEnum {
			return true
		}
		if target.IsStruct {
			return isClassUnmanaged(target)
		}
		return false
	}

	isClassUnmanaged = func(class *ClassInfo) bool {
		if class == nil || !class.IsStruct || class.IsEnum || class.IsInterface {
			return false
		}
		key := qualifiedClassName(class)
		if result, ok := memo[key]; ok {
			return result
		}
		if visiting[key] {
			return false
		}
		visiting[key] = true
		defer delete(visiting, key)

		result := true
		if len(class.MemoryPackCustomFormatters) > 0 ||
			(class.MemoryPackGenerateType != "" && class.MemoryPackGenerateType != "Object") {
			result = false
		}
		if result {
			if _, ok := findCustomFormatterAttribute(class.Attributes, class.Namespace, class.Usings, registry, namespaceMappings, customFormatterAttrs); ok {
				result = false
			}
		}
		if result {
			for _, field := range class.Fields {
				if isNonInstanceMember(field.Modifiers) {
					continue
				}
				expr, err := ParseTypeExpr(field.Type)
				if err != nil || !isTypeExprUnmanaged(expr, class.Namespace, class.Usings, class.Name) {
					result = false
					break
				}
			}
		}
		memo[key] = result
		return result
	}

	for _, class := range registry.GetAllClasses() {
		if class.IsStruct {
			isClassUnmanaged(class)
		}
	}
	return memo
}

func isUnmanagedPrimitiveType(name string) bool {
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

// collectCustomFormatterAttributeTypes finds all parsed C# attribute classes that
// directly or transitively inherit from MemoryPackCustomFormatterAttribute<...>.
func collectCustomFormatterAttributeTypes(registry *Registry, namespaceMappings map[string]string) map[string]bool {
	memo := make(map[string]bool)
	visiting := make(map[string]bool)

	var isCustomFormatterAttrClass func(class *ClassInfo) bool
	isCustomFormatterAttrClass = func(class *ClassInfo) bool {
		if class == nil || class.IsEnum || class.IsInterface || class.IsStruct {
			return false
		}
		key := qualifiedClassName(class)
		if res, ok := memo[key]; ok {
			return res
		}
		if visiting[key] {
			return false
		}
		visiting[key] = true
		defer delete(visiting, key)

		result := false
		for _, rawBase := range class.BaseTypes {
			expr, err := ParseTypeExpr(rawBase)
			if err != nil || expr.Kind != TypeNamed {
				continue
			}
			short := expr.Name
			if idx := strings.LastIndexByte(short, '.'); idx >= 0 {
				short = short[idx+1:]
			}
			if short == "MemoryPackCustomFormatterAttribute" {
				result = true
				break
			}
			if target, ok := resolveUnionTarget(registry, expr.Name, class.Namespace, class.Usings, namespaceMappings); ok {
				if isCustomFormatterAttrClass(target) {
					result = true
					break
				}
			}
		}
		memo[key] = result
		return result
	}

	out := make(map[string]bool)
	for _, class := range registry.GetAllClasses() {
		if isCustomFormatterAttrClass(class) {
			out[qualifiedClassName(class)] = true
		}
	}
	return out
}

func findCustomFormatterAttribute(
	attrs []string,
	currentNamespace string,
	usings []string,
	registry *Registry,
	namespaceMappings map[string]string,
	customFormatterAttrs map[string]bool,
) (string, bool) {
	if len(attrs) == 0 || len(customFormatterAttrs) == 0 {
		return "", false
	}
	for _, rawAttr := range attrs {
		attr := strings.TrimSpace(rawAttr)
		if attr == "" {
			continue
		}
		candidates := []string{attr}
		if !strings.HasSuffix(attr, "Attribute") {
			candidates = append(candidates, attr+"Attribute")
		}
		for _, candidate := range candidates {
			if target, ok := resolveUnionTarget(registry, candidate, currentNamespace, usings, namespaceMappings); ok {
				if customFormatterAttrs[qualifiedClassName(target)] {
					return rawAttr, true
				}
			}
		}
	}
	return "", false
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
