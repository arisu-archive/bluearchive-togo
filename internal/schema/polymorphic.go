package schema

import (
	"cmp"
	"slices"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
)

func buildPolymorphicSpec(
	declaration *Declaration,
	registry *csharp.Registry,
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
		if !csharp.DirectlyExtends(candidate, declaration.Name) {
			continue
		}
		if _, ok := selected[candidate.QualifiedName()]; !ok {
			continue
		}
		discriminators, ok := byClass[candidate.Name]
		if !ok {
			continue
		}
		cases = append(cases, PolymorphicCase{
			ClassName:      candidate.Name,
			Discriminators: slices.Clone(discriminators),
		})
	}
	slices.SortFunc(cases, func(a, b PolymorphicCase) int {
		return cmp.Compare(a.ClassName, b.ClassName)
	})
	return &PolymorphicSpec{Cases: cases}
}
