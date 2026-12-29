package parser

import (
	"slices"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/memorypack"

	sitter "github.com/smacker/go-tree-sitter"
)

type propertyAccessors struct {
	hasGetter bool
	hasSetter bool
}

type memberModifiers struct {
	raw        []string
	isPublic   bool
	isConst    bool
	isStatic   bool
	isReadonly bool
	isOverride bool
}

type memberMetaAttrs struct {
	tags                []string
	attributes          []string
	defaultValue        *string
	jsonConverter       string
	jsonIgnore          bool
	hasJsonProperty     bool
	jsonName            *string
	jsonNullHandling    string
	jsonDefaultHandling string
	mpIgnore            bool
	mpInclude           bool
	hasMPOrder          bool
	mpOrder             int
	mpCustomFormatter   string
}

func (e *fileExtractor) extractMembers(bodyNode *sitter.Node, class *csharp.ClassInfo) {
	declOrder := 0
	var memberMeta []memorypack.MemberRVAMeta
	trackRVA := class != nil && class.IsStruct && class.IsMemoryPackable && !class.IsEnum && !class.IsInterface

	for i := range int(bodyNode.ChildCount()) {
		member := bodyNode.Child(i)
		switch member.Type() {
		case "field_declaration":
			e.extractField(member, class, &declOrder)
		case "property_declaration":
			before := len(class.Properties)
			e.extractProperty(member, class, &declOrder)
			if trackRVA {
				memberMeta = e.appendPropRVA(memberMeta, member, before, len(class.Properties))
			}
		case "method_declaration":
			before := len(class.Methods)
			e.extractMethod(member, class)
			if trackRVA {
				memberMeta = e.appendMethodRVA(memberMeta, member, before, len(class.Methods))
			}
		case "constructor_declaration", "destructor_declaration", "operator_declaration",
			"conversion_operator_declaration", "indexer_declaration", "event_declaration":
			if trackRVA {
				if ranges := parseTrailingRVARanges(member, e.source); len(ranges) > 0 {
					memberMeta = append(memberMeta, memorypack.MemberRVAMeta{
						PropIndex:   -1,
						MethodIndex: -1,
						Ranges:      ranges,
					})
				}
			}
		}
	}

	if trackRVA {
		memorypack.InferDiffableStructMemberOrder(class, memberMeta)
	}
}

func (e *fileExtractor) appendPropRVA(
	meta []memorypack.MemberRVAMeta,
	member *sitter.Node,
	before, after int,
) []memorypack.MemberRVAMeta {
	ranges := parseTrailingRVARanges(member, e.source)
	if len(ranges) == 0 {
		return meta
	}
	propIdx := -1
	if after == before+1 {
		propIdx = before
	}
	return append(meta, memorypack.MemberRVAMeta{
		PropIndex:   propIdx,
		MethodIndex: -1,
		Ranges:      ranges,
	})
}

func (e *fileExtractor) appendMethodRVA(
	meta []memorypack.MemberRVAMeta,
	member *sitter.Node,
	before, after int,
) []memorypack.MemberRVAMeta {
	ranges := parseTrailingRVARanges(member, e.source)
	if len(ranges) == 0 {
		return meta
	}
	methodIdx := -1
	if after == before+1 {
		methodIdx = before
	}
	return append(meta, memorypack.MemberRVAMeta{
		PropIndex:   -1,
		MethodIndex: methodIdx,
		Ranges:      ranges,
	})
}

func (e *fileExtractor) extractMemberMetaAttrs(node *sitter.Node) memberMetaAttrs {
	hasMPOrder, mpOrder := e.extractMemoryPackOrder(node)
	var mpCustomFormatter string
	if formatters := e.extractCustomFormatterAttributes(node); len(formatters) > 0 {
		mpCustomFormatter = formatters[0]
	}

	hasJsonProperty := e.hasExactAttribute(node, attrJsonProperty)
	tags := make([]string, 0)
	if hasJsonProperty {
		tags = append(tags, attrJsonProperty)
	}

	var defaultValue *string
	if raw, ok := e.extractAttributeArg(node, attrDefaultValue); ok {
		defaultValue = &raw
	}

	var jsonConverter string
	if arg, ok := e.extractAttributeArg(node, attrJsonConverter); ok {
		jsonConverter = stripTypeofShortName(arg)
	}

	var jpArgs jsonPropertyArgs
	if hasJsonProperty {
		if raw, ok := e.extractAttributeArg(node, attrJsonProperty); ok {
			jpArgs = parseJsonPropertyArgs(raw)
		}
	}

	return memberMetaAttrs{
		tags:                tags,
		attributes:          e.extractAttributeNames(node),
		defaultValue:        defaultValue,
		jsonConverter:       jsonConverter,
		jsonIgnore:          e.hasExactAttribute(node, attrJsonIgnore),
		hasJsonProperty:     hasJsonProperty,
		jsonName:            jpArgs.name,
		jsonNullHandling:    jpArgs.nullHandling,
		jsonDefaultHandling: jpArgs.defaultHandling,
		mpIgnore:            e.hasExactAttribute(node, attrMemoryPackIgnore),
		mpInclude:           e.hasExactAttribute(node, attrMemoryPackInclude),
		hasMPOrder:          hasMPOrder,
		mpOrder:             mpOrder,
		mpCustomFormatter:   mpCustomFormatter,
	}
}

func (e *fileExtractor) extractMemberModifiers(node *sitter.Node, isInterface bool) memberModifiers {
	raw := e.extractModifiers(node)
	if isInterface && len(raw) == 0 {
		raw = []string{modifierPublic}
	}
	mods := memberModifiers{raw: raw}
	for _, modifier := range raw {
		switch modifier {
		case modifierPublic:
			mods.isPublic = true
		case "const":
			mods.isConst = true
		case modifierStatic:
			mods.isStatic = true
		case "readonly":
			mods.isReadonly = true
		case modifierOverride:
			mods.isOverride = true
		}
	}
	return mods
}

func (e *fileExtractor) extractField(node *sitter.Node, class *csharp.ClassInfo, declOrder *int) {
	attrs := e.extractMemberMetaAttrs(node)
	mods := e.extractMemberModifiers(node, class != nil && class.IsInterface)

	if mods.isOverride || mods.isConst || (mods.isStatic && mods.isReadonly) {
		return
	}
	if mods.isStatic && !mods.isPublic && !attrs.hasJsonProperty && !attrs.mpInclude {
		return
	}

	fieldType, declarators := e.extractVariableDeclaration(node)
	if fieldType == "" {
		return
	}

	for _, declarator := range declarators {
		nameNode := findDeclaratorName(declarator)
		if nameNode == nil {
			continue
		}
		fieldName := e.text(nameNode)
		backingPropName, isBackingField := parseBackingFieldName(fieldName)
		if !shouldKeepField(class, mods, attrs, isBackingField) {
			continue
		}
		order := *declOrder
		*declOrder++
		class.Fields = append(class.Fields, csharp.FieldInfo{
			Name:                      fieldName,
			Type:                      fieldType,
			Tags:                      slices.Clone(attrs.tags),
			Attributes:                slices.Clone(attrs.attributes),
			Modifiers:                 mods.raw,
			DeclOrder:                 order,
			DefaultValue:              attrs.defaultValue,
			JsonConverter:             attrs.jsonConverter,
			JsonIgnore:                attrs.jsonIgnore,
			MemoryPackIgnore:          attrs.mpIgnore,
			MemoryPackInclude:         attrs.mpInclude,
			HasMemoryPackOrder:        attrs.hasMPOrder,
			MemoryPackOrder:           attrs.mpOrder,
			MemoryPackCustomFormatter: attrs.mpCustomFormatter,
			IsBackingField:            isBackingField,
			BackingPropertyName:       backingPropName,
			JsonName:                  attrs.jsonName,
			JsonNullHandling:          attrs.jsonNullHandling,
			JsonDefaultHandling:       attrs.jsonDefaultHandling,
		})
	}
}

func shouldKeepField(
	class *csharp.ClassInfo,
	mods memberModifiers,
	attrs memberMetaAttrs,
	isBackingField bool,
) bool {
	if mods.isPublic || attrs.hasJsonProperty || attrs.mpInclude || isBackingField {
		return true
	}
	// Retain private instance fields on structs for transitive unmanaged checks.
	return class != nil && class.IsStruct && !mods.isStatic
}

func (e *fileExtractor) extractVariableDeclaration(node *sitter.Node) (string, []*sitter.Node) {
	var varDecl *sitter.Node
	for i := range int(node.ChildCount()) {
		child := node.Child(i)
		if child.Type() == "variable_declaration" {
			varDecl = child
			break
		}
	}
	if varDecl == nil {
		return "", nil
	}

	var fieldType string
	var declarators []*sitter.Node
	for i := range int(varDecl.ChildCount()) {
		child := varDecl.Child(i)
		if child.Type() == "variable_declarator" {
			declarators = append(declarators, child)
		} else if fieldType == "" {
			fieldType = e.text(child)
		}
	}
	return fieldType, declarators
}

func findDeclaratorName(declarator *sitter.Node) *sitter.Node {
	if nameNode := declarator.ChildByFieldName(nodeFieldName); nameNode != nil {
		return nameNode
	}
	for i := range int(declarator.ChildCount()) {
		child := declarator.Child(i)
		if child.Type() == "identifier" {
			return child
		}
	}
	return nil
}

func (e *fileExtractor) extractProperty(node *sitter.Node, class *csharp.ClassInfo, declOrder *int) {
	attrs := e.extractMemberMetaAttrs(node)
	mods := e.extractMemberModifiers(node, class != nil && class.IsInterface)

	if (!mods.isPublic && !attrs.hasJsonProperty && !attrs.mpInclude) || mods.isOverride || mods.isStatic {
		return
	}

	typeNode := node.ChildByFieldName(nodeFieldType)
	nameNode := node.ChildByFieldName(nodeFieldName)
	if typeNode == nil || nameNode == nil {
		return
	}

	accessors := e.extractPropertyAccessors(node)
	order := *declOrder
	*declOrder++
	class.Properties = append(class.Properties, csharp.PropertyInfo{
		Name:                      e.text(nameNode),
		Type:                      e.text(typeNode),
		Tags:                      attrs.tags,
		Attributes:                attrs.attributes,
		Modifiers:                 mods.raw,
		DeclOrder:                 order,
		HasGetter:                 accessors.hasGetter,
		HasSetter:                 accessors.hasSetter,
		DefaultValue:              attrs.defaultValue,
		JsonConverter:             attrs.jsonConverter,
		JsonIgnore:                attrs.jsonIgnore,
		MemoryPackIgnore:          attrs.mpIgnore,
		MemoryPackInclude:         attrs.mpInclude,
		HasMemoryPackOrder:        attrs.hasMPOrder,
		MemoryPackOrder:           attrs.mpOrder,
		MemoryPackCustomFormatter: attrs.mpCustomFormatter,
		JsonName:                  attrs.jsonName,
		JsonNullHandling:          attrs.jsonNullHandling,
		JsonDefaultHandling:       attrs.jsonDefaultHandling,
	})
}

func (e *fileExtractor) extractPropertyAccessors(node *sitter.Node) propertyAccessors {
	var accessors propertyAccessors
	accessorList := node.ChildByFieldName("accessors")
	if accessorList == nil {
		return accessors
	}
	for i := range int(accessorList.ChildCount()) {
		accessor := accessorList.Child(i)
		if accessor.Type() != "accessor_declaration" {
			continue
		}
		accessorText := e.text(accessor)
		if strings.Contains(accessorText, "get") {
			accessors.hasGetter = true
		}
		if strings.Contains(accessorText, "set") {
			accessors.hasSetter = true
		}
	}
	return accessors
}

func (e *fileExtractor) extractMethod(node *sitter.Node, class *csharp.ClassInfo) {
	returnTypeNode := node.ChildByFieldName("returns")
	if returnTypeNode == nil {
		returnTypeNode = node.ChildByFieldName(nodeFieldType)
	}
	returnType := ""
	if returnTypeNode != nil {
		returnType = e.text(returnTypeNode)
	}

	nameNode := node.ChildByFieldName(nodeFieldName)
	if nameNode == nil {
		return
	}

	parameters := make([]csharp.ParameterInfo, 0)
	if paramsNode := node.ChildByFieldName("parameters"); paramsNode != nil {
		e.extractParameters(paramsNode, &parameters)
	}

	class.Methods = append(class.Methods, csharp.MethodInfo{
		Name:       e.text(nameNode),
		ReturnType: returnType,
		Parameters: parameters,
		Modifiers:  e.extractModifiers(node),
	})
}

func (e *fileExtractor) extractParameters(paramsNode *sitter.Node, parameters *[]csharp.ParameterInfo) {
	for i := range int(paramsNode.ChildCount()) {
		param := paramsNode.Child(i)
		if param.Type() != "parameter" {
			continue
		}
		typeNode := param.ChildByFieldName(nodeFieldType)
		nameNode := param.ChildByFieldName(nodeFieldName)
		if typeNode == nil || nameNode == nil {
			continue
		}
		*parameters = append(*parameters, csharp.ParameterInfo{
			Name: e.text(nameNode),
			Type: e.text(typeNode),
		})
	}
}

func (e *fileExtractor) extractModifiers(node *sitter.Node) []string {
	modifiers := make([]string, 0)
	for i := range int(node.ChildCount()) {
		child := node.Child(i)
		switch child.Type() {
		case nodeTypeModifier, modifierPublic, "private", "protected", modifierStatic, "readonly", "event":
			modifiers = append(modifiers, e.text(child))
		}
	}
	return modifiers
}

func parseBackingFieldName(fieldName string) (string, bool) {
	if strings.HasPrefix(fieldName, "_") && strings.HasSuffix(fieldName, "_k__BackingField") {
		prop := fieldName[1 : len(fieldName)-len("_k__BackingField")]
		if prop != "" {
			return prop, true
		}
	}
	if prop, ok := strings.CutSuffix(fieldName, "k__BackingField"); ok {
		prop = strings.Trim(prop, "<>_")
		if prop != "" {
			return prop, true
		}
	}
	return "", false
}
