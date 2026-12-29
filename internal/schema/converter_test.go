package schema_test

import (
	"slices"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/schema"
)

func TestParseConverterRecognizesSupportedCSharpConverters(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		want schema.ConverterKind
	}{
		{name: "", want: schema.ConverterNone},
		{name: "StringEnumConverter", want: schema.ConverterStringEnum},
		{name: "KillLogCollectionConverter", want: schema.ConverterKillLogCollection},
		{name: "VectorConverter", want: schema.ConverterVector},
		{name: "TBGHexLocationConverter", want: schema.ConverterTBGHexLocation},
		{name: "JsonStringConverter", want: schema.ConverterJSONString},
		{name: "TBGEncounterDBConverter", want: schema.ConverterTBGEncounterDB},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := schema.ParseConverter(tt.name)
			if err != nil {
				t.Fatalf("ParseConverter(%q) error = %v", tt.name, err)
			}
			if got != tt.want {
				t.Errorf("ParseConverter(%q) = %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}

func TestParseConverterRejectsUnknownConverter(t *testing.T) {
	t.Parallel()

	if _, err := schema.ParseConverter("MysteryConverter"); err == nil {
		t.Fatal("ParseConverter() error = nil, want non-nil")
	}
}

func TestConverterDependenciesReturnsTBGEncounterSubclasses(t *testing.T) {
	t.Parallel()

	base := &csharp.ClassInfo{Name: "TBGEncounterDB", Namespace: "MX", JsonConverter: "TBGEncounterDBConverter"}
	battle := &csharp.ClassInfo{Name: "TBGBattleEncounterDB", Namespace: "MX.Sub", BaseTypes: []string{"TBGEncounterDB"}}
	registry := csharp.NewRegistry()
	for _, class := range []*csharp.ClassInfo{base, battle} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
	}

	got := schema.ConverterDependencies(base, registry)
	want := []string{"MX.Sub.TBGBattleEncounterDB"}
	if !slices.Equal(got, want) {
		t.Errorf("ConverterDependencies() = %v, want %v", got, want)
	}
}
