package jsonconv

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

// Game-specific machinery for MX.TableBoard.TBGEncounterDBConverter:
//
//   1. Pre-processor injects JsonStringConverter onto the base class's
//      RewardUniqueIdByIndex field — Newtonsoft writes that map's value as a
//      JSON-stringified inner object instead of nested JSON.
//   2. Post-processor emits a polymorphic wrapper TBGEncounterDBPoly adjacent
//      to the base struct. The wrapper holds one pointer per concrete subclass
//      and dispatches Marshal/Unmarshal on the FlatData.TBGObjectType
//      discriminator carried in the "type" wire field.
//   3. Field handler swaps any TBGEncounterDB-typed field annotated with
//      [JsonConverter(typeof(TBGEncounterDBConverter))] to TBGEncounterDBPoly,
//      bypassing the abstract-type field skip.

const tbgEncounterDBPolyName = "TBGEncounterDBPoly"

// rwdFieldName is the property whose value Newtonsoft double-encodes.
const rwdFieldName = "RewardUniqueIdByIndex"

// discriminator maps FlatData.TBGObjectType integer values to the suffix of
// the concrete subclass name that should be deserialized for that value.
//
// The C# converter selects the runtime subtype via il2cpp typeHierarchy walks
// (see decompiled WriteJson). On read, the same family is identified by the
// "type" field which stores the TBGObjectType enum — values 1 (EnemyBoss)
// and 2 (EnemyMinion) both map to TBGBattleEncounterDB.
var discriminator = map[int]string{
	1: "TBGBattleEncounterDB",      // EnemyBoss
	2: "TBGBattleEncounterDB",      // EnemyMinion
	3: "TBGRandomEncounterDB",      // Random
	4: "TBGFacilityEncounterDB",    // Facility
	5: "TBGTreasureBoxEncounterDB", // TreasureBox
}

// ----------------------------------------------------------------------------
// Pre-processor: inject rwd handler on the base class.

type tbgEncounterDBPreProcessor struct{}

func (tbgEncounterDBPreProcessor) Name() string { return "TBGEncounterDBConverter" }

func (tbgEncounterDBPreProcessor) PreProcess(class *types.ClassInfo, _ *types.Registry) error {
	for i := range class.Properties {
		if class.Properties[i].Name == rwdFieldName {
			class.Properties[i].JsonConverter = "JsonStringConverter"
		}
	}
	for i := range class.Fields {
		if class.Fields[i].Name == rwdFieldName {
			class.Fields[i].JsonConverter = "JsonStringConverter"
		}
	}
	return nil
}

// ----------------------------------------------------------------------------
// Post-processor: emit polymorphic wrapper after the base struct.

type tbgEncounterDBPostProcessor struct{}

func (tbgEncounterDBPostProcessor) Name() string { return "TBGEncounterDBConverter" }

func (tbgEncounterDBPostProcessor) PostProcess(class *types.ClassInfo, registry *types.Registry) (Result, error) {
	subclassClasses := findDirectSubclasses(registry, class.Name)
	if len(subclassClasses) == 0 {
		return Result{}, nil
	}
	subclasses := make([]string, len(subclassClasses))
	for i, c := range subclassClasses {
		subclasses[i] = c.Name
	}
	sort.Strings(subclasses)

	// Map each subclass to a Go field name (drop the leading "TBG" + trailing
	// "EncounterDB" if present, otherwise use the full name) so the wrapper
	// fields read naturally: Battle, Random, Facility, TreasureBox.
	fieldNameFor := func(subclass string) string {
		s := strings.TrimPrefix(subclass, "TBG")
		s = strings.TrimSuffix(s, "EncounterDB")
		if s == "" {
			s = subclass
		}
		return s
	}

	var b strings.Builder
	b.WriteString("\n")
	fmt.Fprintf(&b, "// %s is a polymorphic wrapper for %s. It holds one pointer per\n",
		tbgEncounterDBPolyName, class.Name)
	fmt.Fprintf(&b, "// concrete subclass; exactly one is non-nil after Unmarshal. The\n")
	fmt.Fprintf(&b, "// concrete subtype is selected from the \"type\" wire field (FlatData.TBGObjectType).\n")
	fmt.Fprintf(&b, "type %s struct {\n", tbgEncounterDBPolyName)
	for _, sub := range subclasses {
		fmt.Fprintf(&b, "\t%s *%s\n", fieldNameFor(sub), sub)
	}
	b.WriteString("}\n\n")

	// MarshalJSON: write whichever pointer is non-nil.
	fmt.Fprintf(&b, "func (p %s) MarshalJSON() ([]byte, error) {\n", tbgEncounterDBPolyName)
	b.WriteString("\tvar (\n")
	b.WriteString("\t\tout []byte\n")
	b.WriteString("\t\terr error\n")
	b.WriteString("\t)\n")
	b.WriteString("\tswitch {\n")
	for _, sub := range subclasses {
		fn := fieldNameFor(sub)
		fmt.Fprintf(&b, "\tcase p.%s != nil:\n", fn)
		fmt.Fprintf(&b, "\t\tout, err = json.Marshal(p.%s)\n", fn)
	}
	b.WriteString("\tdefault:\n")
	b.WriteString("\t\treturn []byte(\"null\"), nil\n")
	b.WriteString("\t}\n")
	b.WriteString("\tif err != nil {\n")
	fmt.Fprintf(&b, "\t\treturn nil, fmt.Errorf(\"%s: %%w\", err)\n", tbgEncounterDBPolyName)
	b.WriteString("\t}\n")
	b.WriteString("\treturn out, nil\n")
	b.WriteString("}\n\n")

	// UnmarshalJSON: probe the "type" field, dispatch on TBGObjectType.
	fmt.Fprintf(&b, "func (p *%s) UnmarshalJSON(data []byte) error {\n", tbgEncounterDBPolyName)
	b.WriteString("\tvar probe struct {\n")
	b.WriteString("\t\tType int `json:\"type\"`\n")
	b.WriteString("\t}\n")
	b.WriteString("\tif err := json.Unmarshal(data, &probe); err != nil {\n")
	fmt.Fprintf(&b, "\t\treturn fmt.Errorf(\"%s: probe type: %%w\", err)\n", tbgEncounterDBPolyName)
	b.WriteString("\t}\n")
	// Discriminator values are FlatData.TBGObjectType integers; nolint:mnd
	// because they're externally-defined wire constants, not magic numbers.
	b.WriteString("\tswitch probe.Type { //nolint:mnd // FlatData.TBGObjectType discriminator\n")

	// Sort discriminator entries by int value for deterministic output.
	keys := make([]int, 0, len(discriminator))
	for k := range discriminator {
		keys = append(keys, k)
	}
	sort.Ints(keys)

	// Group cases by target subclass — multiple discriminator values may map
	// to the same subclass (e.g. EnemyBoss + EnemyMinion → Battle). We emit
	// one case statement per target with all discriminator values.
	bySubclass := map[string][]int{}
	subclassOrder := []string{}
	for _, k := range keys {
		sub := discriminator[k]
		// Only emit cases for subclasses we actually generated. A
		// discriminator entry for a missing subclass becomes a runtime error.
		if !slices.Contains(subclasses, sub) {
			continue
		}
		if _, seen := bySubclass[sub]; !seen {
			subclassOrder = append(subclassOrder, sub)
		}
		bySubclass[sub] = append(bySubclass[sub], k)
	}
	sort.Strings(subclassOrder)

	for _, sub := range subclassOrder {
		fn := fieldNameFor(sub)
		vals := bySubclass[sub]
		strs := make([]string, len(vals))
		for i, v := range vals {
			strs[i] = fmt.Sprintf("%d", v)
		}
		fmt.Fprintf(&b, "\tcase %s:\n", strings.Join(strs, ", "))
		fmt.Fprintf(&b, "\t\tp.%s = &%s{}\n", fn, sub)
		fmt.Fprintf(&b, "\t\tif err := json.Unmarshal(data, p.%s); err != nil {\n", fn)
		fmt.Fprintf(&b, "\t\t\treturn fmt.Errorf(\"%s: %%w\", err)\n", tbgEncounterDBPolyName)
		b.WriteString("\t\t}\n")
		b.WriteString("\t\treturn nil\n")
	}
	b.WriteString("\tdefault:\n")
	fmt.Fprintf(&b, "\t\treturn fmt.Errorf(\"%s: unknown type %%d\", probe.Type)\n", tbgEncounterDBPolyName)
	b.WriteString("\t}\n")
	b.WriteString("}\n")

	return Result{
		Code:    b.String(),
		Imports: []string{"encoding/json", "fmt"},
	}, nil
}

// findDirectSubclasses returns classes whose BaseTypes include the given
// parent name. Order is registry-iteration order. Callers that need short
// names or FQN keys derive them from the returned ClassInfos.
func findDirectSubclasses(registry *types.Registry, parentName string) []*types.ClassInfo {
	var out []*types.ClassInfo
	for _, c := range registry.GetAllClasses() {
		for _, base := range c.BaseTypes {
			if base == parentName {
				out = append(out, c)
				break
			}
		}
	}
	return out
}

// ----------------------------------------------------------------------------
// Dependency expander: pull all concrete subclasses into the reachability set.

type tbgEncounterDBDependencyExpander struct{}

func (tbgEncounterDBDependencyExpander) Name() string { return "TBGEncounterDBConverter" }

func (tbgEncounterDBDependencyExpander) Dependencies(class *types.ClassInfo, registry *types.Registry) []string {
	subs := findDirectSubclasses(registry, class.Name)
	out := make([]string, 0, len(subs))
	for _, c := range subs {
		if c.Namespace == "" {
			out = append(out, "."+c.Name)
		} else {
			out = append(out, c.Namespace+"."+c.Name)
		}
	}
	return out
}

// ----------------------------------------------------------------------------
// Field handler: type-only swap to the polymorphic wrapper.

type tbgEncounterDBFieldHandler struct{}

func (tbgEncounterDBFieldHandler) Name() string { return "TBGEncounterDBConverter" }

func (tbgEncounterDBFieldHandler) Wrap(_, _ string) (string, Result, error) {
	// No per-field wrapper code — the polymorphic type is emitted centrally
	// by tbgEncounterDBPostProcessor next to the base class.
	return tbgEncounterDBPolyName, Result{}, nil
}

func init() {
	registerClassPreProcessor(tbgEncounterDBPreProcessor{})
	registerClassPostProcessor(tbgEncounterDBPostProcessor{})
	registerClassDependencyExpander(tbgEncounterDBDependencyExpander{})
	registerField(tbgEncounterDBFieldHandler{})
}
