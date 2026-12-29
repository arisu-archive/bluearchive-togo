package parser

import (
	"slices"
	"strconv"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"

	sitter "github.com/smacker/go-tree-sitter"
)

type parsedAttribute struct {
	name    string
	args    string
	hasArgs bool
}

func attributeListsForNode(node *sitter.Node) []*sitter.Node {
	var lists []*sitter.Node
	lists = append(lists, precedingAttributeLists(node)...)
	for i := range int(node.ChildCount()) {
		child := node.Child(i)
		if child.Type() == nodeTypeAttributeList {
			lists = append(lists, child)
		}
	}
	return lists
}

func precedingAttributeLists(node *sitter.Node) []*sitter.Node {
	parent := node.Parent()
	if parent == nil {
		return nil
	}
	nodeIdx := -1
	for i := range int(parent.ChildCount()) {
		if parent.Child(i).Equal(node) {
			nodeIdx = i
			break
		}
	}
	if nodeIdx <= 0 {
		return nil
	}
	var preceding []*sitter.Node
	for i := nodeIdx - 1; i >= 0; i-- {
		child := parent.Child(i)
		if child.Type() == nodeTypeAttributeList {
			preceding = append(preceding, child)
			continue
		}
		if child.Type() == "comment" {
			continue
		}
		break
	}
	lists := make([]*sitter.Node, 0, len(preceding))
	for _, item := range slices.Backward(preceding) {
		lists = append(lists, item)
	}
	return lists
}

func (e *fileExtractor) hasExactAttribute(node *sitter.Node, attrName string) bool {
	for _, listNode := range attributeListsForNode(node) {
		for _, attr := range e.attributesInList(listNode) {
			if matchesAttributeName(attr.name, attrName) {
				return true
			}
		}
	}
	return false
}

func (e *fileExtractor) extractAttributeArg(node *sitter.Node, attrName string) (string, bool) {
	args := e.extractAllAttributeArgs(node, attrName)
	if len(args) == 0 {
		return "", false
	}
	return args[0], true
}

func (e *fileExtractor) extractAllAttributeArgs(node *sitter.Node, attrName string) []string {
	var args []string
	for _, listNode := range attributeListsForNode(node) {
		for _, attr := range e.attributesInList(listNode) {
			if matchesAttributeName(attr.name, attrName) && attr.hasArgs {
				args = append(args, attr.args)
			}
		}
	}
	return args
}

func (e *fileExtractor) extractMemoryPackOrder(node *sitter.Node) (bool, int) {
	if !e.hasExactAttribute(node, attrMemoryPackOrder) {
		return false, 0
	}
	arg, ok := e.extractAttributeArg(node, attrMemoryPackOrder)
	if !ok {
		return true, 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(arg))
	if err != nil {
		return true, 0
	}
	return true, n
}

func (e *fileExtractor) extractAttributeNames(node *sitter.Node) []string {
	var names []string
	for _, listNode := range attributeListsForNode(node) {
		for _, attr := range e.attributesInList(listNode) {
			names = append(names, attr.name)
		}
	}
	return names
}

func (e *fileExtractor) extractCustomFormatterAttributes(node *sitter.Node) []string {
	var found []string
	for _, listNode := range attributeListsForNode(node) {
		for _, attr := range e.attributesInList(listNode) {
			short := csharp.ShortAttributeName(attr.name)
			if short == "MemoryPackCustomFormatter" ||
				short == "MemoryPackFormatter" ||
				(strings.HasSuffix(short, "Formatter") && short != attrJsonConverter) {
				found = append(found, attr.name)
			}
		}
	}
	return found
}

func (e *fileExtractor) attributesInList(listNode *sitter.Node) []parsedAttribute {
	var result []parsedAttribute
	for i := range int(listNode.ChildCount()) {
		child := listNode.Child(i)
		if child.Type() != "attribute" {
			continue
		}
		nameNode := child.ChildByFieldName(nodeFieldName)
		if nameNode == nil {
			continue
		}
		name := strings.TrimSpace(e.text(nameNode))
		if name == "" {
			continue
		}
		if idx := strings.IndexByte(name, '<'); idx >= 0 {
			name = strings.TrimSpace(name[:idx])
		}
		attr := parsedAttribute{name: name}
		for j := range int(child.ChildCount()) {
			sub := child.Child(j)
			if sub.Type() != "attribute_argument_list" {
				continue
			}
			raw := strings.TrimSpace(e.text(sub))
			if strings.HasPrefix(raw, "(") && strings.HasSuffix(raw, ")") {
				attr.args = strings.TrimSpace(raw[1 : len(raw)-1])
				attr.hasArgs = true
			}
			break
		}
		result = append(result, attr)
	}
	return result
}

func matchesAttributeName(actual, want string) bool {
	return csharp.ShortAttributeName(actual) == csharp.ShortAttributeName(want)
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

func parseMemoryPackUnionArg(arg string) (csharp.MemoryPackUnion, bool) {
	parts := splitTopLevelCommas(arg)
	if len(parts) < 2 {
		return csharp.MemoryPackUnion{}, false
	}
	tagVal, err := strconv.ParseUint(strings.TrimSpace(parts[0]), 0, 16)
	if err != nil {
		return csharp.MemoryPackUnion{}, false
	}
	subType := stripTypeof(parts[1])
	if subType == "" {
		return csharp.MemoryPackUnion{}, false
	}
	return csharp.MemoryPackUnion{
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

func stripTypeofShortName(arg string) string {
	return csharp.ShortName(stripTypeof(arg))
}
