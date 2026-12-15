package golang_test

import (
	"bytes"
	"context"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter"
	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
	"github.com/arisu-archive/bluearchive-togo/pkg/generator"
	"github.com/arisu-archive/bluearchive-togo/pkg/generator/golang"
	csp "github.com/arisu-archive/bluearchive-togo/pkg/parser"
	"github.com/sirupsen/logrus"
)

const memoryPackFullFixtureCS = `
using System;
using System.Collections.Generic;
using System.Collections.ObjectModel;
using FlatData;
using MemoryPack;
using Newtonsoft.Json;
using Newtonsoft.Json.Converters;
using UnityEngine;

[MemoryPackable(GenerateType.Object)]
public struct AutoUseRuleDAO : IMemoryPackable<AutoUseRuleDAO>
{
	public static readonly AutoUseRuleDAO Empty;
	public int TryCount;
	public string ConditionArgument;
	public List<int> Counts;

	[JsonIgnore]
	public bool IsValid { get; }
}

namespace FlatData
{
	public enum StatType
	{
		None = 0,
		AttackPower = 1
	}

	public enum CompactCode : byte
	{
		Zero = 0,
		One = 1
	}
}

namespace MX.Logic.Skills
{
	[Flags]
	[JsonConverter(typeof(StringEnumConverter))]
	public enum TargetSideId
	{
		None = 0,
		Self = 1 << 1,
		Ally = 6,
		All = Self | Ally
	}

	[MemoryPackable(GenerateType.Object)]
	public struct CountConstraint : IMemoryPackable<CountConstraint>
	{
		public int Min;
		public int Max;
	}

	[MemoryPackable(GenerateType.Object)]
	public struct EchelonConstraint : IMemoryPackable<EchelonConstraint>
	{
		public static readonly EchelonConstraint Empty;
		public CountConstraint Count;
		public TargetSideId Side;
		public Vector2 Offset;

		public bool IsEmpty { get; }
	}

	[MemoryPackable(GenerateType.Object)]
	public struct ManagedPositionSetting : IMemoryPackable<ManagedPositionSetting>
	{
		public Vector3 WorldPosition;
		public string BoneNameCustom;
		public StatType Stat;
		public CompactCode Code;
	}

	[MemoryPackable(GenerateType.Object)]
	public struct IgnoredFieldStruct : IMemoryPackable<IgnoredFieldStruct>
	{
		public int KeepA;
		[MemoryPackIgnore]
		public UnresolvedExternalType IgnoredRef;
		public int KeepB;
	}

	[MemoryPackable(GenerateType.Object)]
	public struct SpawnSourceConstraint : IMemoryPackable<SpawnSourceConstraint>
	{
		public SourceType[] SpawnSources;

		public enum SourceType
		{
			None = 0,
			Character = 1
		}
	}
}

namespace MX.Logic.Data
{
	[MemoryPackable(GenerateType.Object)]
	public class ArmorTypeCondition : IMemoryPackable<ArmorTypeCondition>
	{
		public int ArmorId;
	}
}

namespace MX.Logic.GenericCondition
{
	public class ArmorTypeCondition
	{
		public string Unrelated;
	}
}

namespace MX.GameData.DAO.Battle
{
	using MX.Logic.Data;

	[MemoryPackable(GenerateType.Object)]
	[MemoryPackUnion(0, typeof(AreaEntityDAO))]
	[MemoryPackUnion(1, typeof(CircleAreaEntityDAO))]
	[MemoryPackUnion(3, typeof(FanAreaEntityDAO))]
	[MemoryPackUnion(4, typeof(DonutAreaEntityDAO))]
	[MemoryPackUnion(52, typeof(BreathAreaEntityDAO))]
	public abstract class SkillEntityDAO : IMemoryPackFormatterRegister
	{
		public string name;
		public int EntityId;
	}

	[MemoryPackable(GenerateType.Object)]
	[MemoryPackUnion(10, typeof(CircleAreaEntityDAO))]
	[MemoryPackUnion(20, typeof(FanAreaEntityDAO))]
	[MemoryPackUnion(30, typeof(DonutAreaEntityDAO))]
	[MemoryPackUnion(52, typeof(BreathAreaEntityDAO))]
	public abstract class AreaEntityDAO : SkillEntityDAO, IMemoryPackFormatterRegister
	{
		public bool AttachTarget;
		public float Radius;
	}

	[MemoryPackable(GenerateType.Object)]
	public class CircleAreaEntityDAO : AreaEntityDAO, IMemoryPackable<CircleAreaEntityDAO>
	{
		public float ExtraRadius;
	}

	[MemoryPackable(GenerateType.Object)]
	public class FanAreaEntityDAO : AreaEntityDAO, IMemoryPackable<FanAreaEntityDAO>
	{
		public float FanAngle;
	}

	[MemoryPackable(GenerateType.Object)]
	public class DonutAreaEntityDAO : FanAreaEntityDAO, IMemoryPackable<DonutAreaEntityDAO>
	{
		public float InnerRadius;
	}

	[MemoryPackable(GenerateType.Object)]
	public class BreathAreaEntityDAO : FanAreaEntityDAO, IMemoryPackable<BreathAreaEntityDAO>
	{
		public int TickInterval;
	}

	[MemoryPackable(GenerateType.Object)]
	[MemoryPackUnion(0, typeof(NewSkillActionDAO))]
	[MemoryPackUnion(1, typeof(NormalAttackSkillActionDAO))]
	public abstract class SkillLogicDAO : IMemoryPackFormatterRegister
	{
		public string name;
		public string SkillDataKey;
	}

	[MemoryPackable(GenerateType.Object)]
	[MemoryPackUnion(0, typeof(NormalAttackSkillActionDAO))]
	public abstract class NewSkillActionDAO : SkillLogicDAO, IMemoryPackFormatterRegister
	{
		public int Range;
		public AreaEntityDAO Area;
		public SkillEntityDAO MainEntity;
		public MX.Logic.Skills.EchelonConstraint Constraint;
		public MX.Logic.Skills.ManagedPositionSetting Pos;
		public MX.Logic.Skills.IgnoredFieldStruct IgnoredStruct;
		public MX.Logic.Skills.SpawnSourceConstraint SpawnSource;
		public ArmorTypeCondition ArmorCondition;
		public AutoUseRuleDAO AutoUseRule;

		public abstract int Duration { get; }
	}

	[MemoryPackable(GenerateType.Object)]
	public class NormalAttackSkillActionDAO : NewSkillActionDAO, IMemoryPackable<NormalAttackSkillActionDAO>
	{
		public int ShotCount;
		[MemoryPackIgnore]
		public System.Type ResolvedRuntimeType;

		public override int Duration { get; }
	}
}

namespace MX.AppData.DAO.Battle
{
	[MemoryPackable(GenerateType.Object)]
	public class ActionEffectDAO : ICloneable, IMemoryPackable<ActionEffectDAO>
	{
		[CompilerGenerated]
		private readonly int _Frame_k__BackingField;
		public int TriggerTag;
		public string EffectPath;

		public int Frame { [CompilerGenerated] get; [CompilerGenerated] set; }
	}

	[MemoryPackable(GenerateType.Object)]
	public class BattleItemEffectDAO : IMemoryPackable<BattleItemEffectDAO>
	{
		public string BattleItemName;
		public float Scale;
	}

	[MemoryPackable(GenerateType.Collection)]
	public class BattleItemEffectCollection : KeyedCollection<string, MX.AppData.DAO.Battle.BattleItemEffectDAO>, IMemoryPackFormatterRegister
	{
	}

	[MemoryPackable(GenerateType.Object)]
	public class SkillVisualDAO : IMemoryPackable<SkillVisualDAO>
	{
		public string name;
		public List<ActionEffectDAO> ActionEffects;
		public BattleItemEffectCollection BattleItems;
		public List<string> Tags;
	}
}
`

func runMemoryPackPipeline(t *testing.T, csSource string, roots []string, mappings map[string]string) ([]generator.Artifact, error) {
	t.Helper()
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "Fixture.cs")
	if err := os.WriteFile(srcPath, []byte(csSource), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	p := csp.NewParser()
	classes, err := p.ParseFile(context.Background(), srcPath)
	if err != nil {
		return nil, err
	}
	registry := types.NewRegistry()
	for _, class := range classes {
		if err := registry.Register(class); err != nil {
			return nil, err
		}
	}
	logger := logrus.New()
	logger.SetLevel(logrus.ErrorLevel)
	resolver := types.NewResolver(
		registry,
		mappings,
		logger,
		types.WithDependencyExpander(types.MemoryPackDependencies),
		types.WithMemoryPackMode(true),
	)
	selected, err := resolver.ResolveRoots(roots)
	if err != nil {
		return nil, err
	}
	schema, err := types.BuildSchemaWithOptions(
		selected,
		registry,
		types.WithMemoryPackSchema(),
		types.WithSchemaRoots(roots),
		types.WithSchemaNamespaceMappings(mappings),
	)
	if err != nil {
		return nil, err
	}
	gen := golang.NewMemoryPack(golang.Config{
		PackageName:       "battledao",
		NamespaceMappings: mappings,
	})
	return gen.Generate(schema)
}

func artifactsByPath(artifacts []generator.Artifact) map[string]string {
	out := make(map[string]string, len(artifacts))
	for _, a := range artifacts {
		out[a.Path] = string(a.Content)
	}
	return out
}

func TestMemoryPackFullFixtureGeneration(t *testing.T) {
	t.Parallel()

	roots := []string{
		"MX.GameData.DAO.Battle.SkillLogicDAO",
		"MX.AppData.DAO.Battle.SkillVisualDAO",
	}
	mappings := map[string]string{
		"FlatData": "example.com/flatdata",
	}

	artifacts, err := runMemoryPackPipeline(t, memoryPackFullFixtureCS, roots, mappings)
	if err != nil {
		t.Fatalf("runMemoryPackPipeline() error = %v", err)
	}
	files := artifactsByPath(artifacts)

	// Every generated .go file must parse as valid Go syntax.
	fset := token.NewFileSet()
	for name, content := range files {
		if _, parseErr := parser.ParseFile(fset, name, content, parser.AllErrors); parseErr != nil {
			t.Fatalf("generated %s has invalid Go syntax: %v\n%s", name, parseErr, content)
		}
	}

	// 1. Determinism: second run must produce byte-identical artifacts.
	artifacts2, err := runMemoryPackPipeline(t, memoryPackFullFixtureCS, roots, mappings)
	if err != nil {
		t.Fatalf("second runMemoryPackPipeline() error = %v", err)
	}
	if len(artifacts) != len(artifacts2) {
		t.Fatalf("artifact count mismatch across runs: %d vs %d", len(artifacts), len(artifacts2))
	}
	for i := range artifacts {
		if artifacts[i].Path != artifacts2[i].Path || !bytes.Equal(artifacts[i].Content, artifacts2[i].Content) {
			t.Fatalf("non-deterministic output at %s", artifacts[i].Path)
		}
	}

	// 2. Unity unmanaged types emitted with MemoryPackUnmanaged().
	unity := files["unity_types.go"]
	for _, want := range []string{
		"func (Vector2) MemoryPackUnmanaged() {}",
		"func (Vector3) MemoryPackUnmanaged() {}",
	} {
		if !strings.Contains(unity, want) {
			t.Errorf("unity_types.go missing %q:\n%s", want, unity)
		}
	}
	if _, hasMx := files["mx_types.go"]; hasMx {
		t.Errorf("go-memorypack must not emit legacy mx_types.go")
	}

	// 3. Backing-field order: Frame MUST precede TriggerTag in ActionEffectDAO.
	actionEffect := files["ActionEffectDAO.go"]
	frameIdx := strings.Index(actionEffect, "Frame int32")
	triggerIdx := strings.Index(actionEffect, "TriggerTag int32")
	if frameIdx < 0 || triggerIdx < 0 || frameIdx >= triggerIdx {
		t.Errorf("ActionEffectDAO.go must place Frame before TriggerTag:\n%s", actionEffect)
	}
	if strings.Count(actionEffect, "Frame int32") != 1 {
		t.Errorf("ActionEffectDAO.go duplicated Frame:\n%s", actionEffect)
	}

	// 4. Get-only properties:
	// - Duration emitted on NewSkillActionDAOBase, NOT duplicated on NormalAttackSkillActionDAO (override).
	// - IsValid emitted on managed AutoUseRuleDAO.
	// - IsEmpty NOT emitted on unmanaged EchelonConstraint.
	newSkillAction := files["NewSkillActionDAO.go"]
	if !strings.Contains(newSkillAction, "Duration int32") {
		t.Errorf("NewSkillActionDAO.go missing get-only Duration:\n%s", newSkillAction)
	}
	normalAttack := files["NormalAttackSkillActionDAO.go"]
	if strings.Contains(normalAttack, "Duration") {
		t.Errorf("NormalAttackSkillActionDAO.go should not duplicate override Duration:\n%s", normalAttack)
	}
	if strings.Contains(normalAttack, "ResolvedRuntimeType") {
		t.Errorf("NormalAttackSkillActionDAO.go must omit [MemoryPackIgnore] ResolvedRuntimeType:\n%s", normalAttack)
	}
	autoUse := files["AutoUseRuleDAO.go"]
	if !strings.Contains(autoUse, "IsValid bool") {
		t.Errorf("AutoUseRuleDAO.go (global namespace managed struct) missing get-only IsValid:\n%s", autoUse)
	}
	if strings.Contains(autoUse, "MemoryPackUnmanaged") {
		t.Errorf("managed AutoUseRuleDAO must NOT implement MemoryPackUnmanaged:\n%s", autoUse)
	}

	// 5. Exact unmanaged vs managed struct classification.
	for _, unmanagedName := range []string{"CountConstraint.go", "EchelonConstraint.go"} {
		src := files[unmanagedName]
		if !strings.Contains(src, "MemoryPackUnmanaged() {}") {
			t.Errorf("%s must implement MemoryPackUnmanaged():\n%s", unmanagedName, src)
		}
	}
	if strings.Contains(files["EchelonConstraint.go"], "IsEmpty") {
		t.Errorf("unmanaged EchelonConstraint.go must NOT include computed get-only IsEmpty:\n%s", files["EchelonConstraint.go"])
	}
	for _, managedName := range []string{"ManagedPositionSetting.go", "IgnoredFieldStruct.go", "AutoUseRuleDAO.go"} {
		src := files[managedName]
		if strings.Contains(src, "MemoryPackUnmanaged") {
			t.Errorf("managed %s must NOT implement MemoryPackUnmanaged():\n%s", managedName, src)
		}
	}
	if strings.Contains(files["IgnoredFieldStruct.go"], "IgnoredRef") {
		t.Errorf("IgnoredFieldStruct.go must omit [MemoryPackIgnore] IgnoredRef:\n%s", files["IgnoredFieldStruct.go"])
	}

	// 6. Intermediate abstract unions with divergent tag numbers + concrete-only RegisterUnion.
	unionsSrc := files["unions.go"]
	for _, want := range []string{
		"memorypack.RegisterUnion[SkillEntityDAO](",
		"memorypack.UnionMember{Tag: 1, Value: (*CircleAreaEntityDAO)(nil)}",
		"memorypack.UnionMember{Tag: 3, Value: (*FanAreaEntityDAO)(nil)}",
		"memorypack.UnionMember{Tag: 4, Value: (*DonutAreaEntityDAO)(nil)}",
		"memorypack.UnionMember{Tag: 52, Value: (*BreathAreaEntityDAO)(nil)}",
		"memorypack.RegisterUnion[AreaEntityDAO](",
		"memorypack.UnionMember{Tag: 10, Value: (*CircleAreaEntityDAO)(nil)}",
		"memorypack.UnionMember{Tag: 20, Value: (*FanAreaEntityDAO)(nil)}",
		"memorypack.UnionMember{Tag: 30, Value: (*DonutAreaEntityDAO)(nil)}",
		"memorypack.RegisterUnion[SkillLogicDAO](",
		"memorypack.RegisterUnion[NewSkillActionDAO](",
	} {
		if !strings.Contains(unionsSrc, want) {
			t.Errorf("unions.go missing %q:\n%s", want, unionsSrc)
		}
	}
	for _, forbidden := range []string{
		"(*AreaEntityDAO)(nil)",
		"(*NewSkillActionDAO)(nil)",
	} {
		if strings.Contains(unionsSrc, forbidden) {
			t.Errorf("unions.go must not register abstract interface member %q:\n%s", forbidden, unionsSrc)
		}
	}

	// 7. No promoted-MarshalJSON clobbering on concrete base FanAreaEntityDAO -> DonutAreaEntityDAO.
	fanSrc := files["FanAreaEntityDAO.go"]
	if !strings.Contains(fanSrc, "type FanAreaEntityDAOBase struct") || !strings.Contains(fanSrc, "type FanAreaEntityDAO struct {\n\tFanAreaEntityDAOBase\n}") {
		t.Errorf("FanAreaEntityDAO.go must split FanAreaEntityDAOBase from FanAreaEntityDAO:\n%s", fanSrc)
	}
	if !strings.Contains(fanSrc, `MemoryPackJSONType: "FanAreaEntityDAO"`) {
		t.Errorf("FanAreaEntityDAO.go missing $type MarshalJSON:\n%s", fanSrc)
	}
	donutSrc := files["DonutAreaEntityDAO.go"]
	if !strings.Contains(donutSrc, "\tFanAreaEntityDAOBase\n") {
		t.Errorf("DonutAreaEntityDAO.go must embed FanAreaEntityDAOBase (not FanAreaEntityDAO):\n%s", donutSrc)
	}
	if strings.Contains(donutSrc, "\tFanAreaEntityDAO\n") {
		t.Errorf("DonutAreaEntityDAO.go must NOT embed FanAreaEntityDAO directly:\n%s", donutSrc)
	}
	if !strings.Contains(donutSrc, `MemoryPackJSONType: "DonutAreaEntityDAO"`) {
		t.Errorf("DonutAreaEntityDAO.go missing $type MarshalJSON:\n%s", donutSrc)
	}

	// 8. KeyedCollection (GenerateType.Collection) & *string for null vs "".
	collSrc := files["BattleItemEffectCollection.go"]
	if !strings.Contains(collSrc, "type BattleItemEffectCollection []*BattleItemEffectDAO") {
		t.Errorf("BattleItemEffectCollection.go unexpected content:\n%s", collSrc)
	}
	visualSrc := files["SkillVisualDAO.go"]
	for _, want := range []string{
		"Name *string `json:\"name\"`",
		"ActionEffects []*ActionEffectDAO `json:\"ActionEffects\"`",
		"BattleItems BattleItemEffectCollection `json:\"BattleItems\"`",
		"Tags []*string `json:\"Tags\"`",
	} {
		if !strings.Contains(visualSrc, want) {
			t.Errorf("SkillVisualDAO.go missing %q:\n%s", want, visualSrc)
		}
	}

	// 9. Numeric [Flags] enum with Go constants despite [JsonConverter(typeof(StringEnumConverter))].
	enumSrc := files["TargetSideId.go"]
	for _, want := range []string{
		"type TargetSideId int32",
		"TargetSideId_None TargetSideId = 0",
		"TargetSideId_Self TargetSideId = 2",
		"TargetSideId_Ally TargetSideId = 6",
		"TargetSideId_All TargetSideId = 6",
	} {
		if !strings.Contains(enumSrc, want) {
			t.Errorf("TargetSideId.go missing %q:\n%s", want, enumSrc)
		}
	}

	// 9b. Nested enum & C# using disambiguation.
	if nestedSrc := files["SpawnSourceConstraint_SourceType.go"]; !strings.Contains(nestedSrc, "SpawnSourceConstraint_SourceType_Character") {
		t.Errorf("SpawnSourceConstraint_SourceType.go missing nested enum member:\n%s", nestedSrc)
	}
	if armorSrc := files["ArmorTypeCondition.go"]; !strings.Contains(armorSrc, "ArmorId int32") {
		t.Errorf("ArmorTypeCondition.go resolved wrong namespace (expected MX.Logic.Data):\n%s", armorSrc)
	}

	// 10. Decode* entrypoints with Remaining() == 0 and finite float checks.
	decodeSrc := files["decode.go"]
	for _, want := range []string{
		"func DecodeSkillLogic(data []byte) (SkillLogicDAO, error)",
		"func DecodeSkillVisual(data []byte) (*SkillVisualDAO, error)",
		"r.Remaining() != 0",
		"validateFiniteFloats",
		"math.IsNaN",
		"math.IsInf",
	} {
		if !strings.Contains(decodeSrc, want) {
			t.Errorf("decode.go missing %q:\n%s", want, decodeSrc)
		}
	}
}

func TestMemoryPackFailHardErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		source  string
		roots   []string
		wantErr string
	}{
		{
			name: "missing root type",
			source: `
namespace MX.Battle {
	[MemoryPackable(GenerateType.Object)]
	public class PresentDAO { public int Id; }
}`,
			roots:   []string{"MX.Battle.MissingDAO"},
			wantErr: `root type "MX.Battle.MissingDAO" not found`,
		},
		{
			name: "unresolved member type",
			source: `
namespace MX.Battle {
	[MemoryPackable(GenerateType.Object)]
	public class BrokenDAO { public UnknownMissingType Missing; }
}`,
			roots:   []string{"MX.Battle.BrokenDAO"},
			wantErr: `unresolved type "UnknownMissingType"`,
		},
		{
			name: "unsupported MemoryPackOrder",
			source: `
namespace MX.Battle {
	[MemoryPackable(GenerateType.Object)]
	public class OrderedDAO {
		[MemoryPackOrder(0)]
		public int First;
	}
}`,
			roots:   []string{"MX.Battle.OrderedDAO"},
			wantErr: "unsupported [MemoryPackOrder(0)]",
		},
		{
			name: "unsupported type-level custom formatter",
			source: `
namespace MX.Battle {
	[MemoryPackable(GenerateType.Object)]
	[MemoryPackCustomFormatter(typeof(CustomFmt))]
	public class FormattedDAO {
		public int Value;
	}
}`,
			roots:   []string{"MX.Battle.FormattedDAO"},
			wantErr: "unsupported MemoryPack custom formatter",
		},
		{
			name: "unsupported member-level custom formatter",
			source: `
namespace MX.Battle {
	[MemoryPackable(GenerateType.Object)]
	public class MemberFormattedDAO {
		[Utf16StringFormatter]
		public string Value;
	}
}`,
			roots:   []string{"MX.Battle.MemberFormattedDAO"},
			wantErr: "unsupported MemoryPack custom formatter",
		},
		{
			name: "unsupported GenerateType.VersionTolerant",
			source: `
namespace MX.Battle {
	[MemoryPackable(GenerateType.VersionTolerant)]
	public class VersionedDAO {
		public int Value;
	}
}`,
			roots:   []string{"MX.Battle.VersionedDAO"},
			wantErr: "unsupported MemoryPack GenerateType.VersionTolerant",
		},
		{
			name: "duplicate union tags",
			source: `
namespace MX.Battle {
	[MemoryPackable(GenerateType.Object)]
	[MemoryPackUnion(1, typeof(SubA))]
	[MemoryPackUnion(1, typeof(SubB))]
	public abstract class BaseUnion {}
	[MemoryPackable(GenerateType.Object)]
	public class SubA : BaseUnion {}
	[MemoryPackable(GenerateType.Object)]
	public class SubB : BaseUnion {}
}`,
			roots:   []string{"MX.Battle.BaseUnion"},
			wantErr: "duplicate [MemoryPackUnion] tag 1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := runMemoryPackPipeline(t, tt.source, tt.roots, nil)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want substring %q", err, tt.wantErr)
			}
		})
	}
}

func TestMemoryPackEndToEndConverterWithRoots(t *testing.T) {
	t.Parallel()

	inputDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(inputDir, "Fixture.cs"), []byte(memoryPackFullFixtureCS), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	outDir := filepath.Join(t.TempDir(), "battledao")
	logger := logrus.New()
	logger.SetLevel(logrus.ErrorLevel)

	conv := converter.NewConverter(
		inputDir,
		outDir,
		converter.WithLogger(logger),
		converter.WithModulePath("example.com/battledao"),
		converter.WithTargets(converter.TargetGoMemoryPack),
		converter.WithRoots(
			"MX.GameData.DAO.Battle.SkillLogicDAO",
			"MX.AppData.DAO.Battle.SkillVisualDAO",
		),
		converter.WithNamespaceMappings(map[string]string{
			"FlatData": "example.com/flatdata",
		}),
	)
	if err := conv.Convert(context.Background()); err != nil {
		t.Fatalf("Convert() error = %v", err)
	}
	for _, expected := range []string{
		"unity_types.go",
		"unions.go",
		"decode.go",
		"SkillLogicDAO.go",
		"SkillVisualDAO.go",
		"AutoUseRuleDAO.go",
		"ActionEffectDAO.go",
		"BattleItemEffectCollection.go",
		"DonutAreaEntityDAO.go",
		"FanAreaEntityDAO.go",
	} {
		if _, err := os.Stat(filepath.Join(outDir, expected)); err != nil {
			t.Errorf("expected generated file %s: %v", expected, err)
		}
	}
}
