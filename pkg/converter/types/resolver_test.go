package types

import (
	"reflect"
	"sort"
	"testing"

	"github.com/sirupsen/logrus"
)

func TestResolverUsesOnlyItsConfiguredDependencyExpander(t *testing.T) {
	t.Parallel()

	registry := NewRegistry()
	root := &ClassInfo{Name: "Root", Namespace: "MX.Root"}
	extra := &ClassInfo{Name: "Extra", Namespace: "MX.Extra"}
	for _, class := range []*ClassInfo{root, extra} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	tests := []struct {
		name    string
		options []ResolverOption
		want    []string
	}{
		{name: "no expander", want: []string{"MX.Root.Root"}},
		{
			name: "explicit expander",
			options: []ResolverOption{WithDependencyExpander(func(*ClassInfo, *Registry) []string {
				return []string{"MX.Extra.Extra"}
			})},
			want: []string{"MX.Extra.Extra", "MX.Root.Root"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			classes, err := NewResolver(registry, nil, logrus.New(), tt.options...).ResolveClasses("MX.Root")
			if err != nil {
				t.Fatalf("ResolveClasses() error = %v", err)
			}
			got := make([]string, len(classes))
			for i, class := range classes {
				got[i] = class.Namespace + "." + class.Name
			}
			sort.Strings(got)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ResolveClasses() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestConverterDependenciesReturnsTBGEncounterSubclasses(t *testing.T) {
	t.Parallel()

	base := &ClassInfo{Name: "TBGEncounterDB", Namespace: "MX", JsonConverter: "TBGEncounterDBConverter"}
	battle := &ClassInfo{Name: "TBGBattleEncounterDB", Namespace: "MX.Sub", BaseTypes: []string{"TBGEncounterDB"}}
	registry := NewRegistry()
	for _, class := range []*ClassInfo{base, battle} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	got := ConverterDependencies(base, registry)
	want := []string{"MX.Sub.TBGBattleEncounterDB"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ConverterDependencies() = %v, want %v", got, want)
	}
}
