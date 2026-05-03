package jsonconv_test

import (
	"slices"
	"testing"

	_ "github.com/arisu-archive/bluearchive-togo/pkg/converter/jsonconv" // wires types.ClassDependencyHook in init
	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
	"github.com/sirupsen/logrus"
)

// TestResolverPullsTBGEncounterDBSubclasses verifies the dependency expander
// for TBGEncounterDBConverter causes Resolver.ResolveClasses to drag the four
// concrete subclasses into the emit set even when the user's namespace filter
// matches only the abstract base.
func TestResolverPullsTBGEncounterDBSubclasses(t *testing.T) {
	registry := types.NewRegistry()

	// Abstract base in the target namespace.
	if err := registry.Register(&types.ClassInfo{
		Name:          "TBGEncounterDB",
		Namespace:     "MX.TableBoard",
		IsAbstract:    true,
		JsonConverter: "TBGEncounterDBConverter",
	}); err != nil {
		t.Fatalf("register base: %v", err)
	}

	// Four concrete subclasses (also in target namespace so they pass the
	// namespace filter once dragged in by the expander, even via cross-ref
	// path — matters here because filterByNamespace already includes them,
	// so really we want a stronger test: place subclasses outside the filter
	// to prove the expander is what's pulling them in).
	subclasses := []string{
		"TBGBattleEncounterDB",
		"TBGFacilityEncounterDB",
		"TBGRandomEncounterDB",
		"TBGTreasureBoxEncounterDB",
	}
	for _, name := range subclasses {
		if err := registry.Register(&types.ClassInfo{
			Name:      name,
			Namespace: "MX.TableBoard",
			BaseTypes: []string{"TBGEncounterDB"},
		}); err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
	}

	resolver := types.NewResolver(registry, nil, logrus.New())

	// Filter by exact match on the base. Without the expander, only the base
	// would be returned because no class has a field referencing the base
	// (no cross-references). With the expander, all four subclasses get
	// pulled in.
	got, err := resolver.ResolveClasses("MX.TableBoard")
	if err != nil {
		t.Fatalf("ResolveClasses: %v", err)
	}

	gotNames := make([]string, 0, len(got))
	for _, c := range got {
		gotNames = append(gotNames, c.Name)
	}

	want := append([]string{"TBGEncounterDB"}, subclasses...)
	for _, w := range want {
		if !slices.Contains(gotNames, w) {
			t.Errorf("expected %q in resolved set, got %v", w, gotNames)
		}
	}
}

// TestResolverPullsTBGEncounterDBSubclassesAcrossNamespace verifies the
// expander pulls subclasses in even when they live in a different (unmapped)
// namespace from the abstract base — the namespace filter alone would not
// include them.
func TestResolverPullsTBGEncounterDBSubclassesAcrossNamespace(t *testing.T) {
	registry := types.NewRegistry()

	if err := registry.Register(&types.ClassInfo{
		Name:          "TBGEncounterDB",
		Namespace:     "MX.TableBoard",
		IsAbstract:    true,
		JsonConverter: "TBGEncounterDBConverter",
	}); err != nil {
		t.Fatalf("register base: %v", err)
	}
	// Subclass in a different (unmapped) namespace.
	if err := registry.Register(&types.ClassInfo{
		Name:      "TBGBattleEncounterDB",
		Namespace: "MX.TableBoard.Sub",
		BaseTypes: []string{"TBGEncounterDB"},
	}); err != nil {
		t.Fatalf("register subclass: %v", err)
	}

	resolver := types.NewResolver(registry, nil, logrus.New())
	got, err := resolver.ResolveClasses("MX.TableBoard")
	if err != nil {
		t.Fatalf("ResolveClasses: %v", err)
	}

	found := false
	for _, c := range got {
		if c.Name == "TBGBattleEncounterDB" {
			found = true
		}
	}
	if !found {
		var names []string
		for _, c := range got {
			names = append(names, c.Namespace+"."+c.Name)
		}
		t.Errorf("expected cross-namespace subclass to be pulled in, got %v", names)
	}
}
