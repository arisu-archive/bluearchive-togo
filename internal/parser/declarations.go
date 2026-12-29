package parser

import (
	"slices"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"

	sitter "github.com/smacker/go-tree-sitter"
)

type fileExtractor struct {
	source  []byte
	classes []*csharp.ClassInfo
}

type walkScope struct {
	namespace   string
	parentClass string
	usings      []string
}

const (
	nodeFieldName         = "name"
	nodeFieldBody         = "body"
	nodeFieldType         = "type"
	nodeFieldValue        = "value"
	nodeTypeModifier      = "modifier"
	nodeTypeAttributeList = "attribute_list"
	attrJsonConverter     = "JsonConverter"
	attrJsonIgnore        = "JsonIgnore"
	attrJsonProperty      = "JsonProperty"
	attrDefaultValue      = "DefaultValue"
	attrMemoryPackable    = "MemoryPackable"
	attrMemoryPackUnion   = "MemoryPackUnion"
	attrMemoryPackIgnore  = "MemoryPackIgnore"
	attrMemoryPackInclude = "MemoryPackInclude"
	attrMemoryPackOrder   = "MemoryPackOrder"
	modifierPublic        = "public"
	modifierStatic        = "static"
	modifierOverride      = "override"
)

func (e *fileExtractor) text(node *sitter.Node) string {
	return string(e.source[node.StartByte():node.EndByte()])
}

func (e *fileExtractor) walk(node *sitter.Node, scope walkScope) {
	nodeType := node.Type()
	scopeUsings := e.collectScopeUsings(node, nodeType, scope.usings)

	switch nodeType {
	case "namespace_declaration":
		nameNode := node.ChildByFieldName(nodeFieldName)
		if nameNode == nil {
			return
		}
		nsScope := walkScope{
			namespace: e.text(nameNode),
			usings:    scopeUsings,
		}
		for i := range int(node.ChildCount()) {
			e.walk(node.Child(i), nsScope)
		}
		return

	case "class_declaration", "interface_declaration", "struct_declaration", "enum_declaration":
		e.visitTypeDeclaration(node, walkScope{
			namespace:   scope.namespace,
			parentClass: scope.parentClass,
			usings:      scopeUsings,
		})
		return
	}

	childScope := walkScope{
		namespace:   scope.namespace,
		parentClass: scope.parentClass,
		usings:      scopeUsings,
	}
	for i := range int(node.ChildCount()) {
		e.walk(node.Child(i), childScope)
	}
}

func (e *fileExtractor) collectScopeUsings(node *sitter.Node, nodeType string, inherited []string) []string {
	if nodeType != "compilation_unit" && nodeType != "namespace_declaration" && nodeType != "declaration_list" {
		return inherited
	}
	scopeUsings := inherited
	for i := range int(node.ChildCount()) {
		child := node.Child(i)
		if child.Type() != "using_directive" {
			continue
		}
		if ns := e.extractUsingNamespace(child); ns != "" {
			scopeUsings = append(slices.Clone(scopeUsings), ns)
		}
	}
	return scopeUsings
}

func (e *fileExtractor) visitTypeDeclaration(node *sitter.Node, scope walkScope) {
	class := e.extractClass(node, scope.namespace)
	if class == nil || !isValidIdentifier(class.Name) {
		return
	}
	if len(scope.usings) > 0 {
		class.Usings = slices.Clone(scope.usings)
	}
	if scope.parentClass != "" {
		class.Name = scope.parentClass + "_" + class.Name
	}
	e.classes = append(e.classes, class)

	bodyNode := node.ChildByFieldName(nodeFieldBody)
	if bodyNode == nil {
		return
	}
	nestedScope := walkScope{
		namespace:   scope.namespace,
		parentClass: class.Name,
		usings:      scope.usings,
	}
	for i := range int(bodyNode.ChildCount()) {
		e.walk(bodyNode.Child(i), nestedScope)
	}
}

func (e *fileExtractor) extractUsingNamespace(node *sitter.Node) string {
	text := strings.TrimSpace(e.text(node))
	text = strings.TrimPrefix(text, "global ")
	text = strings.TrimPrefix(text, "using ")
	text = strings.TrimSuffix(text, ";")
	text = strings.TrimSpace(text)
	if text == "" || strings.HasPrefix(text, "static ") || strings.Contains(text, "=") {
		return ""
	}
	return text
}

func (e *fileExtractor) extractClass(node *sitter.Node, namespace string) *csharp.ClassInfo {
	nameNode := node.ChildByFieldName(nodeFieldName)
	if nameNode == nil {
		return nil
	}

	isEnum := node.Type() == "enum_declaration"
	class := &csharp.ClassInfo{
		Name:        e.text(nameNode),
		Namespace:   namespace,
		IsInterface: node.Type() == "interface_declaration",
		IsEnum:      isEnum,
		IsStruct:    node.Type() == "struct_declaration",
		IsFlags:     e.hasExactAttribute(node, "Flags"),
		IsAbstract:  e.hasModifier(node, "abstract"),
		BaseTypes:   make([]string, 0),
		Fields:      make([]csharp.FieldInfo, 0),
		Properties:  make([]csharp.PropertyInfo, 0),
		Methods:     make([]csharp.MethodInfo, 0),
		EnumValues:  make([]csharp.EnumValue, 0),
	}

	e.extractClassAttributes(node, class)

	if isEnum {
		class.EnumUnderlyingType = e.extractEnumUnderlyingType(node)
		if bodyNode := node.ChildByFieldName(nodeFieldBody); bodyNode != nil {
			e.extractEnumMembers(bodyNode, class)
		}
		return class
	}

	for i := range int(node.ChildCount()) {
		child := node.Child(i)
		if child.Type() == "base_list" {
			e.extractBaseTypes(child, &class.BaseTypes)
			break
		}
	}

	if bodyNode := node.ChildByFieldName(nodeFieldBody); bodyNode != nil {
		e.extractMembers(bodyNode, class)
	}
	return class
}

func (e *fileExtractor) extractClassAttributes(node *sitter.Node, class *csharp.ClassInfo) {
	if arg, ok := e.extractAttributeArg(node, attrJsonConverter); ok {
		class.JsonConverter = stripTypeofShortName(arg)
	}
	if e.hasExactAttribute(node, attrMemoryPackable) {
		class.IsMemoryPackable = true
		if arg, ok := e.extractAttributeArg(node, attrMemoryPackable); ok {
			class.MemoryPackGenerateType = parseMemoryPackGenerateType(arg)
		}
	}
	for _, arg := range e.extractAllAttributeArgs(node, attrMemoryPackUnion) {
		if union, ok := parseMemoryPackUnionArg(arg); ok {
			class.MemoryPackUnions = append(class.MemoryPackUnions, union)
		}
	}
	class.MemoryPackCustomFormatters = e.extractCustomFormatterAttributes(node)
	class.Attributes = e.extractAttributeNames(node)
}

func (e *fileExtractor) hasModifier(node *sitter.Node, target string) bool {
	for i := range int(node.ChildCount()) {
		child := node.Child(i)
		if child.Type() == nodeTypeModifier && e.text(child) == target {
			return true
		}
	}
	return false
}

func (e *fileExtractor) extractBaseTypes(node *sitter.Node, baseTypes *[]string) {
	for i := range int(node.ChildCount()) {
		child := node.Child(i)
		if child.Type() == "," || child.Type() == ":" {
			continue
		}
		if baseType := strings.TrimSpace(e.text(child)); baseType != "" {
			*baseTypes = append(*baseTypes, baseType)
		}
	}
}

func (e *fileExtractor) extractEnumUnderlyingType(node *sitter.Node) string {
	sawColon := false
	for i := range int(node.ChildCount()) {
		child := node.Child(i)
		switch child.Type() {
		case "base_list":
			var bases []string
			e.extractBaseTypes(child, &bases)
			if len(bases) > 0 {
				return bases[0]
			}
		case ":":
			sawColon = true
		default:
			if sawColon && child.Type() != "enum_member_declaration_list" && child.Type() != "{" {
				if text := strings.TrimSpace(e.text(child)); text != "" {
					return text
				}
			}
		}
	}
	return ""
}

func (e *fileExtractor) extractEnumMembers(bodyNode *sitter.Node, class *csharp.ClassInfo) {
	for i := range int(bodyNode.ChildCount()) {
		member := bodyNode.Child(i)
		if member.Type() != "enum_member_declaration" {
			continue
		}
		nameNode := member.ChildByFieldName(nodeFieldName)
		if nameNode == nil {
			continue
		}
		memberValue := ""
		if valueNode := member.ChildByFieldName(nodeFieldValue); valueNode != nil {
			memberValue = strings.TrimSpace(e.text(valueNode))
		}
		class.EnumValues = append(class.EnumValues, csharp.EnumValue{
			Name:  e.text(nameNode),
			Value: memberValue,
		})
	}
}

func isValidIdentifier(name string) bool {
	if strings.Contains(name, "<") || strings.Contains(name, ">") {
		return false
	}
	return !strings.HasPrefix(name, "<>")
}
