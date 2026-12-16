package golang

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

func TestGeneratedPackageCompilesAndConvertersRoundTrip(t *testing.T) {
	wireType := "type"
	modeDefault := "Mode.Ready"
	nullDefault := "null"
	classes := []*types.ClassInfo{
		{
			Name:   "ResponsePacket",
			Fields: []types.FieldInfo{{Name: "Code", Type: "int", Modifiers: []string{"public"}}},
		},
		{
			Name:   "EntityId",
			Fields: []types.FieldInfo{{Name: "UniqueId", Type: "int", Modifiers: []string{"public"}}},
		},
		{
			Name: "KillLog",
			Fields: []types.FieldInfo{
				{Name: "Frame", Type: "int", Modifiers: []string{"public"}},
				{Name: "EntityId", Type: "EntityId", Modifiers: []string{"public"}},
			},
		},
		{Name: "KillLogCollection", JsonConverter: "KillLogCollectionConverter"},
		{
			Name: "HexLocation",
			Fields: []types.FieldInfo{
				{Name: "X", Type: "int", Modifiers: []string{"public"}},
				{Name: "Y", Type: "int", Modifiers: []string{"public"}},
				{Name: "Z", Type: "int", Modifiers: []string{"public"}},
			},
		},
		{
			Name:   "Payload",
			Fields: []types.FieldInfo{{Name: "Value", Type: "int", Modifiers: []string{"public"}}},
		},
		{
			Name:       "Mode",
			IsEnum:     true,
			EnumValues: []types.EnumValue{{Name: "Ready"}, {Name: "Active"}},
		},
		{
			Name:   "Item",
			Fields: []types.FieldInfo{{Name: "ID", Type: "int", Modifiers: []string{"public"}}},
		},
		{
			Name:          "TBGEncounterDB",
			IsAbstract:    true,
			JsonConverter: "TBGEncounterDBConverter",
			Fields: []types.FieldInfo{
				{Name: "Type", Type: "int", Modifiers: []string{"public"}, JsonName: &wireType},
				{Name: "RewardUniqueIdByIndex", Type: "string", Modifiers: []string{"public"}},
			},
		},
		{
			Name:      "TBGBattleEncounterDB",
			BaseTypes: []string{"TBGEncounterDB"},
			Fields:    []types.FieldInfo{{Name: "Damage", Type: "int", Modifiers: []string{"public"}}},
		},
		{
			Name: "Envelope",
			Fields: []types.FieldInfo{
				{Name: "V2", Type: "Vector2", Modifiers: []string{"public"}, JsonConverter: "VectorConverter"},
				{Name: "V4", Type: "Vector4", Modifiers: []string{"public"}, JsonConverter: "VectorConverter"},
				{Name: "Hex", Type: "HexLocation", Modifiers: []string{"public"}, JsonConverter: "TBGHexLocationConverter"},
				{Name: "Payload", Type: "Payload", Modifiers: []string{"public"}, JsonConverter: "JsonStringConverter"},
				{Name: "Encounter", Type: "TBGEncounterDB", Modifiers: []string{"public"}, JsonConverter: "TBGEncounterDBConverter"},
				{Name: "Mode", Type: "Mode", Modifiers: []string{"public"}, DefaultValue: &modeDefault},
				{Name: "Item", Type: "Item", Modifiers: []string{"public"}, DefaultValue: &nullDefault},
			},
		},
	}
	selected := make([]string, len(classes))
	for i, class := range classes {
		selected[i] = class.Name
	}
	schema := buildGeneratorTestSchema(t, classes, selected)
	artifacts, err := New(Config{PackageName: "generated"}).Generate(schema)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	directory := t.TempDir()
	for _, artifact := range artifacts {
		writeGeneratedTestFile(t, directory, artifact.Path, artifact.Content)
	}
	writeGeneratedTestFile(t, directory, "generated_test.go", []byte(generatedRuntimeTest))

	command := exec.CommandContext(t.Context(), "go", "test", ".")
	command.Dir = directory
	command.Env = append(os.Environ(), "GO111MODULE=off")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("generated package does not compile or round-trip: %v\n%s", err, output)
	}
}

func writeGeneratedTestFile(t *testing.T, directory, name string, content []byte) {
	t.Helper()
	path := filepath.Join(directory, name)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

const generatedRuntimeTest = `package generated

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGeneratedConverters(t *testing.T) {
	v2 := EnvelopeV2Vec{X: 1, Y: 2}
	v4 := EnvelopeV4Vec{X: 3, Y: 4, Z: 5, W: 6}
	hex := EnvelopeHexHex{X: 7, Y: 8, Z: 9}
	payload := EnvelopePayloadStr{Value: 10}
	reward := TBGEncounterDBRewardUniqueIdByIndexStr("gift")
	item := Item{ID: 11}
	value := Envelope{
		V2: v2,
		V4: v4,
		Hex: &hex,
		Payload: &payload,
		Encounter: TBGEncounterDBPoly{Battle: &TBGBattleEncounterDB{
			TBGEncounterDB: TBGEncounterDB{Type: 1, RewardUniqueIdByIndex: reward},
			Damage: 12,
		}},
		Mode: EnvelopeModeDefault(Mode_Ready),
		Item: &item,
	}

	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	wire := string(data)
	for _, want := range []string{"\"V2\":[1,2]", "\"V4\":[3,4,5,6]", "\"Hex\":\"7,8,9\"", "\\\"Value\\\":10", "\\\"gift\\\""} {
		if !strings.Contains(wire, want) {
			t.Errorf("wire output does not contain %q: %s", want, wire)
		}
	}

	var decoded Envelope
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal() error = %v\n%s", err, data)
	}
	if decoded.V2.X != 1 || decoded.V2.Y != 2 || decoded.V4.W != 6 {
		t.Errorf("vector round-trip failed: %#v %#v", decoded.V2, decoded.V4)
	}
	if decoded.Hex == nil || decoded.Hex.X != 7 || decoded.Hex.Z != 9 {
		t.Errorf("hex round-trip failed: %#v", decoded.Hex)
	}
	if decoded.Payload == nil || decoded.Payload.Value != 10 {
		t.Errorf("JSON-string pointer round-trip failed: %#v", decoded.Payload)
	}
	if decoded.Encounter.Battle == nil || decoded.Encounter.Battle.Damage != 12 || decoded.Encounter.Battle.RewardUniqueIdByIndex != "gift" {
		t.Errorf("polymorphic/reward round-trip failed: %#v", decoded.Encounter)
	}
	if decoded.Mode != EnvelopeModeDefault(Mode_Ready) {
		t.Errorf("default round-trip failed: %v", decoded.Mode)
	}
	if decoded.Item == nil || decoded.Item.ID != 11 {
		t.Errorf("pointer round-trip failed: %#v", decoded.Item)
	}

	kills := KillLogCollection{{Frame: 14, EntityId: &EntityId{UniqueId: 13}}}
	killData, err := json.Marshal(kills)
	if err != nil {
		t.Fatalf("KillLog Marshal() error = %v", err)
	}
	if string(killData) != "{\"13\":14}" {
		t.Errorf("KillLog wire = %s", killData)
	}
	var decodedKills KillLogCollection
	if err := json.Unmarshal(killData, &decodedKills); err != nil {
		t.Fatalf("KillLog Unmarshal() error = %v", err)
	}
	if len(decodedKills) != 1 || decodedKills[0].Frame != 14 || decodedKills[0].EntityId.UniqueId != 13 {
		t.Errorf("KillLog round-trip failed: %#v", decodedKills)
	}
}
`
