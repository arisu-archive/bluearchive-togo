package backend

import (
	"reflect"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
	"github.com/arisu-archive/bluearchive-togo/pkg/generator"
)

func TestGoBackendProducesExistingArtifacts(t *testing.T) {
	t.Parallel()

	registry := types.NewRegistry()
	account := &types.ClassInfo{
		Name:      "AccountInfo",
		Namespace: "MX.NetworkProtocol",
		Properties: []types.PropertyInfo{
			{Name: "UserId", Type: "long", Modifiers: []string{"public"}, HasGetter: true},
		},
	}
	zeta := &types.ClassInfo{
		Name:      "ZetaInfo",
		Namespace: "MX.NetworkProtocol",
		Properties: []types.PropertyInfo{
			{Name: "UserId", Type: "long", Modifiers: []string{"public"}, HasGetter: true},
		},
	}
	empty := &types.ClassInfo{Name: "EmptyInfo", Namespace: "MX.NetworkProtocol"}
	for _, class := range []*types.ClassInfo{account, zeta, empty} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("register %s: %v", class.Name, err)
		}
	}

	b := NewGo(GoConfig{PackageName: "networkprotocol"})
	artifacts, err := b.Generate([]*types.ClassInfo{zeta, empty, account}, registry)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if got, want := b.Name(), "go"; got != want {
		t.Fatalf("Name() = %q, want %q", got, want)
	}
	if got, want := len(artifacts), 4; got != want {
		t.Fatalf("len(artifacts) = %d, want %d", got, want)
	}

	paths := []string{"unity_types.go", "mx_types.go", "AccountInfo.go", "ZetaInfo.go"}
	for i, want := range paths {
		if got := artifacts[i].Path; got != want {
			t.Errorf("artifacts[%d].Path = %q, want %q", i, got, want)
		}
	}

	direct := generator.NewGenerator(types.NewMapper(registry, nil, nil), "networkprotocol")
	wantAccount, err := direct.GenerateFile(account)
	if err != nil {
		t.Fatalf("direct GenerateFile(AccountInfo) error = %v", err)
	}
	wantZeta, err := direct.GenerateFile(zeta)
	if err != nil {
		t.Fatalf("direct GenerateFile(ZetaInfo) error = %v", err)
	}
	wantEmpty, err := direct.GenerateFile(empty)
	if err != nil {
		t.Fatalf("direct GenerateFile(EmptyInfo) error = %v", err)
	}
	if wantEmpty != "" {
		t.Fatalf("direct GenerateFile(EmptyInfo) = %q, want empty output", wantEmpty)
	}

	contents := []string{
		generator.GetUnityTypesFile("networkprotocol"),
		generator.GetMxTypesFile("networkprotocol"),
		wantAccount,
		wantZeta,
	}
	for i, want := range contents {
		if got := string(artifacts[i].Content); got != want {
			t.Errorf("artifacts[%d].Content does not match existing generator output", i)
		}
	}
}

func TestGoBackendDoesNotMutateSharedClassMetadata(t *testing.T) {
	t.Parallel()

	newBase := func() *types.ClassInfo {
		return &types.ClassInfo{
			Name: "TBGEncounterDB", Namespace: "MX.TableBoard",
			IsAbstract: true, JsonConverter: "TBGEncounterDBConverter",
			Properties: []types.PropertyInfo{
				{Name: "RewardUniqueIdByIndex", Type: "Dictionary<int, long>", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true},
				{Name: "EncounterId", Type: "long", Modifiers: []string{"public"}, HasGetter: true, HasSetter: true},
			},
		}
	}
	newBattle := func() *types.ClassInfo {
		return &types.ClassInfo{Name: "TBGBattleEncounterDB", Namespace: "MX.TableBoard", BaseTypes: []string{"TBGEncounterDB"}}
	}

	directBase := newBase()
	directRegistry := types.NewRegistry()
	for _, class := range []*types.ClassInfo{directBase, newBattle()} {
		if err := directRegistry.Register(class); err != nil {
			t.Fatalf("register direct class %s: %v", class.Name, err)
		}
	}
	wantCode, err := generator.NewGenerator(types.NewMapper(directRegistry, nil, nil), "tableboard").GenerateFile(directBase)
	if err != nil {
		t.Fatalf("direct GenerateFile(TBGEncounterDB) error = %v", err)
	}

	base := newBase()
	battle := newBattle()
	registry := types.NewRegistry()
	for _, class := range []*types.ClassInfo{base, battle} {
		if err := registry.Register(class); err != nil {
			t.Fatalf("register backend class %s: %v", class.Name, err)
		}
	}
	artifacts, err := NewGo(GoConfig{PackageName: "tableboard"}).Generate([]*types.ClassInfo{base, battle}, registry)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	if !reflect.DeepEqual(base, newBase()) {
		t.Errorf("Generate() mutated caller class metadata\ngot:  %#v\nwant: %#v", base, newBase())
	}
	registered, ok := registry.Lookup("MX.TableBoard.TBGEncounterDB")
	if !ok {
		t.Fatal("registry no longer contains MX.TableBoard.TBGEncounterDB")
	}
	if !reflect.DeepEqual(registered, newBase()) {
		t.Errorf("Generate() mutated registry class metadata\ngot:  %#v\nwant: %#v", registered, newBase())
	}

	for _, artifact := range artifacts {
		if artifact.Path == "TBGEncounterDB.go" {
			if got := string(artifact.Content); got != wantCode {
				t.Errorf("TBGEncounterDB.go content differs from direct generator output")
			}
			return
		}
	}
	t.Fatal("Generate() did not emit TBGEncounterDB.go")
}
