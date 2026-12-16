package parser

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/csharp"
)

// Parser handles C# source code parsing using tree-sitter
type Parser struct {
	parser *sitter.Parser
}

// NewParser creates a new C# parser
func NewParser() *Parser {
	parser := sitter.NewParser()
	parser.SetLanguage(csharp.GetLanguage())

	return &Parser{
		parser: parser,
	}
}

// ParseFile parses a C# file and extracts ClassInfo structures
func (p *Parser) ParseFile(ctx context.Context, filepath string) ([]*types.ClassInfo, error) {
	// Read file content
	content, err := os.ReadFile(filepath)
	if err != nil {
		return nil, fmt.Errorf("failed to read file %s: %w", filepath, err)
	}

	// Parse with tree-sitter
	tree, err := p.parser.ParseCtx(ctx, nil, content)
	if err != nil {
		return nil, fmt.Errorf("failed to parse file %s: %w", filepath, err)
	}
	defer tree.Close()

	root := tree.RootNode()

	// Extract all class declarations
	classes := make([]*types.ClassInfo, 0)
	p.extractClasses(root, content, "", &classes)

	return classes, nil
}

// extractClasses recursively extracts class declarations from the AST
func (p *Parser) extractClasses(node *sitter.Node, source []byte, currentNamespace string, classes *[]*types.ClassInfo) {
	p.extractClassesWithParent(node, source, currentNamespace, "", nil, classes)
}

// extractClassesWithParent recursively extracts class declarations, tracking parent class name and enclosing using directives.
func (p *Parser) extractClassesWithParent(node *sitter.Node, source []byte, currentNamespace string, parentClassName string, usings []string, classes *[]*types.ClassInfo) {
	nodeType := node.Type()

	// Collect direct child using_directive nodes visible within this scope (compilation_unit or namespace_declaration).
	scopeUsings := usings
	if nodeType == "compilation_unit" || nodeType == "namespace_declaration" || nodeType == "declaration_list" {
		for i := 0; i < int(node.ChildCount()); i++ {
			child := node.Child(i)
			if child.Type() == "using_directive" {
				if ns := p.extractUsingNamespace(child, source); ns != "" {
					scopeUsings = append(append([]string(nil), scopeUsings...), ns)
				}
			}
		}
	}

	switch nodeType {
	case "namespace_declaration":
		// Extract namespace name
		nameNode := node.ChildByFieldName("name")
		if nameNode != nil {
			namespace := p.getNodeText(nameNode, source)
			// Recursively process children with new namespace context
			for i := 0; i < int(node.ChildCount()); i++ {
				child := node.Child(i)
				p.extractClassesWithParent(child, source, namespace, "", scopeUsings, classes)
			}
		}
		return

	case "class_declaration", "interface_declaration", "struct_declaration", "enum_declaration":
		// Extract class/interface/struct/enum
		class := p.extractClass(node, source, currentNamespace)
		if class != nil && p.isValidIdentifier(class.Name) {
			if len(scopeUsings) > 0 {
				class.Usings = append([]string(nil), scopeUsings...)
			}
			// Handle nested classes - flatten with underscore
			if parentClassName != "" {
				class.Name = parentClassName + "_" + class.Name
			}
			*classes = append(*classes, class)

			// Process nested classes within this class
			bodyNode := node.ChildByFieldName("body")
			if bodyNode != nil {
				for i := 0; i < int(bodyNode.ChildCount()); i++ {
					child := bodyNode.Child(i)
					p.extractClassesWithParent(child, source, currentNamespace, class.Name, scopeUsings, classes)
				}
			}
		}
		return
	}

	// Recursively process children
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		p.extractClassesWithParent(child, source, currentNamespace, parentClassName, scopeUsings, classes)
	}
}

func (p *Parser) extractUsingNamespace(node *sitter.Node, source []byte) string {
	text := strings.TrimSpace(p.getNodeText(node, source))
	text = strings.TrimPrefix(text, "global ")
	text = strings.TrimPrefix(text, "using ")
	text = strings.TrimSuffix(text, ";")
	text = strings.TrimSpace(text)
	if text == "" || strings.HasPrefix(text, "static ") || strings.Contains(text, "=") {
		return ""
	}
	return text
}

// extractClass extracts ClassInfo from a class_declaration node
func (p *Parser) extractClass(node *sitter.Node, source []byte, namespace string) *types.ClassInfo {
	// Get class name
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return nil
	}
	name := p.getNodeText(nameNode, source)

	// Check if it's an interface, enum, or struct
	isInterface := node.Type() == "interface_declaration"
	isEnum := node.Type() == "enum_declaration"
	isStruct := node.Type() == "struct_declaration"

	// Check if the class is abstract
	isAbstract := false
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		if child.Type() == "modifier" && p.getNodeText(child, source) == "abstract" {
			isAbstract = true
			break
		}
	}

	class := &types.ClassInfo{
		Name:        name,
		Namespace:   namespace,
		IsInterface: isInterface,
		IsEnum:      isEnum,
		IsStruct:    isStruct,
		IsFlags:     p.hasExactAttribute(node, source, "Flags"),
		IsAbstract:  isAbstract,
		BaseTypes:   make([]string, 0),
		Fields:      make([]types.FieldInfo, 0),
		Properties:  make([]types.PropertyInfo, 0),
		Methods:     make([]types.MethodInfo, 0),
		EnumValues:  make([]types.EnumValue, 0),
	}

	// Extract type-level [JsonConverter(typeof(X))] for both enums and reference
	// classes. Stored as the short converter name for target-neutral normalization
	// in pkg/converter/types.
	if arg, ok := p.extractAttributeArg(node, source, "JsonConverter"); ok {
		class.JsonConverter = stripTypeofShortName(arg)
	}

	// Extract MemoryPack type-level attributes.
	if p.hasExactAttribute(node, source, "MemoryPackable") {
		class.IsMemoryPackable = true
		if arg, ok := p.extractAttributeArg(node, source, "MemoryPackable"); ok {
			class.MemoryPackGenerateType = parseMemoryPackGenerateType(arg)
		}
	}
	for _, arg := range p.extractAllAttributeArgs(node, source, "MemoryPackUnion") {
		if union, ok := parseMemoryPackUnionArg(arg); ok {
			class.MemoryPackUnions = append(class.MemoryPackUnions, union)
		}
	}
	class.MemoryPackCustomFormatters = p.extractCustomFormatterAttributes(node, source)
	class.Attributes = p.extractAttributeNames(node, source)

	// For enums, extract underlying type (if any) and enum members
	if isEnum {
		class.EnumUnderlyingType = p.extractEnumUnderlyingType(node, source)
		bodyNode := node.ChildByFieldName("body")
		if bodyNode != nil {
			p.extractEnumMembers(bodyNode, source, class)
		}
		return class
	}

	// Extract base types
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		if child.Type() == "base_list" {
			p.extractBaseTypes(child, source, &class.BaseTypes)
			break
		}
	}

	// Extract members (fields, properties, methods)
	bodyNode := node.ChildByFieldName("body")
	if bodyNode != nil {
		p.extractMembers(bodyNode, source, class)
	}

	return class
}

// extractBaseTypes extracts base class and interface names
func (p *Parser) extractBaseTypes(node *sitter.Node, source []byte, baseTypes *[]string) {
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		if child.Type() != "," && child.Type() != ":" {
			baseType := p.getNodeText(child, source)
			baseType = strings.TrimSpace(baseType)
			if baseType != "" {
				*baseTypes = append(*baseTypes, baseType)
			}
		}
	}
}

// extractMembers extracts fields, properties, and methods
func (p *Parser) extractMembers(bodyNode *sitter.Node, source []byte, class *types.ClassInfo) {
	declOrder := 0
	var memberMeta []types.MemberRVAMeta
	trackRVA := class != nil && class.IsStruct && class.IsMemoryPackable && !class.IsEnum && !class.IsInterface

	for i := 0; i < int(bodyNode.ChildCount()); i++ {
		member := bodyNode.Child(i)

		switch member.Type() {
		case "field_declaration":
			p.extractField(member, source, class, &declOrder)
		case "property_declaration":
			before := len(class.Properties)
			p.extractProperty(member, source, class, &declOrder)
			if trackRVA {
				if ranges := parseTrailingRVARanges(member, source); len(ranges) > 0 {
					propIdx := -1
					if len(class.Properties) == before+1 {
						propIdx = before
					}
					memberMeta = append(memberMeta, types.MemberRVAMeta{
						PropIndex:   propIdx,
						MethodIndex: -1,
						Ranges:      ranges,
					})
				}
			}
		case "method_declaration":
			before := len(class.Methods)
			p.extractMethod(member, source, class)
			if trackRVA {
				if ranges := parseTrailingRVARanges(member, source); len(ranges) > 0 {
					methodIdx := -1
					if len(class.Methods) == before+1 {
						methodIdx = before
					}
					memberMeta = append(memberMeta, types.MemberRVAMeta{
						PropIndex:   -1,
						MethodIndex: methodIdx,
						Ranges:      ranges,
					})
				}
			}
		case "constructor_declaration", "destructor_declaration", "operator_declaration",
			"conversion_operator_declaration", "indexer_declaration", "event_declaration":
			if trackRVA {
				if ranges := parseTrailingRVARanges(member, source); len(ranges) > 0 {
					memberMeta = append(memberMeta, types.MemberRVAMeta{
						PropIndex:   -1,
						MethodIndex: -1,
						Ranges:      ranges,
					})
				}
			}
		}
	}

	if trackRVA {
		types.InferDiffableStructMemberOrder(class, memberMeta)
	}
}

// extractEnumUnderlyingType extracts the explicit underlying integer type on an enum declaration (e.g., ": byte").
func (p *Parser) extractEnumUnderlyingType(node *sitter.Node, source []byte) string {
	sawColon := false
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		switch child.Type() {
		case "base_list":
			var bases []string
			p.extractBaseTypes(child, source, &bases)
			if len(bases) > 0 {
				return bases[0]
			}
		case ":":
			sawColon = true
		default:
			if sawColon && child.Type() != "enum_member_declaration_list" && child.Type() != "{" {
				text := strings.TrimSpace(p.getNodeText(child, source))
				if text != "" {
					return text
				}
			}
		}
	}
	return ""
}

// extractEnumMembers extracts enum member declarations
func (p *Parser) extractEnumMembers(bodyNode *sitter.Node, source []byte, class *types.ClassInfo) {
	for i := 0; i < int(bodyNode.ChildCount()); i++ {
		member := bodyNode.Child(i)

		// Look for enum_member_declaration nodes
		if member.Type() == "enum_member_declaration" {
			// Get enum member name
			nameNode := member.ChildByFieldName("name")
			if nameNode == nil {
				continue
			}
			memberName := p.getNodeText(nameNode, source)

			// Get value if explicitly set (e.g., "Success = 1")
			valueNode := member.ChildByFieldName("value")
			memberValue := ""
			if valueNode != nil {
				memberValue = strings.TrimSpace(p.getNodeText(valueNode, source))
			}

			class.EnumValues = append(class.EnumValues, types.EnumValue{
				Name:  memberName,
				Value: memberValue,
			})
		}
	}
}

// extractField extracts field information
func (p *Parser) extractField(node *sitter.Node, source []byte, class *types.ClassInfo, declOrder *int) {
	jsonIgnore := p.hasExactAttribute(node, source, "JsonIgnore")
	mpIgnore := p.hasExactAttribute(node, source, "MemoryPackIgnore")
	mpInclude := p.hasExactAttribute(node, source, "MemoryPackInclude")
	hasMPOrder, mpOrder := p.extractMemoryPackOrder(node, source)
	var mpCustomFormatter string
	if formatters := p.extractCustomFormatterAttributes(node, source); len(formatters) > 0 {
		mpCustomFormatter = formatters[0]
	}
	fieldAttrs := p.extractAttributeNames(node, source)

	// Include non-public fields if they have [JsonProperty]
	// This matches Newtonsoft.Json behavior where a private field annotated with [JsonProperty]
	// is still serialized.
	hasJsonProperty := p.hasExactAttribute(node, source, "JsonProperty")

	modifiers := p.extractModifiers(node, source)
	// In C#, interface members are implicitly public.
	if class != nil && class.IsInterface && len(modifiers) == 0 {
		modifiers = []string{"public"}
	}
	isPublic := false
	isConst := false
	isStatic := false
	isReadonly := false
	isOverride := false
	for _, modifier := range modifiers {
		switch modifier {
		case "public":
			isPublic = true
		case "const":
			isConst = true
		case "static":
			isStatic = true
		case "readonly":
			isReadonly = true
		case "override":
			isOverride = true
		}
	}

	// Skip override fields as they are inherited members
	if isOverride {
		return
	}

	// Skip const fields as they are compile-time constants, not data fields
	if isConst {
		return
	}

	// Skip static readonly fields as they are typically constants or configurations
	if isStatic && isReadonly {
		return
	}

	// Skip static non-public fields that have no serialization opt-in
	if isStatic && !isPublic && !hasJsonProperty && !mpInclude {
		return
	}

	// Find the variable_declaration node within the field_declaration
	var variableDeclaration *sitter.Node
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		if child.Type() == "variable_declaration" {
			variableDeclaration = child
			break
		}
	}

	if variableDeclaration == nil {
		return
	}

	// Get type - it's the first child of variable_declaration that's not a variable_declarator
	var fieldType string
	var declarators []*sitter.Node

	for i := 0; i < int(variableDeclaration.ChildCount()); i++ {
		child := variableDeclaration.Child(i)
		if child.Type() == "variable_declarator" {
			declarators = append(declarators, child)
		} else if fieldType == "" {
			// This should be the type (predefined_type, identifier, etc.)
			fieldType = p.getNodeText(child, source)
		}
	}

	if fieldType == "" {
		return
	}

	// Extract all variable declarators
	for _, declarator := range declarators {
		// The identifier should be a direct child or field of the declarator
		nameNode := declarator.ChildByFieldName("name")
		if nameNode == nil {
			// Try to find identifier as direct child
			for i := 0; i < int(declarator.ChildCount()); i++ {
				child := declarator.Child(i)
				if child.Type() == "identifier" {
					nameNode = child
					break
				}
			}
		}

		if nameNode != nil {
			fieldName := p.getNodeText(nameNode, source)
			backingPropName, isBackingField := parseBackingFieldName(fieldName)
			// Keep public fields, [JsonProperty]/[MemoryPackInclude] fields, backing fields,
			// and private instance fields on structs (needed for transitive unmanaged checks).
			if !isPublic && !hasJsonProperty && !mpInclude && !isBackingField && (class == nil || !class.IsStruct || isStatic) {
				continue
			}
			order := *declOrder
			*declOrder++
			tags := make([]string, 0)
			if hasJsonProperty {
				tags = append(tags, "JsonProperty")
			}
			var defaultValue *string
			if raw, ok := p.extractAttributeArg(node, source, "DefaultValue"); ok {
				defaultValue = &raw
			}
			var jsonConverter string
			if arg, ok := p.extractAttributeArg(node, source, "JsonConverter"); ok {
				jsonConverter = stripTypeofShortName(arg)
			}
			var jsonName *string
			var jsonNullHandling, jsonDefaultHandling string
			if hasJsonProperty {
				if raw, ok := p.extractAttributeArg(node, source, "JsonProperty"); ok {
					jsonName, jsonNullHandling, jsonDefaultHandling = parseJsonPropertyArgs(raw)
				}
			}
			class.Fields = append(class.Fields, types.FieldInfo{
				Name:                      fieldName,
				Type:                      fieldType,
				Tags:                      tags,
				Attributes:                append([]string(nil), fieldAttrs...),
				Modifiers:                 modifiers,
				DeclOrder:                 order,
				DefaultValue:              defaultValue,
				JsonConverter:             jsonConverter,
				JsonIgnore:                jsonIgnore,
				MemoryPackIgnore:          mpIgnore,
				MemoryPackInclude:         mpInclude,
				HasMemoryPackOrder:        hasMPOrder,
				MemoryPackOrder:           mpOrder,
				MemoryPackCustomFormatter: mpCustomFormatter,
				IsBackingField:            isBackingField,
				BackingPropertyName:       backingPropName,
				JsonName:                  jsonName,
				JsonNullHandling:          jsonNullHandling,
				JsonDefaultHandling:       jsonDefaultHandling,
			})
		}
	}
}

// extractProperty extracts property information
func (p *Parser) extractProperty(node *sitter.Node, source []byte, class *types.ClassInfo, declOrder *int) {
	jsonIgnore := p.hasExactAttribute(node, source, "JsonIgnore")
	mpIgnore := p.hasExactAttribute(node, source, "MemoryPackIgnore")
	mpInclude := p.hasExactAttribute(node, source, "MemoryPackInclude")
	hasMPOrder, mpOrder := p.extractMemoryPackOrder(node, source)
	var mpCustomFormatter string
	if formatters := p.extractCustomFormatterAttributes(node, source); len(formatters) > 0 {
		mpCustomFormatter = formatters[0]
	}
	propAttrs := p.extractAttributeNames(node, source)

	// Include non-public properties if they have [JsonProperty] or [MemoryPackInclude]
	hasJsonProperty := p.hasExactAttribute(node, source, "JsonProperty")

	// Only include public properties unless explicitly opted-in via [JsonProperty] or [MemoryPackInclude],
	// and skip override properties
	modifiers := p.extractModifiers(node, source)
	// In C#, interface members are implicitly public.
	if class != nil && class.IsInterface && len(modifiers) == 0 {
		modifiers = []string{"public"}
	}
	isPublic := false
	isOverride := false
	isStatic := false
	for _, modifier := range modifiers {
		switch modifier {
		case "public":
			isPublic = true
		case "override":
			isOverride = true
		case "static":
			isStatic = true
		}
	}

	// Skip non-public properties unless explicitly opted-in
	if !isPublic && !hasJsonProperty && !mpInclude {
		return
	}

	// Skip override properties as they are inherited members
	if isOverride {
		return
	}

	// Skip static properties as they are typically not part of data transfer
	if isStatic {
		return
	}

	// Get type
	typeNode := node.ChildByFieldName("type")
	if typeNode == nil {
		return
	}
	propType := p.getNodeText(typeNode, source)

	// Get name
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return
	}
	propName := p.getNodeText(nameNode, source)

	// Check for get/set accessors
	hasGetter := false
	hasSetter := false
	accessorList := node.ChildByFieldName("accessors")
	if accessorList != nil {
		for i := 0; i < int(accessorList.ChildCount()); i++ {
			accessor := accessorList.Child(i)
			if accessor.Type() == "accessor_declaration" {
				accessorText := p.getNodeText(accessor, source)
				if strings.Contains(accessorText, "get") {
					hasGetter = true
				}
				if strings.Contains(accessorText, "set") {
					hasSetter = true
				}
			}
		}
	}

	order := *declOrder
	*declOrder++
	tags := make([]string, 0)
	if hasJsonProperty {
		tags = append(tags, "JsonProperty")
	}
	var defaultValue *string
	if raw, ok := p.extractAttributeArg(node, source, "DefaultValue"); ok {
		defaultValue = &raw
	}
	var jsonConverter string
	if arg, ok := p.extractAttributeArg(node, source, "JsonConverter"); ok {
		jsonConverter = stripTypeofShortName(arg)
	}
	var jsonName *string
	var jsonNullHandling, jsonDefaultHandling string
	if hasJsonProperty {
		if raw, ok := p.extractAttributeArg(node, source, "JsonProperty"); ok {
			jsonName, jsonNullHandling, jsonDefaultHandling = parseJsonPropertyArgs(raw)
		}
	}
	class.Properties = append(class.Properties, types.PropertyInfo{
		Name:                      propName,
		Type:                      propType,
		Tags:                      tags,
		Attributes:                propAttrs,
		Modifiers:                 modifiers,
		DeclOrder:                 order,
		HasGetter:                 hasGetter,
		HasSetter:                 hasSetter,
		DefaultValue:              defaultValue,
		JsonConverter:             jsonConverter,
		JsonIgnore:                jsonIgnore,
		MemoryPackIgnore:          mpIgnore,
		MemoryPackInclude:         mpInclude,
		HasMemoryPackOrder:        hasMPOrder,
		MemoryPackOrder:           mpOrder,
		MemoryPackCustomFormatter: mpCustomFormatter,
		JsonName:                  jsonName,
		JsonNullHandling:          jsonNullHandling,
		JsonDefaultHandling:       jsonDefaultHandling,
	})
}

// extractMethod extracts method signature information
func (p *Parser) extractMethod(node *sitter.Node, source []byte, class *types.ClassInfo) {
	// Get return type (tree-sitter-c-sharp uses "returns"; fall back to "type")
	returnTypeNode := node.ChildByFieldName("returns")
	if returnTypeNode == nil {
		returnTypeNode = node.ChildByFieldName("type")
	}
	returnType := ""
	if returnTypeNode != nil {
		returnType = p.getNodeText(returnTypeNode, source)
	}

	// Get name
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return
	}
	methodName := p.getNodeText(nameNode, source)

	// Get parameters
	parameters := make([]types.ParameterInfo, 0)
	paramsNode := node.ChildByFieldName("parameters")
	if paramsNode != nil {
		p.extractParameters(paramsNode, source, &parameters)
	}

	class.Methods = append(class.Methods, types.MethodInfo{
		Name:       methodName,
		ReturnType: returnType,
		Parameters: parameters,
		Modifiers:  p.extractModifiers(node, source),
	})
}

// extractParameters extracts method parameters
func (p *Parser) extractParameters(paramsNode *sitter.Node, source []byte, parameters *[]types.ParameterInfo) {
	for i := 0; i < int(paramsNode.ChildCount()); i++ {
		param := paramsNode.Child(i)
		if param.Type() == "parameter" {
			typeNode := param.ChildByFieldName("type")
			nameNode := param.ChildByFieldName("name")

			if typeNode != nil && nameNode != nil {
				paramType := p.getNodeText(typeNode, source)
				paramName := p.getNodeText(nameNode, source)

				*parameters = append(*parameters, types.ParameterInfo{
					Name: paramName,
					Type: paramType,
				})
			}
		}
	}
}

// extractModifiers extracts modifiers (public, private, static, etc.)
func (p *Parser) extractModifiers(node *sitter.Node, source []byte) []string {
	modifiers := make([]string, 0)

	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		if child.Type() == "modifier" || child.Type() == "public" ||
			child.Type() == "private" || child.Type() == "protected" ||
			child.Type() == "static" || child.Type() == "readonly" ||
			child.Type() == "event" {
			modifier := p.getNodeText(child, source)
			modifiers = append(modifiers, modifier)
		}
	}

	return modifiers
}

// getNodeText extracts text from a node
func (p *Parser) getNodeText(node *sitter.Node, source []byte) string {
	return string(source[node.StartByte():node.EndByte()])
}

// attributeListsForNode returns attribute_list nodes attached to node (both its own
// children and immediately contiguous preceding attribute_list siblings).
func (p *Parser) attributeListsForNode(node *sitter.Node) []*sitter.Node {
	var lists []*sitter.Node
	if parent := node.Parent(); parent != nil {
		nodeIdx := -1
		for i := 0; i < int(parent.ChildCount()); i++ {
			if parent.Child(i).Equal(node) {
				nodeIdx = i
				break
			}
		}
		if nodeIdx > 0 {
			var preceding []*sitter.Node
			for i := nodeIdx - 1; i >= 0; i-- {
				child := parent.Child(i)
				if child.Type() == "attribute_list" {
					preceding = append(preceding, child)
					continue
				}
				if child.Type() == "comment" {
					continue
				}
				break
			}
			for i := len(preceding) - 1; i >= 0; i-- {
				lists = append(lists, preceding[i])
			}
		}
	}
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		if child.Type() == "attribute_list" {
			lists = append(lists, child)
		}
	}
	return lists
}

// hasExactAttribute checks if a node has an attribute whose short identifier
// matches attrName (or attrName+"Attribute").
func (p *Parser) hasExactAttribute(node *sitter.Node, source []byte, attrName string) bool {
	for _, listNode := range p.attributeListsForNode(node) {
		for _, attr := range p.attributesInList(listNode, source) {
			if matchesAttributeName(attr.name, attrName) {
				return true
			}
		}
	}
	return false
}

// extractAttributeArg returns the raw text inside the parentheses of the named
// attribute, e.g. for `[DefaultValue(-1)]` and attrName="DefaultValue" it
// returns ("-1", true). For `[DefaultValue("foo")]` it returns (`"foo"`, true).
// Returns ("", false) when the attribute is absent or has no argument list.
func (p *Parser) extractAttributeArg(node *sitter.Node, source []byte, attrName string) (string, bool) {
	args := p.extractAllAttributeArgs(node, source, attrName)
	if len(args) == 0 {
		return "", false
	}
	return args[0], true
}

// extractAllAttributeArgs returns the raw argument strings of every matching
// attribute on node in declaration order.
func (p *Parser) extractAllAttributeArgs(node *sitter.Node, source []byte, attrName string) []string {
	var args []string
	for _, listNode := range p.attributeListsForNode(node) {
		for _, attr := range p.attributesInList(listNode, source) {
			if matchesAttributeName(attr.name, attrName) && attr.hasArgs {
				args = append(args, attr.args)
			}
		}
	}
	return args
}

// extractMemoryPackOrder parses [MemoryPackOrder(n)] on a member node.
func (p *Parser) extractMemoryPackOrder(node *sitter.Node, source []byte) (bool, int) {
	if !p.hasExactAttribute(node, source, "MemoryPackOrder") {
		return false, 0
	}
	arg, ok := p.extractAttributeArg(node, source, "MemoryPackOrder")
	if !ok {
		return true, 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(arg))
	if err != nil {
		return true, 0
	}
	return true, n
}

// extractAttributeNames returns all attribute names attached to node.
func (p *Parser) extractAttributeNames(node *sitter.Node, source []byte) []string {
	var names []string
	for _, listNode := range p.attributeListsForNode(node) {
		for _, attr := range p.attributesInList(listNode, source) {
			names = append(names, attr.name)
		}
	}
	return names
}

// extractCustomFormatterAttributes returns non-generated MemoryPack custom formatter
// attribute names found on node (e.g., [MemoryPackCustomFormatter], [MemoryPackFormatter],
// or custom [*Formatter] attributes excluding JsonConverter).
func (p *Parser) extractCustomFormatterAttributes(node *sitter.Node, source []byte) []string {
	var found []string
	for _, listNode := range p.attributeListsForNode(node) {
		for _, attr := range p.attributesInList(listNode, source) {
			short := shortAttributeName(attr.name)
			if short == "MemoryPackCustomFormatter" ||
				short == "MemoryPackFormatter" ||
				(strings.HasSuffix(short, "Formatter") && short != "JsonConverter") {
				found = append(found, attr.name)
			}
		}
	}
	return found
}

type parsedAttribute struct {
	name    string
	args    string
	hasArgs bool
}

func (p *Parser) attributesInList(listNode *sitter.Node, source []byte) []parsedAttribute {
	var result []parsedAttribute
	for i := 0; i < int(listNode.ChildCount()); i++ {
		child := listNode.Child(i)
		if child.Type() != "attribute" {
			continue
		}
		nameNode := child.ChildByFieldName("name")
		if nameNode == nil {
			continue
		}
		name := strings.TrimSpace(p.getNodeText(nameNode, source))
		if name == "" {
			continue
		}
		// Strip generic type params on attribute name if present (e.g. MemoryPackCustomFormatter<T>).
		if idx := strings.IndexByte(name, '<'); idx >= 0 {
			name = strings.TrimSpace(name[:idx])
		}
		attr := parsedAttribute{name: name}
		for j := 0; j < int(child.ChildCount()); j++ {
			sub := child.Child(j)
			if sub.Type() == "attribute_argument_list" {
				raw := strings.TrimSpace(p.getNodeText(sub, source))
				if strings.HasPrefix(raw, "(") && strings.HasSuffix(raw, ")") {
					attr.args = strings.TrimSpace(raw[1 : len(raw)-1])
					attr.hasArgs = true
				}
				break
			}
		}
		result = append(result, attr)
	}
	return result
}

func shortAttributeName(name string) string {
	s := strings.TrimSpace(name)
	if idx := strings.LastIndexByte(s, '.'); idx >= 0 {
		s = s[idx+1:]
	}
	s = strings.TrimSuffix(s, "Attribute")
	return s
}

func matchesAttributeName(actual, want string) bool {
	return shortAttributeName(actual) == shortAttributeName(want)
}

func parseBackingFieldName(fieldName string) (string, bool) {
	if strings.HasPrefix(fieldName, "_") && strings.HasSuffix(fieldName, "_k__BackingField") {
		prop := fieldName[1 : len(fieldName)-len("_k__BackingField")]
		if prop != "" {
			return prop, true
		}
	}
	if strings.HasSuffix(fieldName, "k__BackingField") {
		prop := strings.TrimSuffix(fieldName, "k__BackingField")
		prop = strings.Trim(prop, "<>_")
		if prop != "" {
			return prop, true
		}
	}
	return "", false
}

func parseMemoryPackGenerateType(arg string) string {
	for _, chunk := range splitTopLevelCommas(arg) {
		chunk = strings.TrimSpace(chunk)
		if chunk == "" {
			continue
		}
		if _, val, ok := strings.Cut(chunk, "="); ok {
			chunk = strings.TrimSpace(val)
		}
		if strings.Contains(chunk, "GenerateType.") {
			return stripEnumQualifier(chunk)
		}
	}
	return stripEnumQualifier(arg)
}

func parseMemoryPackUnionArg(arg string) (types.MemoryPackUnion, bool) {
	parts := splitTopLevelCommas(arg)
	if len(parts) < 2 {
		return types.MemoryPackUnion{}, false
	}
	tagVal, err := strconv.ParseUint(strings.TrimSpace(parts[0]), 0, 16)
	if err != nil {
		return types.MemoryPackUnion{}, false
	}
	subType := stripTypeof(parts[1])
	if subType == "" {
		return types.MemoryPackUnion{}, false
	}
	return types.MemoryPackUnion{
		Tag:  uint16(tagVal),
		Type: subType,
	}, true
}

func stripTypeof(arg string) string {
	s := strings.TrimSpace(arg)
	if strings.HasPrefix(s, "typeof(") && strings.HasSuffix(s, ")") {
		s = strings.TrimSpace(s[len("typeof(") : len(s)-1])
	}
	return s
}

// stripTypeofShortName extracts the short type name from a `typeof(X)` argument.
// Inputs like "typeof(StringEnumConverter)" or "typeof(MX.X.KillLogCollectionConverter)"
// return "StringEnumConverter" or "KillLogCollectionConverter" respectively. If the
// argument is not a typeof(...) expression, the trimmed input is returned unchanged.
func stripTypeofShortName(arg string) string {
	s := strings.TrimSpace(arg)
	if strings.HasPrefix(s, "typeof(") && strings.HasSuffix(s, ")") {
		s = strings.TrimSpace(s[len("typeof(") : len(s)-1])
	}
	if i := strings.LastIndex(s, "."); i >= 0 {
		s = s[i+1:]
	}
	return s
}

// parseJsonPropertyArgs parses the raw arg-list of a [JsonProperty(...)] attribute
// and returns the wire name (positional ctor or PropertyName named arg) plus the
// explicit Handling enum names. Empty Handling string means "not specified". Any
// unknown named arg is silently ignored.
func parseJsonPropertyArgs(arg string) (name *string, nullHandling, defaultHandling string) {
	for _, chunk := range splitTopLevelCommas(arg) {
		chunk = strings.TrimSpace(chunk)
		if chunk == "" {
			continue
		}
		if chunk[0] == '"' {
			if s, ok := decodeCSStringLiteral(chunk); ok {
				v := s
				name = &v
			}
			continue
		}
		rawKey, rawVal, ok := strings.Cut(chunk, "=")
		if !ok {
			continue
		}
		key := strings.TrimSpace(rawKey)
		val := strings.TrimSpace(rawVal)
		switch key {
		case "PropertyName":
			if s, ok := decodeCSStringLiteral(val); ok {
				v := s
				name = &v
			}
		case "NullValueHandling":
			nullHandling = stripEnumQualifier(val)
		case "DefaultValueHandling":
			defaultHandling = stripEnumQualifier(val)
		}
	}
	return
}

// splitTopLevelCommas splits text at commas that are not nested inside parens
// or string literals. Single-quoted char literals are also balanced.
func splitTopLevelCommas(text string) []string {
	var parts []string
	depth := 0
	inStr := byte(0)
	start := 0
	for i := 0; i < len(text); i++ {
		c := text[i]
		if inStr != 0 {
			if c == '\\' && i+1 < len(text) {
				i++
				continue
			}
			if c == inStr {
				inStr = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			inStr = c
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, text[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, text[start:])
	return parts
}

// decodeCSStringLiteral decodes a C# regular string literal "..." with the
// common escapes (\" \\ \n \r \t \0). Returns ok=false if input is not a
// quoted regular string.
func decodeCSStringLiteral(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return "", false
	}
	body := s[1 : len(s)-1]
	var b strings.Builder
	b.Grow(len(body))
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c != '\\' || i+1 >= len(body) {
			b.WriteByte(c)
			continue
		}
		i++
		switch body[i] {
		case '"':
			b.WriteByte('"')
		case '\\':
			b.WriteByte('\\')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case '0':
			b.WriteByte(0)
		default:
			b.WriteByte('\\')
			b.WriteByte(body[i])
		}
	}
	return b.String(), true
}

// stripEnumQualifier turns "NullValueHandling.Ignore" into "Ignore"; bare
// "Ignore" passes through unchanged. Whitespace trimmed.
func stripEnumQualifier(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, "."); i >= 0 {
		s = s[i+1:]
	}
	return s
}

// isValidIdentifier checks if a name is a valid Go identifier
func (p *Parser) isValidIdentifier(name string) bool {
	// Skip compiler-generated and anonymous types
	if strings.Contains(name, "<") || strings.Contains(name, ">") {
		return false
	}
	if strings.HasPrefix(name, "<>") {
		return false
	}
	return true
}

func parseTrailingRVARanges(node *sitter.Node, source []byte) []types.RVARange {
	start := int(node.EndByte())
	if start < 0 || start >= len(source) {
		return nil
	}
	end := start
	for end < len(source) && source[end] != '\n' && source[end] != '\r' {
		end++
	}
	rest := strings.TrimSpace(string(source[start:end]))
	if !strings.HasPrefix(rest, "//") {
		return nil
	}
	comment := strings.TrimSpace(strings.TrimPrefix(rest, "//"))
	if comment == "" {
		return nil
	}
	tokens := strings.Fields(comment)
	if len(tokens) == 0 {
		return nil
	}
	ranges := make([]types.RVARange, 0, len(tokens))
	for _, tok := range tokens {
		r, ok := parseRVARangeToken(tok)
		if !ok {
			return nil
		}
		ranges = append(ranges, r)
	}
	return ranges
}

func parseRVARangeToken(tok string) (types.RVARange, bool) {
	rawStart, rawEnd, ok := strings.Cut(tok, "-")
	if !ok || strings.Contains(rawEnd, "-") {
		return types.RVARange{}, false
	}
	s, ok := parseHexAddress(rawStart)
	if !ok {
		return types.RVARange{}, false
	}
	e, ok := parseHexAddress(rawEnd)
	if !ok {
		return types.RVARange{}, false
	}
	if s == 0 || e <= s {
		return types.RVARange{}, false
	}
	return types.RVARange{Start: s, End: e}, true
}

func parseHexAddress(s string) (uint64, bool) {
	if len(s) < 3 || s[0] != '0' || (s[1] != 'x' && s[1] != 'X') {
		return 0, false
	}
	v, err := strconv.ParseUint(s[2:], 16, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}
