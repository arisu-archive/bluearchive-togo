package golang

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

func TestGeneratorEmitsDeclarationKinds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		classes    []*types.ClassInfo
		selected   []string
		artifact   string
		contains   []string
		notContain []string
	}{
		{
			name: "numeric enum",
			classes: []*types.ClassInfo{{
				Name:   "Mode",
				IsEnum: true,
				EnumValues: []types.EnumValue{
					{Name: "None"},
					{Name: "Active", Value: "5"},
					{Name: "Done"},
				},
			}},
			selected: []string{"Mode"},
			artifact: "Mode.go",
			contains: []string{
				"type Mode int32",
				"Mode_None Mode = 0",
				"Mode_Active Mode = 5",
				"Mode_Done Mode = 6",
			},
		},
		{
			name: "hex enum auto increment",
			classes: []*types.ClassInfo{{
				Name:   "Mask",
				IsEnum: true,
				EnumValues: []types.EnumValue{
					{Name: "First", Value: "0x10"},
					{Name: "Second"},
				},
			}},
			selected: []string{"Mask"},
			artifact: "Mask.go",
			contains: []string{"Mask_First Mask = 16", "Mask_Second Mask = 17"},
		},
		{
			name: "string enum",
			classes: []*types.ClassInfo{{
				Name:          "Mode",
				IsEnum:        true,
				JsonConverter: "StringEnumConverter",
				EnumValues:    []types.EnumValue{{Name: "None"}, {Name: "Active"}},
			}},
			selected:   []string{"Mode"},
			artifact:   "Mode.go",
			contains:   []string{"type Mode string", `Mode_Active Mode = "Active"`},
			notContain: []string{"int32"},
		},
		{
			name: "collection alias",
			classes: []*types.ClassInfo{{
				Name:      "Scores",
				BaseTypes: []string{"Collection<int>"},
			}},
			selected: []string{"Scores"},
			artifact: "Scores.go",
			contains: []string{"type Scores = []int32"},
		},
		{
			name: "collection with members preserves legacy shape",
			classes: []*types.ClassInfo{{
				Name:      "Scores",
				BaseTypes: []string{"Collection<int>"},
				Fields: []types.FieldInfo{{
					Name:      "Label",
					Type:      "string",
					Modifiers: []string{"public"},
				}},
			}},
			selected: []string{"Scores"},
			artifact: "Scores.go",
			contains: []string{
				"type Scores struct",
				"Items []int32 `json:\"-\"`",
				"Label string `json:\"Label,omitempty\"`",
			},
		},
		{
			name: "keyed collection",
			classes: []*types.ClassInfo{{
				Name:      "Names",
				BaseTypes: []string{"KeyedCollection<int, string>"},
			}},
			selected: []string{"Names"},
			artifact: "Names.go",
			contains: []string{"type Names []string"},
		},
		{
			name: "keyed collection with members preserves legacy shape",
			classes: []*types.ClassInfo{
				{Name: "Entry"},
				{
					Name:      "Entries",
					BaseTypes: []string{"KeyedCollection<int, Entry>"},
					Fields: []types.FieldInfo{{
						Name:      "Label",
						Type:      "string",
						Modifiers: []string{"public"},
					}},
				},
			},
			selected: []string{"Entries"},
			artifact: "Entries.go",
			contains: []string{
				"type EntriesItem struct",
				"Entry",
				"Label string",
				"type Entries []*EntriesItem",
			},
		},
		{
			name: "class converter",
			classes: []*types.ClassInfo{{
				Name:          "KillLogCollection",
				JsonConverter: "KillLogCollectionConverter",
			}},
			selected: []string{"KillLogCollection"},
			artifact: "KillLogCollection.go",
			contains: []string{
				"type KillLogCollection []*KillLog",
				"func (c KillLogCollection) MarshalJSON()",
				"func (c *KillLogCollection) UnmarshalJSON",
			},
		},
		{
			name: "field converter",
			classes: []*types.ClassInfo{{
				Name: "Positioned",
				Fields: []types.FieldInfo{{
					Name:          "Position",
					Type:          "Vector3",
					Modifiers:     []string{"public"},
					JsonConverter: "VectorConverter",
				}},
			}},
			selected: []string{"Positioned"},
			artifact: "Positioned.go",
			contains: []string{
				"Position PositionedPositionVec",
				"type PositionedPositionVec Vector3",
				"json.Marshal([3]float32{v.X, v.Y, v.Z})",
			},
		},
	}

	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			schema := buildGeneratorTestSchema(t, test.classes, test.selected)
			artifacts, err := New(Config{PackageName: "models"}).Generate(schema)
			if err != nil {
				t.Fatalf("Generate() error = %v", err)
			}
			content := artifactContent(t, artifacts, test.artifact)
			if _, err := parser.ParseFile(token.NewFileSet(), test.artifact, content, parser.AllErrors); err != nil {
				t.Fatalf("generated source is invalid: %v\n%s", err, content)
			}
			for _, want := range test.contains {
				if !strings.Contains(content, want) {
					t.Errorf("generated source does not contain %q\n%s", want, content)
				}
			}
			for _, unwanted := range test.notContain {
				if strings.Contains(content, unwanted) {
					t.Errorf("generated source unexpectedly contains %q\n%s", unwanted, content)
				}
			}
		})
	}
}

func TestGeneratorRejectsInvalidFieldConverterType(t *testing.T) {
	t.Parallel()

	class := &types.ClassInfo{
		Name: "Broken",
		Fields: []types.FieldInfo{{
			Name:          "Position",
			Type:          "string",
			Modifiers:     []string{"public"},
			JsonConverter: "VectorConverter",
		}},
	}
	schema := buildGeneratorTestSchema(t, []*types.ClassInfo{class}, []string{"Broken"})
	_, err := New(Config{PackageName: "models"}).Generate(schema)
	if err == nil || !strings.Contains(err.Error(), "unsupported Go type \"string\"") {
		t.Fatalf("Generate() error = %v, want unsupported converter type", err)
	}
}

func TestGeneratorRejectsUnresolvedEnumDefault(t *testing.T) {
	t.Parallel()

	defaultValue := "Missing.Ready"
	class := &types.ClassInfo{
		Name: "Broken",
		Fields: []types.FieldInfo{{
			Name:         "State",
			Type:         "int",
			Modifiers:    []string{"public"},
			DefaultValue: &defaultValue,
		}},
	}
	schema := buildGeneratorTestSchema(t, []*types.ClassInfo{class}, []string{"Broken"})
	_, err := New(Config{PackageName: "models"}).Generate(schema)
	if err == nil || !strings.Contains(err.Error(), `map enum type "Missing"`) {
		t.Fatalf("Generate() error = %v, want unresolved enum default", err)
	}
}

func TestGeneratorRescuesExplicitPolymorphicField(t *testing.T) {
	t.Parallel()

	base := &types.ClassInfo{
		Name:          "TBGEncounterDB",
		Namespace:     "MX.TableBoard",
		IsAbstract:    true,
		JsonConverter: "TBGEncounterDBConverter",
		Fields: []types.FieldInfo{{
			Name:      "EncounterId",
			Type:      "long",
			Modifiers: []string{"public"},
		}},
	}
	battle := &types.ClassInfo{
		Name:      "TBGBattleEncounterDB",
		Namespace: "MX.TableBoard",
		BaseTypes: []string{"TBGEncounterDB"},
	}
	holder := &types.ClassInfo{
		Name:      "Holder",
		Namespace: "MX.TableBoard",
		Fields: []types.FieldInfo{{
			Name:          "Encounter",
			Type:          "TBGEncounterDB",
			Modifiers:     []string{"public"},
			JsonConverter: "TBGEncounterDBConverter",
		}},
	}
	schema := buildGeneratorTestSchema(
		t,
		[]*types.ClassInfo{base, battle, holder},
		[]string{"TBGEncounterDB", "TBGBattleEncounterDB", "Holder"},
	)
	artifacts, err := New(Config{PackageName: "models"}).Generate(schema)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	content := artifactContent(t, artifacts, "Holder.go")
	if !strings.Contains(content, "Encounter TBGEncounterDBPoly") {
		t.Fatalf("Holder.go does not use the normalized member converter\n%s", content)
	}
}

func TestGeneratorCollectionUsesNormalizedMemberOrder(t *testing.T) {
	t.Parallel()

	class := &types.ClassInfo{
		Name:      "Values",
		BaseTypes: []string{"Collection<int>"},
		Fields: []types.FieldInfo{{
			Name:      "FieldValue",
			Type:      "int",
			Modifiers: []string{"public"},
		}},
		Properties: []types.PropertyInfo{{
			Name:      "PropertyValue",
			Type:      "int",
			Modifiers: []string{"public"},
			HasGetter: true,
		}},
	}
	schema := buildGeneratorTestSchema(t, []*types.ClassInfo{class}, []string{"Values"})
	artifacts, err := New(Config{PackageName: "models"}).Generate(schema)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	content := artifactContent(t, artifacts, "Values.go")
	fieldIndex := strings.Index(content, "FieldValue")
	propertyIndex := strings.Index(content, "PropertyValue")
	if fieldIndex < 0 || propertyIndex < 0 || fieldIndex > propertyIndex {
		t.Fatalf("collection does not preserve normalized member order\n%s", content)
	}
}

func TestGeneratorFieldPoliciesUseNormalizedTypeMetadata(t *testing.T) {
	t.Parallel()

	nullValue := "null"
	localEnumValue := "Mode.Ready"
	externalEnumValue := "Mode.Ready"
	tests := []struct {
		name       string
		classes    []*types.ClassInfo
		selected   []string
		config     Config
		artifact   string
		contains   []string
		notContain []string
	}{
		{
			name: "null reference default",
			classes: []*types.ClassInfo{
				{Name: "Item", Namespace: "Models"},
				{
					Name:      "Holder",
					Namespace: "Models",
					Fields: []types.FieldInfo{{
						Name:         "Item",
						Type:         "Item",
						Modifiers:    []string{"public"},
						DefaultValue: &nullValue,
					}},
				},
			},
			selected:   []string{"Holder"},
			config:     Config{PackageName: "models"},
			artifact:   "Holder.go",
			contains:   []string{"Item *Item `json:\",omitzero\"`"},
			notContain: []string{"HolderItemDefault", "UnmarshalJSON"},
		},
		{
			name: "mapped field string enum",
			classes: []*types.ClassInfo{
				{
					Name:          "Mode",
					Namespace:     "External",
					IsEnum:        true,
					JsonConverter: "StringEnumConverter",
					EnumValues:    []types.EnumValue{{Name: "Idle"}, {Name: "Active"}},
				},
				{
					Name:      "Holder",
					Namespace: "Models",
					Fields: []types.FieldInfo{{
						Name:          "Mode",
						Type:          "Mode",
						Modifiers:     []string{"public"},
						JsonConverter: "StringEnumConverter",
					}},
				},
			},
			selected: []string{"Holder"},
			config: Config{
				PackageName:       "models",
				NamespaceMappings: map[string]string{"External": "example/external"},
			},
			artifact: "Holder.go",
			contains: []string{
				"Mode HolderModeDefault `json:\",omitzero\"`",
				"type HolderModeDefault string",
				`return s == HolderModeDefault("Idle")`,
			},
			notContain: []string{`"example/external"`},
		},
		{
			name: "local enum default",
			classes: []*types.ClassInfo{
				{Name: "Mode", IsEnum: true, EnumValues: []types.EnumValue{{Name: "Ready"}}},
				{
					Name: "Holder",
					Fields: []types.FieldInfo{{
						Name:         "Mode",
						Type:         "Mode",
						Modifiers:    []string{"public"},
						DefaultValue: &localEnumValue,
					}},
				},
			},
			selected: []string{"Mode", "Holder"},
			config:   Config{PackageName: "models"},
			artifact: "Holder.go",
			contains: []string{"type HolderModeDefault Mode", "HolderModeDefault(Mode_Ready)"},
		},
		{
			name: "mapped enum default",
			classes: []*types.ClassInfo{
				{
					Name:       "Mode",
					Namespace:  "External",
					IsEnum:     true,
					EnumValues: []types.EnumValue{{Name: "Ready"}},
				},
				{
					Name:      "Holder",
					Namespace: "Models",
					Fields: []types.FieldInfo{{
						Name:         "Mode",
						Type:         "Mode",
						Modifiers:    []string{"public"},
						DefaultValue: &externalEnumValue,
					}},
				},
			},
			selected: []string{"Holder"},
			config: Config{
				PackageName:       "models",
				NamespaceMappings: map[string]string{"External": "example/external"},
			},
			artifact: "Holder.go",
			contains: []string{
				`"example/external"`,
				"type HolderModeDefault external.Mode",
				"HolderModeDefault(external.ModeReady)",
			},
			notContain: []string{"external.Mode_Ready"},
		},
		{
			name: "fully qualified empty interface",
			classes: []*types.ClassInfo{
				{Name: "IMarker", Namespace: "Contracts", IsInterface: true},
				{
					Name: "Holder",
					Fields: []types.FieldInfo{{
						Name:      "Marker",
						Type:      "Contracts.IMarker",
						Modifiers: []string{"public"},
					}},
				},
			},
			selected:   []string{"Holder"},
			config:     Config{PackageName: "models"},
			artifact:   "Holder.go",
			contains:   []string{"type Holder struct"},
			notContain: []string{"Marker "},
		},
		{
			name: "generic nullable omit policy",
			classes: []*types.ClassInfo{{
				Name: "Holder",
				Fields: []types.FieldInfo{{
					Name:      "Value",
					Type:      "Nullable<int>",
					Modifiers: []string{"public"},
				}},
			}},
			selected: []string{"Holder"},
			config:   Config{PackageName: "models", OmitZero: true},
			artifact: "Holder.go",
			contains: []string{"Value *int32 `json:\",omitzero\"`"},
		},
		{
			name: "enum collection has no scalar default",
			classes: []*types.ClassInfo{
				{
					Name:          "Mode",
					IsEnum:        true,
					JsonConverter: "StringEnumConverter",
					EnumValues:    []types.EnumValue{{Name: "Idle"}},
				},
				{
					Name: "Holder",
					Fields: []types.FieldInfo{{
						Name:      "Modes",
						Type:      "List<Mode>",
						Modifiers: []string{"public"},
					}},
				},
			},
			selected:   []string{"Mode", "Holder"},
			config:     Config{PackageName: "models", OmitZero: true},
			artifact:   "Holder.go",
			contains:   []string{"Modes []Mode"},
			notContain: []string{"HolderModesDefault"},
		},
		{
			name: "abstract element collection is retained",
			classes: []*types.ClassInfo{
				{Name: "Base", IsAbstract: true},
				{
					Name: "Holder",
					Fields: []types.FieldInfo{{
						Name:      "Items",
						Type:      "Base[]",
						Modifiers: []string{"public"},
					}},
				},
			},
			selected: []string{"Base", "Holder"},
			config:   Config{PackageName: "models"},
			artifact: "Holder.go",
			contains: []string{"Items []Base"},
		},
	}

	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			schema := buildGeneratorTestSchema(t, test.classes, test.selected)
			artifacts, err := New(test.config).Generate(schema)
			if err != nil {
				t.Fatalf("Generate() error = %v", err)
			}
			content := artifactContent(t, artifacts, test.artifact)
			for _, want := range test.contains {
				if !strings.Contains(content, want) {
					t.Errorf("generated source does not contain %q\n%s", want, content)
				}
			}
			for _, unwanted := range test.notContain {
				if strings.Contains(content, unwanted) {
					t.Errorf("generated source unexpectedly contains %q\n%s", unwanted, content)
				}
			}
		})
	}
}

func buildGeneratorTestSchema(
	t *testing.T,
	classes []*types.ClassInfo,
	selectedNames []string,
) *types.Schema {
	t.Helper()

	registry := types.NewRegistry()
	byName := make(map[string]*types.ClassInfo, len(classes))
	for _, class := range classes {
		if err := registry.Register(class); err != nil {
			t.Fatalf("Register(%s) error = %v", class.Name, err)
		}
		byName[class.Name] = class
	}
	selected := make([]*types.ClassInfo, len(selectedNames))
	for i, name := range selectedNames {
		selected[i] = byName[name]
	}
	schema, err := types.BuildSchema(selected, registry)
	if err != nil {
		t.Fatalf("BuildSchema() error = %v", err)
	}
	return schema
}
