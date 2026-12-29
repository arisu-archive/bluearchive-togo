package memorypack_test

import (
	"slices"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/memorypack"
)

func buildDiffableRuleStruct() (*csharp.ClassInfo, []memorypack.MemberRVAMeta) {
	class := &csharp.ClassInfo{
		Name:             "TargetSortRule",
		Namespace:        "MX.Battle",
		IsStruct:         true,
		IsMemoryPackable: true,
		Fields: []csharp.FieldInfo{
			{Name: "SortCriteria", Type: "int", Modifiers: []string{"public"}, DeclOrder: 0},
			{Name: "Reindexing", Type: "bool", Modifiers: []string{"public"}, DeclOrder: 1},
			{Name: "AllowedSummonedCount", Type: "int", Modifiers: []string{"public"}, DeclOrder: 2},
		},
		Properties: []csharp.PropertyInfo{
			{Name: "IsValid", Type: "bool", Modifiers: []string{"public"}, HasGetter: true, DeclOrder: 3},
			{Name: "RandomTargetSelect", Type: "bool", Modifiers: []string{"public"}, HasGetter: true, DeclOrder: 4},
		},
		Methods: []csharp.MethodInfo{
			{Name: "ShouldSerializeReindexing", ReturnType: "bool", Modifiers: []string{"public"}},
			{Name: "ShouldSerializeAllowedSummonedCount", ReturnType: "bool", Modifiers: []string{"public"}},
		},
	}
	meta := []memorypack.MemberRVAMeta{
		{PropIndex: 0, MethodIndex: -1, Ranges: []memorypack.RVARange{{Start: 0x100, End: 0x110}}},
		{PropIndex: -1, MethodIndex: 0, Ranges: []memorypack.RVARange{{Start: 0x110, End: 0x120}}},
		{PropIndex: -1, MethodIndex: 1, Ranges: []memorypack.RVARange{{Start: 0x120, End: 0x130}}},
		{PropIndex: 1, MethodIndex: -1, Ranges: []memorypack.RVARange{{Start: 0x130, End: 0x140}}},
	}
	return class, meta
}

func memberNames(class *csharp.ClassInfo) []string {
	raw := memorypack.CollectRawMembers(class, false)
	names := make([]string, len(raw))
	for i, m := range raw {
		names[i] = m.Name
	}
	return names
}

func TestInferDiffableStructMemberOrderPromotesLeadingGetter(t *testing.T) {
	t.Parallel()

	class, meta := buildDiffableRuleStruct()
	memorypack.InferDiffableStructMemberOrder(class, meta)

	want := []string{"IsValid", "SortCriteria", "Reindexing", "AllowedSummonedCount", "RandomTargetSelect"}
	if got := memberNames(class); !slices.Equal(got, want) {
		t.Fatalf("CollectRawMembers() = %v, want %v", got, want)
	}
}

func TestInferDiffableStructMemberOrderLeavesUncertainOrRestoredOrderUnchanged(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		mutate func(*csharp.ClassInfo, []memorypack.MemberRVAMeta) []memorypack.MemberRVAMeta
		want   []string
	}{
		{
			name: "gap between helpers rejects inference",
			mutate: func(_ *csharp.ClassInfo, meta []memorypack.MemberRVAMeta) []memorypack.MemberRVAMeta {
				meta[2].Ranges[0].Start = 0x124
				return meta
			},
			want: []string{"SortCriteria", "Reindexing", "AllowedSummonedCount", "IsValid", "RandomTargetSelect"},
		},
		{
			name: "overlapping non-helper rejects inference",
			mutate: func(_ *csharp.ClassInfo, meta []memorypack.MemberRVAMeta) []memorypack.MemberRVAMeta {
				return append(meta, memorypack.MemberRVAMeta{
					PropIndex:   -1,
					MethodIndex: -1,
					Ranges:      []memorypack.RVARange{{Start: 0x118, End: 0x122}},
				})
			},
			want: []string{"SortCriteria", "Reindexing", "AllowedSummonedCount", "IsValid", "RandomTargetSelect"},
		},
		{
			name: "already restored lexical order is untouched",
			mutate: func(class *csharp.ClassInfo, meta []memorypack.MemberRVAMeta) []memorypack.MemberRVAMeta {
				class.Properties[0].DeclOrder = 0
				class.Fields[0].DeclOrder = 1
				class.Fields[1].DeclOrder = 2
				class.Fields[2].DeclOrder = 3
				class.Properties[1].DeclOrder = 4
				return meta
			},
			want: []string{"IsValid", "SortCriteria", "Reindexing", "AllowedSummonedCount", "RandomTargetSelect"},
		},
		{
			name: "property with setter is not promoted",
			mutate: func(class *csharp.ClassInfo, meta []memorypack.MemberRVAMeta) []memorypack.MemberRVAMeta {
				class.Properties[0].HasSetter = true
				return meta
			},
			want: []string{"SortCriteria", "Reindexing", "AllowedSummonedCount", "IsValid", "RandomTargetSelect"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			class, meta := buildDiffableRuleStruct()
			meta = tt.mutate(class, meta)
			memorypack.InferDiffableStructMemberOrder(class, meta)
			if got := memberNames(class); !slices.Equal(got, tt.want) {
				t.Fatalf("CollectRawMembers() = %v, want %v", got, tt.want)
			}
		})
	}
}
