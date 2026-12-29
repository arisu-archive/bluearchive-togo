package memorypack

import (
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
)

// RVARange is a single [Start, End) method or accessor RVA interval parsed from
// an Il2CppInspector trailing comment (e.g. "// 0x089EB5DC-0x089EB5EC").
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

type fieldHelperCandidate struct {
	methodIndex    int
	fieldDeclOrder int
	rva            RVARange
}

type getterRangePair struct {
	first  RVARange
	second RVARange
}

type helperScanResult struct {
	helpersByStart  map[uint64][]fieldHelperCandidate
	nonHelperRanges []RVARange
}

// InferDiffableStructMemberOrder applies a deliberately conservative inference
// (not a C# language or metadata guarantee) to recover a leading unbacked
// get-only property's MemoryPack position on a [MemoryPackable] struct whose
// DiffableCs dump grouped all fields before properties.
//
// When any condition is absent or broken, lexical DeclOrder is left unchanged.
// Slice order of Fields and Properties is untouched so non-MemoryPack targets
// are unaffected.
func InferDiffableStructMemberOrder(class *csharp.ClassInfo, memberMeta []MemberRVAMeta) {
	if class == nil || !class.IsStruct || !class.IsMemoryPackable || class.IsEnum || class.IsInterface {
		return
	}

	fieldMembers, unbackedProps := PartitionMembers(class, false)
	if len(fieldMembers) == 0 || len(unbackedProps) != 2 {
		return
	}
	if unbackedProps[0].HasSetter || unbackedProps[1].HasSetter {
		return
	}

	fieldOrderByName, maxInstFieldDeclOrder, ok := collectInstanceFieldOrders(class.Fields)
	if !ok {
		return
	}

	u0, u1 := unbackedProps[0], unbackedProps[1]
	if u0.Raw.DeclOrder <= maxInstFieldDeclOrder ||
		u1.Raw.DeclOrder <= maxInstFieldDeclOrder ||
		u0.Raw.DeclOrder >= u1.Raw.DeclOrder {
		return
	}

	getters, ok := lookupGetterRanges(memberMeta, u0.PropIndex, u1.PropIndex)
	if !ok || getters.first.End >= getters.second.Start {
		return
	}

	scan := collectHelperCandidates(class, memberMeta, fieldOrderByName, [2]int{u0.PropIndex, u1.PropIndex})
	if rangesOverlapInterval(scan.nonHelperRanges, getters.first.End, getters.second.Start) {
		return
	}

	chain, usedMethods, ok := walkHelperChain(scan.helpersByStart, getters.first.End, getters.second.Start)
	if !ok || len(chain) < 2 {
		return
	}
	if hasUnchainedHelperOverlap(scan.helpersByStart, usedMethods, getters.first.End, getters.second.Start) {
		return
	}
	if !helperChainCoversFields(chain, fieldMembers) {
		return
	}

	promoteLeadingProperty(class, u0.PropIndex)
}

func collectInstanceFieldOrders(fields []csharp.FieldInfo) (map[string]int, int, bool) {
	fieldOrderByName := make(map[string]int, len(fields))
	maxInstFieldDeclOrder := -1
	instFieldCount := 0
	for _, f := range fields {
		if csharp.IsNonInstanceMember(f.Modifiers) {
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
			return nil, 0, false
		}
		fieldOrderByName[f.Name] = f.DeclOrder
	}
	if instFieldCount < 2 {
		return nil, 0, false
	}
	return fieldOrderByName, maxInstFieldDeclOrder, true
}

func lookupGetterRanges(memberMeta []MemberRVAMeta, prop0, prop1 int) (getterRangePair, bool) {
	propRangeByIdx := make(map[int]RVARange, len(memberMeta))
	for _, m := range memberMeta {
		if m.PropIndex >= 0 && len(m.Ranges) == 1 {
			propRangeByIdx[m.PropIndex] = m.Ranges[0]
		}
	}
	g0, ok0 := propRangeByIdx[prop0]
	g1, ok1 := propRangeByIdx[prop1]
	return getterRangePair{first: g0, second: g1}, ok0 && ok1
}

func collectHelperCandidates(
	class *csharp.ClassInfo,
	memberMeta []MemberRVAMeta,
	fieldOrderByName map[string]int,
	getterProps [2]int,
) helperScanResult {
	res := helperScanResult{
		helpersByStart: make(map[uint64][]fieldHelperCandidate),
	}
	for _, m := range memberMeta {
		if m.PropIndex == getterProps[0] || m.PropIndex == getterProps[1] {
			continue
		}
		if m.MethodIndex >= 0 && len(m.Ranges) == 1 {
			if fieldDeclOrder, ok := matchInstanceFieldHelper(class.Methods[m.MethodIndex], fieldOrderByName); ok {
				r := m.Ranges[0]
				res.helpersByStart[r.Start] = append(res.helpersByStart[r.Start], fieldHelperCandidate{
					methodIndex:    m.MethodIndex,
					fieldDeclOrder: fieldDeclOrder,
					rva:            r,
				})
				continue
			}
		}
		res.nonHelperRanges = append(res.nonHelperRanges, m.Ranges...)
	}
	return res
}

func rangesOverlapInterval(ranges []RVARange, start, end uint64) bool {
	for _, r := range ranges {
		if r.Start < end && r.End > start {
			return true
		}
	}
	return false
}

func walkHelperChain(
	helpersByStart map[uint64][]fieldHelperCandidate,
	start, end uint64,
) ([]fieldHelperCandidate, map[int]bool, bool) {
	cur := start
	var chain []fieldHelperCandidate
	usedMethods := make(map[int]bool)
	for cur < end {
		candidates := helpersByStart[cur]
		if len(candidates) != 1 {
			return nil, nil, false
		}
		next := candidates[0]
		if usedMethods[next.methodIndex] || next.rva.End > end {
			return nil, nil, false
		}
		usedMethods[next.methodIndex] = true
		chain = append(chain, next)
		cur = next.rva.End
	}
	if cur != end {
		return nil, nil, false
	}
	return chain, usedMethods, true
}

func hasUnchainedHelperOverlap(
	helpersByStart map[uint64][]fieldHelperCandidate,
	usedMethods map[int]bool,
	start, end uint64,
) bool {
	for _, list := range helpersByStart {
		for _, h := range list {
			if usedMethods[h.methodIndex] {
				continue
			}
			if h.rva.Start < end && h.rva.End > start {
				return true
			}
		}
	}
	return false
}

func helperChainCoversFields(chain []fieldHelperCandidate, fieldMembers []RawMember) bool {
	for i := 1; i < len(chain); i++ {
		if chain[i].fieldDeclOrder <= chain[i-1].fieldDeclOrder {
			return false
		}
	}
	lastFieldDeclOrder := chain[len(chain)-1].fieldDeclOrder
	for _, fm := range fieldMembers {
		if fm.DeclOrder > lastFieldDeclOrder {
			return false
		}
	}
	return true
}

func promoteLeadingProperty(class *csharp.ClassInfo, propIndex int) {
	for i := range class.Fields {
		class.Fields[i].DeclOrder++
	}
	for i := range class.Properties {
		if i == propIndex {
			class.Properties[i].DeclOrder = 0
		} else {
			class.Properties[i].DeclOrder++
		}
	}
}

func matchInstanceFieldHelper(method csharp.MethodInfo, fieldOrderByName map[string]int) (int, bool) {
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
