package golang_test

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/golang"
)

type declarationKindCase struct {
	name       string
	classes    []*csharp.ClassInfo
	selected   []string
	artifact   string
	contains   []string
	notContain []string
}

type fieldPolicyCase struct {
	name       string
	classes    []*csharp.ClassInfo
	selected   []string
	config     golang.Config
	artifact   string
	contains   []string
	notContain []string
}

var (
	declarationKindCases = []declarationKindCase{
		{
			name: "numeric enum",
			classes: []*csharp.ClassInfo{{
				Name:   "Mode",
				IsEnum: true,
				EnumValues: []csharp.EnumValue{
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
			classes: []*csharp.ClassInfo{{
				Name:   "Mask",
				IsEnum: true,
				EnumValues: []csharp.EnumValue{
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
			classes: []*csharp.ClassInfo{{
				Name:          "Mode",
				IsEnum:        true,
				JsonConverter: "StringEnumConverter",
				EnumValues:    []csharp.EnumValue{{Name: "None"}, {Name: "Active"}},
			}},
			selected:   []string{"Mode"},
			artifact:   "Mode.go",
			contains:   []string{"type Mode string", `Mode_Active Mode = "Active"`},
			notContain: []string{"int32"},
		},
		{
			name: "collection alias",
			classes: []*csharp.ClassInfo{{
				Name:      "Scores",
				BaseTypes: []string{"Collection<int>"},
			}},
			selected: []string{"Scores"},
			artifact: "Scores.go",
			contains: []string{"type Scores = []int32"},
		},
		{
			name: "collection with members preserves legacy shape",
			classes: []*csharp.ClassInfo{{
				Name:      "Scores",
				BaseTypes: []string{"Collection<int>"},
				Fields: []csharp.FieldInfo{{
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
			classes: []*csharp.ClassInfo{{
				Name:      "Names",
				BaseTypes: []string{"KeyedCollection<int, string>"},
			}},
			selected: []string{"Names"},
			artifact: "Names.go",
			contains: []string{"type Names []string"},
		},
		{
			name: "keyed collection with members preserves legacy shape",
			classes: []*csharp.ClassInfo{
				{Name: "Entry"},
				{
					Name:      "Entries",
					BaseTypes: []string{"KeyedCollection<int, Entry>"},
					Fields: []csharp.FieldInfo{{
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
			classes: []*csharp.ClassInfo{{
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
			classes: []*csharp.ClassInfo{{
				Name: "Positioned",
				Fields: []csharp.FieldInfo{{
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

	nullDefaultVal  = "null"
	readyDefaultVal = "Mode.Ready"

	fieldPolicyCases = []fieldPolicyCase{
		{
			name: "null reference default",
			classes: []*csharp.ClassInfo{
				{Name: "Item", Namespace: "Models"},
				{
					Name:      "Holder",
					Namespace: "Models",
					Fields: []csharp.FieldInfo{{
						Name:         "Item",
						Type:         "Item",
						Modifiers:    []string{"public"},
						DefaultValue: &nullDefaultVal,
					}},
				},
			},
			selected:   []string{"Holder"},
			config:     golang.Config{PackageName: "models"},
			artifact:   "Holder.go",
			contains:   []string{"Item *Item `json:\",omitzero\"`"},
			notContain: []string{"HolderItemDefault", "UnmarshalJSON"},
		},
		{
			name: "mapped field string enum",
			classes: []*csharp.ClassInfo{
				{
					Name:          "Mode",
					Namespace:     "External",
					IsEnum:        true,
					JsonConverter: "StringEnumConverter",
					EnumValues:    []csharp.EnumValue{{Name: "Idle"}, {Name: "Active"}},
				},
				{
					Name:      "Holder",
					Namespace: "Models",
					Fields: []csharp.FieldInfo{{
						Name:          "Mode",
						Type:          "Mode",
						Modifiers:     []string{"public"},
						JsonConverter: "StringEnumConverter",
					}},
				},
			},
			selected: []string{"Holder"},
			config: golang.Config{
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
			classes: []*csharp.ClassInfo{
				{Name: "Mode", IsEnum: true, EnumValues: []csharp.EnumValue{{Name: "Ready"}}},
				{
					Name: "Holder",
					Fields: []csharp.FieldInfo{{
						Name:         "Mode",
						Type:         "Mode",
						Modifiers:    []string{"public"},
						DefaultValue: &readyDefaultVal,
					}},
				},
			},
			selected: []string{"Mode", "Holder"},
			config:   golang.Config{PackageName: "models"},
			artifact: "Holder.go",
			contains: []string{"type HolderModeDefault Mode", "HolderModeDefault(Mode_Ready)"},
		},
		{
			name: "mapped enum default",
			classes: []*csharp.ClassInfo{
				{
					Name:       "Mode",
					Namespace:  "External",
					IsEnum:     true,
					EnumValues: []csharp.EnumValue{{Name: "Ready"}},
				},
				{
					Name:      "Holder",
					Namespace: "Models",
					Fields: []csharp.FieldInfo{{
						Name:         "Mode",
						Type:         "Mode",
						Modifiers:    []string{"public"},
						DefaultValue: &readyDefaultVal,
					}},
				},
			},
			selected: []string{"Holder"},
			config: golang.Config{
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
			classes: []*csharp.ClassInfo{
				{Name: "IMarker", Namespace: "Contracts", IsInterface: true},
				{
					Name: "Holder",
					Fields: []csharp.FieldInfo{{
						Name:      "Marker",
						Type:      "Contracts.IMarker",
						Modifiers: []string{"public"},
					}},
				},
			},
			selected:   []string{"Holder"},
			config:     golang.Config{PackageName: "models"},
			artifact:   "Holder.go",
			contains:   []string{"type Holder struct"},
			notContain: []string{"Marker "},
		},
		{
			name: "generic nullable omit policy",
			classes: []*csharp.ClassInfo{{
				Name: "Holder",
				Fields: []csharp.FieldInfo{{
					Name:      "Value",
					Type:      "Nullable<int>",
					Modifiers: []string{"public"},
				}},
			}},
			selected: []string{"Holder"},
			config:   golang.Config{PackageName: "models", OmitZero: true},
			artifact: "Holder.go",
			contains: []string{"Value *int32 `json:\",omitzero\"`"},
		},
		{
			name: "enum collection has no scalar default",
			classes: []*csharp.ClassInfo{
				{
					Name:          "Mode",
					IsEnum:        true,
					JsonConverter: "StringEnumConverter",
					EnumValues:    []csharp.EnumValue{{Name: "Idle"}},
				},
				{
					Name: "Holder",
					Fields: []csharp.FieldInfo{{
						Name:      "Modes",
						Type:      "List<Mode>",
						Modifiers: []string{"public"},
					}},
				},
			},
			selected:   []string{"Mode", "Holder"},
			config:     golang.Config{PackageName: "models", OmitZero: true},
			artifact:   "Holder.go",
			contains:   []string{"Modes []Mode"},
			notContain: []string{"HolderModesDefault"},
		},
		{
			name: "abstract element collection is retained",
			classes: []*csharp.ClassInfo{
				{Name: "Base", IsAbstract: true},
				{
					Name: "Holder",
					Fields: []csharp.FieldInfo{{
						Name:      "Items",
						Type:      "Base[]",
						Modifiers: []string{"public"},
					}},
				},
			},
			selected: []string{"Base", "Holder"},
			config:   golang.Config{PackageName: "models"},
			artifact: "Holder.go",
			contains: []string{"Items []Base"},
		},
	}
)

func TestGeneratorEmitsDeclarationKinds(t *testing.T) {
	t.Parallel()

	for _, test := range declarationKindCases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			built := buildGeneratorTestSchema(t, test.classes, test.selected)
			artifacts, err := golang.New(golang.Config{PackageName: "models"}).Generate(built)
			if err != nil {
				t.Fatalf("Generate() error = %v", err)
			}
			content := artifactContent(t, artifacts, test.artifact)
			if _, err := parser.ParseFile(token.NewFileSet(), test.artifact, content, parser.AllErrors); err != nil {
				t.Fatalf("generated source is invalid: %v\n%s", err, content)
			}
			assertGeneratedContent(t, content, test.contains, test.notContain)
		})
	}
}

func TestGeneratorRejectsInvalidFieldConverterType(t *testing.T) {
	t.Parallel()

	class := &csharp.ClassInfo{
		Name: "Broken",
		Fields: []csharp.FieldInfo{{
			Name:          "Position",
			Type:          "string",
			Modifiers:     []string{"public"},
			JsonConverter: "VectorConverter",
		}},
	}
	built := buildGeneratorTestSchema(t, []*csharp.ClassInfo{class}, []string{"Broken"})
	_, err := golang.New(golang.Config{PackageName: "models"}).Generate(built)
	if err == nil || !strings.Contains(err.Error(), `unsupported Go type "string"`) {
		t.Fatalf("Generate() error = %v, want unsupported converter type", err)
	}
}

func TestGeneratorRejectsUnresolvedEnumDefault(t *testing.T) {
	t.Parallel()

	defaultValue := "Missing.Ready"
	class := &csharp.ClassInfo{
		Name: "Broken",
		Fields: []csharp.FieldInfo{{
			Name:         "State",
			Type:         "int",
			Modifiers:    []string{"public"},
			DefaultValue: &defaultValue,
		}},
	}
	built := buildGeneratorTestSchema(t, []*csharp.ClassInfo{class}, []string{"Broken"})
	_, err := golang.New(golang.Config{PackageName: "models"}).Generate(built)
	if err == nil || !strings.Contains(err.Error(), `map enum type "Missing"`) {
		t.Fatalf("Generate() error = %v, want unresolved enum default", err)
	}
}

func TestGeneratorRescuesExplicitPolymorphicField(t *testing.T) {
	t.Parallel()

	base := &csharp.ClassInfo{
		Name:          "TBGEncounterDB",
		Namespace:     "MX.TableBoard",
		IsAbstract:    true,
		JsonConverter: "TBGEncounterDBConverter",
		Fields: []csharp.FieldInfo{{
			Name:      "EncounterId",
			Type:      "long",
			Modifiers: []string{"public"},
		}},
	}
	battle := &csharp.ClassInfo{
		Name:      "TBGBattleEncounterDB",
		Namespace: "MX.TableBoard",
		BaseTypes: []string{"TBGEncounterDB"},
	}
	holder := &csharp.ClassInfo{
		Name:      "Holder",
		Namespace: "MX.TableBoard",
		Fields: []csharp.FieldInfo{{
			Name:          "Encounter",
			Type:          "TBGEncounterDB",
			Modifiers:     []string{"public"},
			JsonConverter: "TBGEncounterDBConverter",
		}},
	}
	built := buildGeneratorTestSchema(
		t,
		[]*csharp.ClassInfo{base, battle, holder},
		[]string{"TBGEncounterDB", "TBGBattleEncounterDB", "Holder"},
	)
	artifacts, err := golang.New(golang.Config{PackageName: "models"}).Generate(built)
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

	class := &csharp.ClassInfo{
		Name:      "Values",
		BaseTypes: []string{"Collection<int>"},
		Fields: []csharp.FieldInfo{{
			Name:      "FieldValue",
			Type:      "int",
			Modifiers: []string{"public"},
		}},
		Properties: []csharp.PropertyInfo{{
			Name:      "PropertyValue",
			Type:      "int",
			Modifiers: []string{"public"},
			HasGetter: true,
		}},
	}
	built := buildGeneratorTestSchema(t, []*csharp.ClassInfo{class}, []string{"Values"})
	artifacts, err := golang.New(golang.Config{PackageName: "models"}).Generate(built)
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

	for _, test := range fieldPolicyCases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			built := buildGeneratorTestSchema(t, test.classes, test.selected)
			artifacts, err := golang.New(test.config).Generate(built)
			if err != nil {
				t.Fatalf("Generate() error = %v", err)
			}
			content := artifactContent(t, artifacts, test.artifact)
			assertGeneratedContent(t, content, test.contains, test.notContain)
		})
	}
}

func assertGeneratedContent(t *testing.T, content string, contains, notContain []string) {
	t.Helper()
	for _, want := range contains {
		if !strings.Contains(content, want) {
			t.Errorf("generated source does not contain %q\n%s", want, content)
		}
	}
	for _, unwanted := range notContain {
		if strings.Contains(content, unwanted) {
			t.Errorf("generated source unexpectedly contains %q\n%s", unwanted, content)
		}
	}
}
