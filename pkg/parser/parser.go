package parser

import (
	"context"
	"fmt"
	"os"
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
	p.extractClassesWithParent(node, source, currentNamespace, "", classes)
}

// extractClassesWithParent recursively extracts class declarations, tracking parent class name for nested classes
func (p *Parser) extractClassesWithParent(node *sitter.Node, source []byte, currentNamespace string, parentClassName string, classes *[]*types.ClassInfo) {
	nodeType := node.Type()

	switch nodeType {
	case "namespace_declaration":
		// Extract namespace name
		nameNode := node.ChildByFieldName("name")
		if nameNode != nil {
			namespace := p.getNodeText(nameNode, source)
			// Recursively process children with new namespace context
			for i := 0; i < int(node.ChildCount()); i++ {
				child := node.Child(i)
				p.extractClassesWithParent(child, source, namespace, "", classes)
			}
		}
		return

	case "class_declaration", "interface_declaration", "struct_declaration", "enum_declaration":
		// Extract class/interface/struct/enum
		class := p.extractClass(node, source, currentNamespace)
		if class != nil && p.isValidIdentifier(class.Name) {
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
					p.extractClassesWithParent(child, source, currentNamespace, class.Name, classes)
				}
			}
		}
		return
	}

	// Recursively process children
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		p.extractClassesWithParent(child, source, currentNamespace, parentClassName, classes)
	}
}

// extractClass extracts ClassInfo from a class_declaration node
func (p *Parser) extractClass(node *sitter.Node, source []byte, namespace string) *types.ClassInfo {
	// Get class name
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return nil
	}
	name := p.getNodeText(nameNode, source)

	// Check if it's an interface or enum
	isInterface := node.Type() == "interface_declaration"
	isEnum := node.Type() == "enum_declaration"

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
		IsAbstract:  isAbstract,
		BaseTypes:   make([]string, 0),
		Fields:      make([]types.FieldInfo, 0),
		Properties:  make([]types.PropertyInfo, 0),
		Methods:     make([]types.MethodInfo, 0),
		EnumValues:  make([]types.EnumValue, 0),
	}

	// Extract type-level [JsonConverter(typeof(X))] for both enums and reference
	// classes. Stored as the short converter name so internal handlers can route
	// (see pkg/converter/jsonconv).
	if arg, ok := p.extractAttributeArg(node, source, "JsonConverter"); ok {
		class.JsonConverter = stripTypeofShortName(arg)
	}

	// For enums, extract enum members
	if isEnum {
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
	for i := 0; i < int(bodyNode.ChildCount()); i++ {
		member := bodyNode.Child(i)

		switch member.Type() {
		case "field_declaration":
			p.extractField(member, source, class)
		case "property_declaration":
			p.extractProperty(member, source, class)
		case "method_declaration":
			p.extractMethod(member, source, class)
		}
	}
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
func (p *Parser) extractField(node *sitter.Node, source []byte, class *types.ClassInfo) {
	// Skip fields with [JsonIgnore] attribute
	if p.hasAttribute(node, source, "JsonIgnore") {
		return
	}

	// Include non-public fields if they have [JsonProperty]
	// This matches Newtonsoft.Json behavior where a private field annotated with [JsonProperty]
	// is still serialized.
	hasJsonProperty := p.hasAttribute(node, source, "JsonProperty")

	// Only include public fields unless explicitly opted-in via [JsonProperty]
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
	if !isPublic && !hasJsonProperty {
		return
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
				Name:                fieldName,
				Type:                fieldType,
				Tags:                tags,
				Modifiers:           modifiers,
				DefaultValue:        defaultValue,
				JsonConverter:       jsonConverter,
				JsonName:            jsonName,
				JsonNullHandling:    jsonNullHandling,
				JsonDefaultHandling: jsonDefaultHandling,
			})
		}
	}
}

// extractProperty extracts property information
func (p *Parser) extractProperty(node *sitter.Node, source []byte, class *types.ClassInfo) {
	// Skip properties with [JsonIgnore] attribute
	if p.hasAttribute(node, source, "JsonIgnore") {
		return
	}

	// Include non-public properties if they have [JsonProperty]
	hasJsonProperty := p.hasAttribute(node, source, "JsonProperty")

	// Only include public properties unless explicitly opted-in via [JsonProperty],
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

	// Skip non-public properties unless explicitly opted-in via [JsonProperty]
	if !isPublic && !hasJsonProperty {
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
		Name:                propName,
		Type:                propType,
		Tags:                tags,
		Modifiers:           modifiers,
		HasGetter:           hasGetter,
		HasSetter:           hasSetter,
		DefaultValue:        defaultValue,
		JsonConverter:       jsonConverter,
		JsonName:            jsonName,
		JsonNullHandling:    jsonNullHandling,
		JsonDefaultHandling: jsonDefaultHandling,
	})
}

// extractMethod extracts method signature information
func (p *Parser) extractMethod(node *sitter.Node, source []byte, class *types.ClassInfo) {
	// Get return type
	returnTypeNode := node.ChildByFieldName("type")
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

// hasAttribute checks if a node has a specific attribute (e.g., "JsonIgnore")
func (p *Parser) hasAttribute(node *sitter.Node, source []byte, attrName string) bool {
	// First, check if the node itself has an attribute_list child
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		if child.Type() == "attribute_list" {
			text := p.getNodeText(child, source)
			if strings.Contains(text, attrName) {
				return true
			}
		}
	}

	// Check previous siblings for attribute_list
	parent := node.Parent()
	if parent == nil {
		return false
	}

	// Iterate through parent's children to find attributes before this node
	foundNode := false
	for i := 0; i < int(parent.ChildCount()); i++ {
		child := parent.Child(i)

		// Check if this is an attribute_list that comes before our node
		if child.Type() == "attribute_list" && !foundNode {
			text := p.getNodeText(child, source)
			// Simple check: does the attribute list contain the attribute name?
			if strings.Contains(text, attrName) {
				return true
			}
		}

		// Mark when we reach the target node
		if child.Equal(node) {
			foundNode = true
		}
	}

	return false
}

// extractAttributeArg returns the raw text inside the parentheses of the named
// attribute, e.g. for `[DefaultValue(-1)]` and attrName="DefaultValue" it
// returns ("-1", true). For `[DefaultValue("foo")]` it returns (`"foo"`, true).
// Returns ("", false) when the attribute is absent or has no argument list.
//
// Searches the same locations as hasAttribute: the node's own attribute_list
// children plus attribute_lists that appear before the node in its parent.
func (p *Parser) extractAttributeArg(node *sitter.Node, source []byte, attrName string) (string, bool) {
	check := func(listNode *sitter.Node) (string, bool) {
		text := p.getNodeText(listNode, source)
		return findAttributeArg(text, attrName)
	}

	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		if child.Type() == "attribute_list" {
			if arg, ok := check(child); ok {
				return arg, true
			}
		}
	}

	parent := node.Parent()
	if parent == nil {
		return "", false
	}

	foundNode := false
	for i := 0; i < int(parent.ChildCount()); i++ {
		child := parent.Child(i)
		if child.Type() == "attribute_list" && !foundNode {
			if arg, ok := check(child); ok {
				return arg, true
			}
		}
		if child.Equal(node) {
			foundNode = true
		}
	}
	return "", false
}

// findAttributeArg scans an attribute_list text (e.g. `[JsonProperty, DefaultValue(-1)]`)
// for an attribute named attrName and returns the raw argument text inside its
// outermost parentheses, balancing nested () "" ” so commas inside literals or
// nested constructors don't terminate the scan early.
func findAttributeArg(text, attrName string) (string, bool) {
	for i := 0; i+len(attrName) <= len(text); i++ {
		if text[i:i+len(attrName)] != attrName {
			continue
		}
		// Ensure the match is a whole identifier (preceded by non-identifier char,
		// followed by '(' optionally after whitespace).
		if i > 0 && isIdentChar(text[i-1]) {
			continue
		}
		j := i + len(attrName)
		for j < len(text) && (text[j] == ' ' || text[j] == '\t') {
			j++
		}
		if j >= len(text) || text[j] != '(' {
			continue
		}
		// Walk balanced parens from j.
		depth := 0
		start := j + 1
		inStr := byte(0)
		for k := j; k < len(text); k++ {
			c := text[k]
			if inStr != 0 {
				if c == '\\' && k+1 < len(text) {
					k++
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
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					return strings.TrimSpace(text[start:k]), true
				}
			}
		}
		return "", false
	}
	return "", false
}

func isIdentChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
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
