package golang_test

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"

	"github.com/arisu-archive/bluearchive-togo/internal/artifact"
	"github.com/arisu-archive/bluearchive-togo/internal/convert"
	"github.com/arisu-archive/bluearchive-togo/internal/csharp"
	"github.com/arisu-archive/bluearchive-togo/internal/golang"
	"github.com/arisu-archive/bluearchive-togo/internal/memorypack"
	"github.com/arisu-archive/bluearchive-togo/internal/resolve"
	"github.com/arisu-archive/bluearchive-togo/internal/schema"

	csp "github.com/arisu-archive/bluearchive-togo/internal/parser"
	memorypackv2 "github.com/arisu-archive/memorypack-go/v2"
)

// Keep github.com/arisu-archive/memorypack-go/v2 as a direct test-only
// dependency in go.mod so go list -m resolves it hermetically offline.
var _ = memorypackv2.NewReader

func readTestdataFile(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read testdata/%s: %v", name, err)
	}
	return string(data)
}

func runMemoryPackPipeline(t *testing.T, csSource string, roots []string, mappings map[string]string) ([]artifact.Artifact, error) {
	t.Helper()
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "Fixture.cs")
	if err := os.WriteFile(srcPath, []byte(csSource), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	p := csp.NewParser()
	classes, err := p.ParseFile(t.Context(), srcPath)
	if err != nil {
		return nil, err
	}
	registry := csharp.NewRegistry()
	for _, class := range classes {
		if regErr := registry.Register(class); regErr != nil {
			return nil, regErr
		}
	}
	logger := logrus.New()
	logger.SetLevel(logrus.ErrorLevel)
	mpIndex := memorypack.NewIndex(registry, mappings)
	resolver := resolve.New(
		registry,
		mappings,
		logger,
		resolve.WithDependencyExpander(resolve.MemoryPackDependencies),
		resolve.WithMemoryPackIndex(mpIndex),
	)
	selected, err := resolver.ResolveRoots(roots)
	if err != nil {
		return nil, err
	}
	built, err := schema.Build(
		selected,
		registry,
		schema.WithMemoryPackIndex(mpIndex),
		schema.WithRoots(roots),
		schema.WithNamespaceMappings(mappings),
	)
	if err != nil {
		return nil, err
	}
	gen := golang.NewMemoryPack(golang.Config{
		PackageName:       "battledao",
		NamespaceMappings: mappings,
	})
	return gen.Generate(built)
}

func artifactsByPath(artifacts []artifact.Artifact) map[string]string {
	out := make(map[string]string, len(artifacts))
	for _, a := range artifacts {
		out[a.Path] = string(a.Content)
	}
	return out
}

// parseRegisteredUnions parses unions.go via go/ast and returns
// map[UnionInterfaceName]map[Tag]ConcreteTypeName so swapping any two
// RegisterUnion[...] tables is detected deterministically.
func parseRegisteredUnions(t *testing.T, src string) map[string]map[uint16]string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "unions.go", src, parser.AllErrors)
	if err != nil {
		t.Fatalf("parse unions.go: %v\n%s", err, src)
	}
	result := make(map[string]map[uint16]string)
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		idxExpr, ok := call.Fun.(*ast.IndexExpr)
		if !ok {
			return true
		}
		sel, ok := idxExpr.X.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "RegisterUnion" {
			return true
		}
		ifaceIdent, ok := idxExpr.Index.(*ast.Ident)
		if !ok {
			t.Fatalf("expected interface ident in RegisterUnion[...], got %T", idxExpr.Index)
		}
		ifaceName := ifaceIdent.Name
		if _, dup := result[ifaceName]; dup {
			t.Fatalf("duplicate RegisterUnion[%s] call", ifaceName)
		}
		result[ifaceName] = parseUnionMemberArgs(t, ifaceName, call.Args)
		return true
	})
	return result
}

func parseUnionMemberArgs(t *testing.T, ifaceName string, args []ast.Expr) map[uint16]string {
	t.Helper()
	members := make(map[uint16]string, len(args))
	for _, arg := range args {
		comp, ok := arg.(*ast.CompositeLit)
		if !ok {
			t.Fatalf("RegisterUnion[%s]: expected UnionMember composite literal, got %T", ifaceName, arg)
		}
		tag, typeName := parseUnionMemberLiteral(t, ifaceName, comp)
		members[tag] = typeName
	}
	return members
}

func parseUnionMemberLiteral(t *testing.T, ifaceName string, comp *ast.CompositeLit) (uint16, string) {
	t.Helper()
	var (
		tag      uint16
		hasTag   bool
		typeName string
	)
	for _, elt := range comp.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch key.Name {
		case "Tag":
			lit, ok := kv.Value.(*ast.BasicLit)
			if !ok {
				t.Fatalf("RegisterUnion[%s]: Tag is not a basic literal", ifaceName)
			}
			v, err := strconv.ParseUint(lit.Value, 0, 16)
			if err != nil {
				t.Fatalf("RegisterUnion[%s]: invalid Tag %q: %v", ifaceName, lit.Value, err)
			}
			tag = uint16(v)
			hasTag = true
		case "Value":
			typeName = parseUnionValueTypeName(t, ifaceName, kv.Value)
		}
	}
	if !hasTag || typeName == "" {
		t.Fatalf("RegisterUnion[%s]: incomplete UnionMember literal", ifaceName)
	}
	return tag, typeName
}

func parseUnionValueTypeName(t *testing.T, ifaceName string, expr ast.Expr) string {
	t.Helper()
	conv, ok := expr.(*ast.CallExpr)
	if !ok {
		t.Fatalf("RegisterUnion[%s]: Value is not (*T)(nil), got %T", ifaceName, expr)
	}
	paren, ok := conv.Fun.(*ast.ParenExpr)
	if !ok {
		t.Fatalf("RegisterUnion[%s]: Value fun is not (*T), got %T", ifaceName, conv.Fun)
	}
	star, ok := paren.X.(*ast.StarExpr)
	if !ok {
		t.Fatalf("RegisterUnion[%s]: Value type is not *T, got %T", ifaceName, paren.X)
	}
	ident, ok := star.X.(*ast.Ident)
	if !ok {
		t.Fatalf("RegisterUnion[%s]: Value target is not ident, got %T", ifaceName, star.X)
	}
	return ident.Name
}

func TestMemoryPackFullFixtureGeneration(t *testing.T) {
	t.Parallel()

	fullFixtureCS := readTestdataFile(t, "full_fixture.cs")
	roots := []string{
		"MX.GameData.DAO.Battle.LogicEffectDAO",
		"MX.GameData.DAO.Battle.SkillLogicDAO",
		"MX.AppData.DAO.Battle.SkillVisualDAO",
	}
	mappings := map[string]string{
		"FlatData": "example.com/flatdata",
	}

	artifacts, err := runMemoryPackPipeline(t, fullFixtureCS, roots, mappings)
	if err != nil {
		t.Fatalf("runMemoryPackPipeline() error = %v", err)
	}
	files := artifactsByPath(artifacts)

	fset := token.NewFileSet()
	for name, content := range files {
		if _, parseErr := parser.ParseFile(fset, name, content, parser.AllErrors); parseErr != nil {
			t.Fatalf("generated %s has invalid Go syntax: %v\n%s", name, parseErr, content)
		}
	}

	// 1. Determinism: second run must produce byte-identical artifacts.
	artifacts2, err := runMemoryPackPipeline(t, fullFixtureCS, roots, mappings)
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
		t.Error("go-memorypack must not emit legacy mx_types.go")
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

	// 4. Get-only properties & unmanaged vs managed classification.
	assertMemoryPackPropertyAndUnmanagedRules(t, files)

	// 5. AST-based interface-scoped verification of all union tables.
	assertFullFixtureUnions(t, files["unions.go"])

	// 6. Split base, [MemoryPackInclude], KeyedCollection, enums, nested types, Decode*.
	assertFullFixtureDetails(t, files)
}

func assertMemoryPackPropertyAndUnmanagedRules(t *testing.T, files map[string]string) {
	t.Helper()
	if !strings.Contains(files["NewSkillActionDAO.go"], "Duration int32") {
		t.Errorf("NewSkillActionDAO.go missing get-only Duration:\n%s", files["NewSkillActionDAO.go"])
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

	for _, unmanagedName := range []string{"EssentialCandidateRule.go", "CountConstraint.go", "EchelonConstraint.go"} {
		if !strings.Contains(files[unmanagedName], "MemoryPackUnmanaged() {}") {
			t.Errorf("%s must implement MemoryPackUnmanaged():\n%s", unmanagedName, files[unmanagedName])
		}
	}
	if strings.Contains(files["EssentialCandidateRule.go"], "IsValid") {
		t.Errorf("unmanaged EssentialCandidateRule.go must NOT include computed get-only IsValid:\n%s", files["EssentialCandidateRule.go"])
	}
	if strings.Contains(files["EchelonConstraint.go"], "IsEmpty") {
		t.Errorf("unmanaged EchelonConstraint.go must NOT include computed get-only IsEmpty:\n%s", files["EchelonConstraint.go"])
	}
	for _, managedName := range []string{"ManagedPositionSetting.go", "IgnoredFieldStruct.go", "AutoUseRuleDAO.go"} {
		if strings.Contains(files[managedName], "MemoryPackUnmanaged") {
			t.Errorf("managed %s must NOT implement MemoryPackUnmanaged():\n%s", managedName, files[managedName])
		}
	}
	if strings.Contains(files["IgnoredFieldStruct.go"], "IgnoredRef") {
		t.Errorf("IgnoredFieldStruct.go must omit [MemoryPackIgnore] IgnoredRef:\n%s", files["IgnoredFieldStruct.go"])
	}
}

func assertFullFixtureUnions(t *testing.T, unionsSrc string) {
	t.Helper()
	gotUnions := parseRegisteredUnions(t, unionsSrc)
	wantUnions := map[string]map[uint16]string{
		"LogicEffectDAO": {
			0: "DamageEffectDAO",
			1: "IncludedPrivateEffectDAO",
		},
		"SkillEntityDAO": {
			1:  "CircleAreaEntityDAO",
			3:  "FanAreaEntityDAO",
			4:  "DonutAreaEntityDAO",
			11: "CircleAuraEntityDAO",
			20: "TargetProjectileEntityDAO",
			22: "FixedFrameTargetProjectileEntityDAO",
			38: "BattleItemEntityDAO",
			52: "BreathAreaEntityDAO",
			62: "RootMotionMoveDAO",
		},
		"AreaEntityDAO": {
			10: "CircleAreaEntityDAO",
			20: "FanAreaEntityDAO",
			30: "DonutAreaEntityDAO",
			52: "BreathAreaEntityDAO",
		},
		"AuraEntityDAO":                 {1: "CircleAuraEntityDAO"},
		"ProjectileEntityDAO":           {1: "TargetProjectileEntityDAO"},
		"FixedFrameProjectileEntityDAO": {1: "FixedFrameTargetProjectileEntityDAO"},
		"SummonEntityDAO":               {1: "BattleItemEntityDAO"},
		"RootMotionMoveBaseDAO":         {1: "RootMotionMoveDAO"},
		"SkillLogicDAO": {
			1: "NormalAttackSkillActionDAO",
			2: "TimelineSkillActionDAO",
			7: "BundledTimelineActionDAO",
		},
		"NewSkillActionDAO": {
			0: "NormalAttackSkillActionDAO",
			2: "TimelineSkillActionDAO",
			3: "BundledTimelineActionDAO",
		},
		"TimelineSkillActionBaseDAO": {
			1: "TimelineSkillActionDAO",
			2: "BundledTimelineActionDAO",
		},
	}
	if !reflect.DeepEqual(gotUnions, wantUnions) {
		t.Fatalf("parsed RegisterUnion tables mismatch:\ngot:  %#v\nwant: %#v", gotUnions, wantUnions)
	}
}

func assertFullFixtureDetails(t *testing.T, files map[string]string) {
	t.Helper()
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

	if includedSrc := files["IncludedPrivateEffectDAO.go"]; !strings.Contains(includedSrc, "Level int32 `json:\"_level\"`") {
		t.Errorf("IncludedPrivateEffectDAO.go must export _level as Level with json:\"_level\":\n%s", includedSrc)
	}
	if collSrc := files["BattleItemEffectCollection.go"]; !strings.Contains(collSrc, "type BattleItemEffectCollection []*BattleItemEffectDAO") {
		t.Errorf("BattleItemEffectCollection.go unexpected content:\n%s", collSrc)
	}
	visualSrc := files["SkillVisualDAO.go"]
	for _, want := range []string{
		"Name *string `json:\"name\"`",
		"VisualDataKey *string `json:\"VisualDataKey\"`",
		"ActionEffects []*ActionEffectDAO `json:\"ActionEffects\"`",
		"BattleItems BattleItemEffectCollection `json:\"BattleItems\"`",
		"Tags []*string `json:\"Tags\"`",
	} {
		if !strings.Contains(visualSrc, want) {
			t.Errorf("SkillVisualDAO.go missing %q:\n%s", want, visualSrc)
		}
	}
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
	if nestedSrc := files["SpawnSourceConstraint_SourceType.go"]; !strings.Contains(nestedSrc, "SpawnSourceConstraint_SourceType_Character") {
		t.Errorf("SpawnSourceConstraint_SourceType.go missing nested enum member:\n%s", nestedSrc)
	}
	if armorSrc := files["ArmorTypeCondition.go"]; !strings.Contains(armorSrc, "ArmorId int32") {
		t.Errorf("ArmorTypeCondition.go resolved wrong namespace (expected MX.Logic.Data):\n%s", armorSrc)
	}
	decodeSrc := files["decode.go"]
	for _, want := range []string{
		"func DecodeLogicEffect(data []byte) (LogicEffectDAO, error)",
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

const enumUnderlyingFixtureCS = `
using MemoryPack;
namespace MX.NetworkProtocol
{
	public enum ShopCashBlockType : long
	{
		None = 0,
		All = 1
	}

	public enum CompactByteEnum : byte
	{
		Zero = 0,
		One = 1
	}

	public enum SignedByteEnum : sbyte
	{
		Neg = -1,
		Zero = 0
	}

	public enum UnsignedShortEnum : ushort
	{
		Zero = 0,
		Max = 65535
	}

	[MemoryPackable(GenerateType.Object)]
	public class EnumHolderDAO
	{
		public ShopCashBlockType BlockType;
		public CompactByteEnum Compact;
		public SignedByteEnum Signed;
		public UnsignedShortEnum UShort;
	}
}
`

func TestMemoryPackVsLegacyGoEnumUnderlyingType(t *testing.T) {
	t.Parallel()

	inputDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(inputDir, "Enums.cs"), []byte(enumUnderlyingFixtureCS), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	logger := logrus.New()
	logger.SetLevel(logrus.ErrorLevel)

	goOut := filepath.Join(t.TempDir(), "legacygo")
	goConv := convert.New(
		inputDir,
		goOut,
		convert.WithLogger(logger),
		convert.WithModulePath("example.com/legacygo"),
		convert.WithNamespaceFilter("MX.NetworkProtocol"),
		convert.WithTargets(convert.TargetGo),
	)
	if err := goConv.Convert(t.Context()); err != nil {
		t.Fatalf("legacy go Convert() error = %v", err)
	}
	assertFileContains(t, filepath.Join(goOut, "ShopCashBlockType.go"), "type ShopCashBlockType int32")

	mpOut := filepath.Join(t.TempDir(), "mpdao")
	mpConv := convert.New(
		inputDir,
		mpOut,
		convert.WithLogger(logger),
		convert.WithModulePath("example.com/mpdao"),
		convert.WithRoots("MX.NetworkProtocol.EnumHolderDAO"),
		convert.WithTargets(convert.TargetGoMemoryPack),
	)
	if err := mpConv.Convert(t.Context()); err != nil {
		t.Fatalf("go-memorypack Convert() error = %v", err)
	}
	for filename, wantDecl := range map[string]string{
		"ShopCashBlockType.go": "type ShopCashBlockType int64",
		"CompactByteEnum.go":   "type CompactByteEnum byte",
		"SignedByteEnum.go":    "type SignedByteEnum int8",
		"UnsignedShortEnum.go": "type UnsignedShortEnum uint16",
	} {
		assertFileContains(t, filepath.Join(mpOut, filename), wantDecl)
	}
}

func assertFileContains(t *testing.T, filePath, want string) {
	t.Helper()
	data, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("read %s: %v", filePath, err)
	}
	if !strings.Contains(string(data), want) {
		t.Errorf("%s missing %q:\n%s", filePath, want, string(data))
	}
}

func TestMemoryPackIncludedPrivateFieldCollisionSafeExport(t *testing.T) {
	t.Parallel()

	csSource := `
using MemoryPack;
namespace MX.Battle
{
	[MemoryPackable(GenerateType.Object)]
	public class PrivateCollisionDAO
	{
		[MemoryPackInclude]
		private int _level;
		public int Level;
		[MemoryPackInclude]
		private int _count;
	}
}
`
	artifacts, err := runMemoryPackPipeline(t, csSource, []string{"MX.Battle.PrivateCollisionDAO"}, nil)
	if err != nil {
		t.Fatalf("runMemoryPackPipeline() error = %v", err)
	}
	src := artifactsByPath(artifacts)["PrivateCollisionDAO.go"]
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "PrivateCollisionDAO.go", src, parser.AllErrors); err != nil {
		t.Fatalf("invalid Go syntax:\n%s\nerr: %v", src, err)
	}
	for _, want := range []string{
		"Level2 int32 `json:\"_level\"`",
		"Level int32 `json:\"Level\"`",
		"Count int32 `json:\"_count\"`",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("PrivateCollisionDAO.go missing %q:\n%s", want, src)
		}
	}
	if strings.Index(src, `json:"_level"`) >= strings.Index(src, `json:"Level"`) {
		t.Errorf("PrivateCollisionDAO.go lost declaration order between _level and Level:\n%s", src)
	}
}

type memoryPackFailHardCase struct {
	name    string
	source  string
	roots   []string
	wantErr string
}

var memoryPackFailHardCases = []memoryPackFailHardCase{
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
		name: "unsupported custom formatter attribute subclass without Formatter in name",
		source: `
using MemoryPack;
namespace MX.Battle {
	public sealed class PackedIdFormatter : MemoryPackFormatter<int> {}
	public sealed class PackedIdAttribute : MemoryPackCustomFormatterAttribute<PackedIdFormatter, int> {}

	[MemoryPackable(GenerateType.Object)]
	public class PackedDAO {
		[PackedId]
		public int Id;
	}
}`,
		roots:   []string{"MX.Battle.PackedDAO"},
		wantErr: `unsupported MemoryPack custom formatter attribute "PackedId"`,
	},
	{
		name: "unresolved generic base class",
		source: `
using MemoryPack;
namespace MX.Battle {
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO : MissingBase<int> {
		public int Amount;
	}
}`,
		roots:   []string{"MX.Battle.RootDAO"},
		wantErr: `unresolved generic base type "MissingBase<int>"`,
	},
	{
		name: "unsupported generic base class",
		source: `
using MemoryPack;
namespace MX.Battle {
	[MemoryPackable(GenerateType.Object)]
	public class BaseDAO<T> {
		public T Payload;
	}
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO : BaseDAO<int> {
		public int Amount;
	}
}`,
		roots:   []string{"MX.Battle.RootDAO"},
		wantErr: `unsupported generic base class "BaseDAO<int>"`,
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
	{
		name: "zero-field unmanaged struct rejected",
		source: `
namespace MX.Stage {
	[MemoryPackable(GenerateType.Object)]
	public struct EmptyUnmanaged {
		public static readonly EmptyUnmanaged Default;
		public bool IsValid { get; }
	}
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public EmptyUnmanaged Empty;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "zero-field unmanaged struct",
	},
	{
		name: "unmanaged struct with nullable field shorthand rejected",
		source: `
namespace MX.Stage {
	[MemoryPackable(GenerateType.Object)]
	public struct NullableFieldStruct {
		public int Id;
		private int? Optional;
	}
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public NullableFieldStruct Item;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "unsupported nullable field",
	},
	{
		name: "unmanaged struct with Nullable<T> field rejected",
		source: `
using System;
namespace MX.Stage {
	[MemoryPackable(GenerateType.Object)]
	public struct GenericNullableStruct {
		public int Id;
		[MemoryPackIgnore]
		public Nullable<long> Optional;
	}
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public GenericNullableStruct Item;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "unsupported nullable field",
	},
	{
		name: "opaque type as collection element then bare field rejected",
		source: `
using System.Collections.Generic;
namespace MX.Stage {
	public abstract class Shape { public int X; }
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public List<Shape> Shapes;
		public Shape Direct;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "has no [MemoryPackUnion] attributes",
	},
	{
		name: "opaque type as bare field then collection element rejected",
		source: `
using System.Collections.Generic;
namespace MX.Stage {
	public abstract class Shape { public int X; }
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public Shape Direct;
		public List<Shape> Shapes;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "has no [MemoryPackUnion] attributes",
	},
	{
		name: "opaque type as Nullable<Opaque> rejected",
		source: `
using System;
namespace MX.Stage {
	public abstract class Shape { public int X; }
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public Nullable<Shape> Maybe;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "has no [MemoryPackUnion] attributes",
	},
	{
		name: "opaque type as Opaque? rejected",
		source: `
namespace MX.Stage {
	public abstract class Shape { public int X; }
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public Shape? Maybe;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "has no [MemoryPackUnion] attributes",
	},
	{
		name: "opaque type as collection element then base class rejected",
		source: `
using System.Collections.Generic;
namespace MX.Stage {
	public abstract class Shape { public int X; }
	[MemoryPackable(GenerateType.Object)]
	public class CircleShape : Shape { public float Radius; }
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public List<Shape> Shapes;
		public CircleShape Circle;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "has no [MemoryPackUnion] attributes",
	},
	{
		name: "opaque type as base class then collection element rejected",
		source: `
using System.Collections.Generic;
namespace MX.Stage {
	public abstract class Shape { public int X; }
	[MemoryPackable(GenerateType.Object)]
	public class CircleShape : Shape { public float Radius; }
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public CircleShape Circle;
		public List<Shape> Shapes;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "has no [MemoryPackUnion] attributes",
	},
	{
		name: "MemoryPackable abstract class without union in collection rejected",
		source: `
using System.Collections.Generic;
namespace MX.Stage {
	[MemoryPackable(GenerateType.Object)]
	public abstract class PackableShape { public int X; }
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public List<PackableShape> Shapes;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "has no [MemoryPackUnion] attributes",
	},
	{
		name: "non-union abstract explicit root rejected",
		source: `
namespace MX.Stage {
	public abstract class Shape { public int X; }
}`,
		roots:   []string{"MX.Stage.Shape"},
		wantErr: "without [MemoryPackUnion] attributes",
	},
	{
		name: "non-union interface explicit root rejected",
		source: `
namespace MX.Stage {
	public interface IShape { int X { get; } }
}`,
		roots:   []string{"MX.Stage.IShape"},
		wantErr: "without [MemoryPackUnion] attributes",
	},
	{
		name: "opaque marker short-name collision with selected declaration rejected",
		source: `
using System.Collections.Generic;
namespace MX.Alpha {
	public abstract class Shape {}
}
namespace MX.Beta {
	[MemoryPackable(GenerateType.Object)]
	public class Shape { public int Id; }
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public Shape Concrete;
		public List<MX.Alpha.Shape> Opaques;
	}
}`,
		roots:   []string{"MX.Beta.RootDAO"},
		wantErr: `duplicate Go type name "Shape"`,
	},
	{
		name: "opaque marker short-name collision with another opaque marker rejected",
		source: `
using System.Collections.Generic;
namespace MX.Alpha {
	public abstract class Shape {}
}
namespace MX.Beta {
	public interface Shape {}
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public List<MX.Alpha.Shape> First;
		public List<MX.Beta.Shape> Second;
	}
}`,
		roots:   []string{"MX.Beta.RootDAO"},
		wantErr: `duplicate Go type name "Shape"`,
	},
	{
		name: "unionless MemoryPackable abstract Collection subclass rejected",
		source: `
using System.Collections.ObjectModel;
namespace MX.Stage {
	[MemoryPackable(GenerateType.Object)]
	public abstract class AbstractBag : Collection<int> {}
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public AbstractBag Items;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "has no [MemoryPackUnion] attributes",
	},
	{
		name: "unionless GenerateType.Collection abstract KeyedCollection rejected",
		source: `
using System.Collections.ObjectModel;
namespace MX.Stage {
	[MemoryPackable(GenerateType.Collection)]
	public abstract class AbstractKeyedBag : KeyedCollection<string, int> {}
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public AbstractKeyedBag Items;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "has no [MemoryPackUnion] attributes",
	},
	{
		name: "opaque marker colliding with split union Base struct rejected",
		source: `
using System.Collections.Generic;
namespace MX.Stage {
	[MemoryPackable(GenerateType.Object)]
	[MemoryPackUnion(0, typeof(SubShape))]
	public abstract class Shape { public int Id; }
	[MemoryPackable(GenerateType.Object)]
	public class SubShape : Shape { public int Extra; }
	public abstract class ShapeBase {}
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public Shape Item;
		public List<ShapeBase> Markers;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: `duplicate Go type name "ShapeBase"`,
	},
	{
		name: "opaque marker colliding with unity_types.go Color rejected",
		source: `
using System.Collections.Generic;
namespace MX.Stage {
	public abstract class Color {}
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public List<MX.Stage.Color> Palette;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: `duplicate Go type name "Color"`,
	},
	{
		name: "opaque marker colliding with Decode root function rejected",
		source: `
using System.Collections.Generic;
namespace MX.Stage {
	public abstract class DecodeRecord {}
	[MemoryPackable(GenerateType.Object)]
	public class RecordDAO {
		public List<DecodeRecord> Markers;
	}
}`,
		roots:   []string{"MX.Stage.RecordDAO"},
		wantErr: `duplicate Go type name "DecodeRecord"`,
	},
	{
		name: "abstract type with MemoryPackCustomFormatter in List fails as unsupported formatter",
		source: `
using System.Collections.Generic;
namespace MX.Stage {
	[MemoryPackCustomFormatter(typeof(CustomFmt))]
	public abstract class FormattedShape {}
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public List<FormattedShape> Shapes;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "unsupported MemoryPack custom formatter",
	},
	{
		name: "interface with custom MemoryPackCustomFormatterAttribute subclass in List fails",
		source: `
using System.Collections.Generic;
using MemoryPack;
namespace MX.Stage {
	public sealed class ShapeFormatter : MemoryPackFormatter<IShape> {}
	public sealed class PackedShapeAttribute : MemoryPackCustomFormatterAttribute<ShapeFormatter, IShape> {}
	[PackedShape]
	public interface IShape {}
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public List<IShape> Shapes;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: `unsupported MemoryPack custom formatter attribute "PackedShape"`,
	},
	{
		name: "abstract Collection subclass with whitespace in List rejected",
		source: `
using System.Collections.Generic;
using System.Collections.ObjectModel;
namespace MX.Stage {
	public abstract class WhitespaceBag : Collection <int> {}
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public List<WhitespaceBag> Bags;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "has no [MemoryPackUnion] attributes",
	},
	{
		name: "abstract qualified System.Collections.ObjectModel.Collection subclass in List rejected",
		source: `
using System.Collections.Generic;
namespace MX.Stage {
	public abstract class QualifiedBag : System.Collections.ObjectModel.Collection<int> {}
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public List<QualifiedBag> Bags;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "unresolved generic base type",
	},
	{
		name: "indirect abstract Collection subclass in List rejected",
		source: `
using System.Collections.Generic;
using System.Collections.ObjectModel;
namespace MX.Stage {
	public abstract class MidBag : Collection<int> {}
	public abstract class LeafBag : MidBag {}
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public List<LeafBag> Bags;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "has no [MemoryPackUnion] attributes",
	},
	{
		name: "unionless interface as List element then implemented by Child rejected",
		source: `
using System.Collections.Generic;
namespace MX.Stage {
	public interface IShape { int Kind { get; } }
	[MemoryPackable(GenerateType.Object)]
	public class Child : IShape { public int Kind; }
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public List<IShape> Shapes;
		public Child Concrete;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "has no [MemoryPackUnion] attributes",
	},
	{
		name: "unionless interface implemented by Child then List element rejected",
		source: `
using System.Collections.Generic;
namespace MX.Stage {
	public interface IShape { int Kind { get; } }
	[MemoryPackable(GenerateType.Object)]
	public class Child : IShape { public int Kind; }
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public Child Concrete;
		public List<IShape> Shapes;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "has no [MemoryPackUnion] attributes",
	},
	{
		name: "transitive unionless interface implemented by Child and used in List rejected",
		source: `
using System.Collections.Generic;
namespace MX.Stage {
	public interface IBaseShape {}
	public interface ISubShape : IBaseShape {}
	[MemoryPackable(GenerateType.Object)]
	public class Child : ISubShape { public int X; }
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public Child Concrete;
		public List<IBaseShape> Shapes;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "has no [MemoryPackUnion] attributes",
	},
	{
		name: "opaque marker case-insensitive filename collision with declaration rejected",
		source: `
using System.Collections.Generic;
namespace MX.Stage {
	public abstract class Shape {}
	[MemoryPackable(GenerateType.Object)]
	public class SHAPE { public int Id; }
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public SHAPE Concrete;
		public List<Shape> Markers;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "case-insensitive Go filename collision",
	},
	{
		name: "opaque marker case-insensitive filename collision with decode.go rejected",
		source: `
using System.Collections.Generic;
namespace MX.Stage {
	public abstract class Decode {}
	[MemoryPackable(GenerateType.Object)]
	public class RootDAO {
		public List<Decode> Markers;
	}
}`,
		roots:   []string{"MX.Stage.RootDAO"},
		wantErr: "case-insensitive Go filename collision",
	},
	{
		name: "nested interface base short spelling mixed with List<Outer.IBase> rejected",
		source: `
using System.Collections.Generic;
namespace Check {
	public interface IBase {}
	public class Outer {
		public interface IBase {}
		public interface ISub : IBase {}
	}
	[MemoryPackable(GenerateType.Object)]
	public class Child : Outer.ISub { public int Id; }
	[MemoryPackable(GenerateType.Object)]
	public class RecordDAO {
		public Child Selected;
		public List<Outer.IBase> Items;
	}
}`,
		roots:   []string{"Check.RecordDAO"},
		wantErr: "Check.Outer_IBase has no [MemoryPackUnion] attributes (used as base of Check.Child)",
	},
	{
		name: "nested interface base qualified spelling mixed with List<Outer.IBase> rejected",
		source: `
using System.Collections.Generic;
namespace Check {
	public interface IBase {}
	public class Outer {
		public interface IBase {}
		public interface ISub : Outer.IBase {}
	}
	[MemoryPackable(GenerateType.Object)]
	public class Child : Outer.ISub { public int Id; }
	[MemoryPackable(GenerateType.Object)]
	public class RecordDAO {
		public Child Selected;
		public List<Outer.IBase> Items;
	}
}`,
		roots:   []string{"Check.RecordDAO"},
		wantErr: "Check.Outer_IBase has no [MemoryPackUnion] attributes (used as base of Check.Child)",
	},
	{
		name: "nested abstract subclass of enclosing Collection bag in List rejected",
		source: `
using System.Collections.Generic;
using System.Collections.ObjectModel;
namespace Check {
	public abstract class Bag {}
	public class Outer {
		public abstract class Bag : Collection<int> {}
		public abstract class Shape : Bag {}
	}
	[MemoryPackable(GenerateType.Object)]
	public class RecordDAO {
		public List<Outer.Shape> Items;
	}
}`,
		roots:   []string{"Check.RecordDAO"},
		wantErr: "has no [MemoryPackUnion] attributes",
	},
	{
		name: "abstract subclass of generic Bag<int> extending Collection<T> in List rejected",
		source: `
using System.Collections.Generic;
using System.Collections.ObjectModel;
namespace Check {
	public abstract class Bag<T> : Collection<T> {}
	public abstract class Shape : Bag<int> {}
	[MemoryPackable(GenerateType.Object)]
	public class RecordDAO {
		public List<Shape> Items;
	}
}`,
		roots:   []string{"Check.RecordDAO"},
		wantErr: "unsupported generic base class",
	},
}

func TestMemoryPackFailHardErrors(t *testing.T) {
	t.Parallel()

	for _, tt := range memoryPackFailHardCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := runMemoryPackPipeline(t, tt.source, tt.roots, nil)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want substring %q", err, tt.wantErr)
			}
		})
	}
}

func TestMemoryPackNestedScopeBaseAndNonGenericCollectionBaseAccepted(t *testing.T) {
	t.Parallel()

	for _, baseSpelling := range []string{"IBase", "Outer.IBase"} {
		t.Run("nested_base_"+baseSpelling+"_leaves_top_level_IBase_opaque", func(t *testing.T) {
			t.Parallel()
			source := fmt.Sprintf(`
using System.Collections.Generic;
using MemoryPack;
namespace Check {
	public interface IBase {}
	public class Outer {
		public interface IBase {}
		public interface ISub : %s {}
	}
	[MemoryPackable(GenerateType.Object)]
	public class Child : Outer.ISub { public int Id; }
	[MemoryPackable(GenerateType.Object)]
	public class RecordDAO {
		public Child Selected;
		public List<IBase> Items;
	}
}`, baseSpelling)
			artifacts, err := runMemoryPackPipeline(t, source, []string{"Check.RecordDAO"}, nil)
			if err != nil {
				t.Fatalf("runMemoryPackPipeline() unexpected error = %v", err)
			}
			files := artifactsByPath(artifacts)
			if src, ok := files["IBase.go"]; !ok || !strings.Contains(src, "type IBase interface {\n\tisIBase()\n}") {
				t.Fatalf("expected top-level IBase marker interface, got ok=%v:\n%s", ok, src)
			}
		})
	}

	for _, baseSpelling := range []string{"Check.Collection", "Collection"} {
		t.Run("non_generic_base_"+baseSpelling+"_embedded", func(t *testing.T) {
			t.Parallel()
			source := fmt.Sprintf(`
using MemoryPack;
namespace Check {
	public abstract class Collection { public int Id; }
	[MemoryPackable(GenerateType.Object)]
	public class Child : %s { public int Extra; }
}`, baseSpelling)
			artifacts, err := runMemoryPackPipeline(t, source, []string{"Check.Child"}, nil)
			if err != nil {
				t.Fatalf("runMemoryPackPipeline() unexpected error = %v", err)
			}
			files := artifactsByPath(artifacts)
			colSrc, ok := files["Collection.go"]
			if !ok || !strings.Contains(colSrc, "type Collection struct") || !strings.Contains(colSrc, "Id int32") {
				t.Fatalf("expected embeddable Collection.go struct, got ok=%v:\n%s", ok, colSrc)
			}
			childSrc, ok := files["Child.go"]
			if !ok || !strings.Contains(childSrc, "\tCollection\n") || !strings.Contains(childSrc, "Extra int32") {
				t.Fatalf("expected Child.go embedding Collection, got ok=%v:\n%s", ok, childSrc)
			}
		})
	}
}

func TestMemoryPackEndToEndConverterWithRoots(t *testing.T) {
	t.Parallel()

	inputDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(inputDir, "Fixture.cs"), []byte(readTestdataFile(t, "full_fixture.cs")), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	outDir := filepath.Join(t.TempDir(), "battledao")
	logger := logrus.New()
	logger.SetLevel(logrus.ErrorLevel)

	conv := convert.New(
		inputDir,
		outDir,
		convert.WithLogger(logger),
		convert.WithModulePath("example.com/battledao"),
		convert.WithTargets(convert.TargetGoMemoryPack),
		convert.WithRoots(
			"MX.GameData.DAO.Battle.LogicEffectDAO",
			"MX.GameData.DAO.Battle.SkillLogicDAO",
			"MX.AppData.DAO.Battle.SkillVisualDAO",
		),
		convert.WithNamespaceMappings(map[string]string{
			"FlatData": "example.com/flatdata",
		}),
	)
	if err := conv.Convert(t.Context()); err != nil {
		t.Fatalf("Convert() error = %v", err)
	}
	for _, expected := range []string{
		"unity_types.go",
		"unions.go",
		"decode.go",
		"LogicEffectDAO.go",
		"SkillLogicDAO.go",
		"SkillVisualDAO.go",
		"AutoUseRuleDAO.go",
		"ActionEffectDAO.go",
		"BattleItemEffectCollection.go",
		"DonutAreaEntityDAO.go",
		"FanAreaEntityDAO.go",
		"IncludedPrivateEffectDAO.go",
	} {
		if _, err := os.Stat(filepath.Join(outDir, expected)); err != nil {
			t.Errorf("expected generated file %s: %v", expected, err)
		}
	}
}

const nestedFormatterHelpersFixtureCS = `
using System;
using System.Runtime.CompilerServices;
using MemoryPack;
using MemoryPack.Internal;

namespace MX.AppData.DAO.Battle
{
	[MemoryPackable(GenerateType.Object)]
	public class ParticleEffectDAO : IMemoryPackable<MX.AppData.DAO.Battle.ParticleEffectDAO>
	{
		public string PrefabPath;
		public float Duration;

		[MemoryPack.Internal.Preserve]
		private sealed class ParticleEffectDAOFormatter : MemoryPackFormatter<ParticleEffectDAO>
		{
			public ParticleEffectDAOFormatter() {}
		}

		[CompilerGenerated]
		private sealed class __c
		{
			public static readonly __c __9;
		}
	}
}
`

func TestMemoryPackNamespaceAndRootsExcludeNestedFormatterHelpers(t *testing.T) {
	t.Parallel()

	inputDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(inputDir, "ParticleEffectDAO.cs"), []byte(nestedFormatterHelpersFixtureCS), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	logger := logrus.New()
	logger.SetLevel(logrus.ErrorLevel)

	t.Run("namespace selection", func(t *testing.T) {
		t.Parallel()
		outDir := filepath.Join(t.TempDir(), "dao")
		conv := convert.New(
			inputDir, outDir,
			convert.WithLogger(logger),
			convert.WithModulePath("example.com/dao"),
			convert.WithNamespaceFilter("MX.AppData.DAO.Battle"),
			convert.WithTargets(convert.TargetGoMemoryPack),
		)
		if err := conv.Convert(t.Context()); err != nil {
			t.Fatalf("Convert(--namespace) error = %v", err)
		}
		if _, err := os.Stat(filepath.Join(outDir, "ParticleEffectDAO.go")); err != nil {
			t.Fatalf("expected ParticleEffectDAO.go: %v", err)
		}
		for _, unwanted := range []string{"ParticleEffectDAO_ParticleEffectDAOFormatter.go", "ParticleEffectDAO___c.go"} {
			if _, err := os.Stat(filepath.Join(outDir, unwanted)); !os.IsNotExist(err) {
				t.Errorf("unexpected helper artifact %s generated under --namespace", unwanted)
			}
		}
	})

	t.Run("roots selection", func(t *testing.T) {
		t.Parallel()
		outDir := filepath.Join(t.TempDir(), "dao")
		conv := convert.New(
			inputDir, outDir,
			convert.WithLogger(logger),
			convert.WithModulePath("example.com/dao"),
			convert.WithRoots("MX.AppData.DAO.Battle.ParticleEffectDAO"),
			convert.WithTargets(convert.TargetGoMemoryPack),
		)
		if err := conv.Convert(t.Context()); err != nil {
			t.Fatalf("Convert(--roots) error = %v", err)
		}
		if _, err := os.Stat(filepath.Join(outDir, "ParticleEffectDAO.go")); err != nil {
			t.Fatalf("expected ParticleEffectDAO.go: %v", err)
		}
		if _, err := os.Stat(filepath.Join(outDir, "decode.go")); err != nil {
			t.Fatalf("expected decode.go: %v", err)
		}
		if _, err := os.Stat(filepath.Join(outDir, "ParticleEffectDAO_ParticleEffectDAOFormatter.go")); !os.IsNotExist(err) {
			t.Error("unexpected formatter artifact generated under --roots")
		}
	})
}

// resolveMemoryPackV2Dir locates github.com/arisu-archive/memorypack-go/v2 from
// MEMORYPACK_V2_DIR (failing if invalid) or via `go list -m -f '{{.Dir}}'`
// against the pinned test dependency in go.mod (never skipping).
func resolveMemoryPackV2Dir(t *testing.T) string {
	t.Helper()
	if envDir := strings.TrimSpace(os.Getenv("MEMORYPACK_V2_DIR")); envDir != "" {
		if _, err := os.Stat(filepath.Join(envDir, "go.mod")); err != nil {
			t.Fatalf("MEMORYPACK_V2_DIR=%q is invalid (missing go.mod): %v", envDir, err)
		}
		return envDir
	}

	cmd := exec.CommandContext(t.Context(), "go", "list", "-m", "-f", "{{.Dir}}", "github.com/arisu-archive/memorypack-go/v2")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("resolve memorypack-go/v2 module dir via go list -m: %v\n%s", err, string(out))
	}
	dir := strings.TrimSpace(string(out))
	if dir == "" {
		t.Fatal("go list -m returned empty directory for github.com/arisu-archive/memorypack-go/v2")
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		t.Fatalf("resolved memorypack-go/v2 dir %q missing go.mod: %v", dir, err)
	}
	return dir
}

// TestMemoryPackRuntimeFixedBytes compiles the generated Go package against
// memorypack-go/v2 and executes fixed hand-crafted wire-byte tests verifying
// exact field ordering, unmanaged wire sizes, swapped equal-width field
// detection, divergent intermediate union tags, [MemoryPackInclude] private
// fields, KeyedCollection, *string null vs "", numeric enum JSON, derived union
// $type JSON, opaque collections, and trailing-byte / unknown-tag / NaN / ±Inf guards.
const flatdataStubSrc = `package flatdata

type StatType int32

const (
	StatTypeNone        StatType = 0
	StatTypeAttackPower StatType = 1
)

type CompactCode byte

const (
	CompactCodeZero CompactCode = 0
	CompactCodeOne  CompactCode = 1
)
`

type generatedModuleTest struct {
	modRoot    string
	pkgDir     string
	modName    string
	mempackDir string
	testFile   string
	testSrc    string
}

func TestMemoryPackRuntimeFixedBytes(t *testing.T) {
	t.Parallel()

	mempackDir := resolveMemoryPackV2Dir(t)
	modRoot := t.TempDir()
	daoDir := filepath.Join(modRoot, "battledao")
	flatdataDir := filepath.Join(modRoot, "flatdata")
	if err := os.MkdirAll(flatdataDir, 0o750); err != nil {
		t.Fatalf("mkdir flatdata: %v", err)
	}
	if err := os.WriteFile(filepath.Join(flatdataDir, "enums.go"), []byte(flatdataStubSrc), 0o600); err != nil {
		t.Fatalf("write flatdata stub: %v", err)
	}

	inputDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(inputDir, "Fixture.cs"), []byte(readTestdataFile(t, "full_fixture.cs")), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(inputDir, "StageFixture.cs"), []byte(readTestdataFile(t, "stage_fixture.cs")), 0o600); err != nil {
		t.Fatalf("write stage fixture: %v", err)
	}
	logger := logrus.New()
	logger.SetLevel(logrus.ErrorLevel)
	conv := convert.New(
		inputDir, daoDir,
		convert.WithLogger(logger),
		convert.WithModulePath("example.com/runtimetest"),
		convert.WithTargets(convert.TargetGoMemoryPack),
		convert.WithRoots(
			"MX.GameData.DAO.Battle.LogicEffectDAO",
			"MX.GameData.DAO.Battle.SkillLogicDAO",
			"MX.AppData.DAO.Battle.SkillVisualDAO",
			"MX.Logic.Battles.StageSaveFixture",
		),
		convert.WithNamespaceMappings(map[string]string{"FlatData": "example.com/runtimetest/flatdata"}),
	)
	if err := conv.Convert(t.Context()); err != nil {
		t.Fatalf("Convert() error = %v", err)
	}

	assertStageArtifacts(t, daoDir)
	runGeneratedMemoryPackModuleTests(t, generatedModuleTest{
		modRoot:    modRoot,
		pkgDir:     daoDir,
		modName:    "example.com/runtimetest",
		mempackDir: mempackDir,
		testFile:   "fixed_bytes_runtime_test.go",
		testSrc:    fixedBytesRuntimeTestSrc,
	})
}

func runGeneratedMemoryPackModuleTests(t *testing.T, cfg generatedModuleTest) {
	t.Helper()
	goMod := fmt.Sprintf("module %s\n\ngo 1.24.3\n\nrequire github.com/arisu-archive/memorypack-go/v2 v2.1.0\n\nreplace github.com/arisu-archive/memorypack-go/v2 => %s\n", cfg.modName, cfg.mempackDir)
	if err := os.WriteFile(filepath.Join(cfg.modRoot, "go.mod"), []byte(goMod), 0o600); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cfg.pkgDir, cfg.testFile), []byte(cfg.testSrc), 0o600); err != nil {
		t.Fatalf("write runtime test: %v", err)
	}
	cmd := exec.CommandContext(t.Context(), "go", "test", "-v", "-race", "./"+filepath.Base(cfg.pkgDir))
	cmd.Dir = cfg.modRoot
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOPROXY=off")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("generated package runtime test failed: %v\n%s", err, string(output))
	}
}

func assertStageArtifacts(t *testing.T, daoDir string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(daoDir, "PrivateTag.go")); err != nil {
		t.Fatalf("expected PrivateTag.go for private unmanaged struct field: %v", err)
	}
	if _, err := os.Stat(filepath.Join(daoDir, "ParentScopeTag.go")); err != nil {
		t.Fatalf("expected ParentScopeTag.go from enclosing namespace: %v", err)
	}
	if _, err := os.Stat(filepath.Join(daoDir, "ComputedOnlyKind.go")); !os.IsNotExist(err) {
		t.Fatal("ComputedOnlyKind.go must not be generated for computed-only getter on unmanaged struct")
	}
	if _, err := os.Stat(filepath.Join(daoDir, "IPureImplementedContract.go")); !os.IsNotExist(err) {
		t.Fatal("IPureImplementedContract.go must not be generated when only implemented by a concrete class")
	}
	for _, marker := range []struct {
		file string
		want string
	}{
		{"OpaqueShape.go", "type OpaqueShape interface {\n\tisOpaqueShape()\n}"},
		{"OpaqueContract.go", "type OpaqueContract interface {\n\tisOpaqueContract()\n}"},
	} {
		data, err := os.ReadFile(filepath.Join(daoDir, marker.file))
		if err != nil {
			t.Fatalf("expected opaque marker %s: %v", marker.file, err)
		}
		if !strings.Contains(string(data), marker.want) {
			t.Fatalf("%s missing %q:\n%s", marker.file, marker.want, string(data))
		}
	}
	baseData, err := os.ReadFile(filepath.Join(daoDir, "PlainAbstractEntity.go"))
	if err != nil {
		t.Fatalf("expected PlainAbstractEntity.go: %v", err)
	}
	if !strings.Contains(string(baseData), "type PlainAbstractEntity struct") {
		t.Fatalf("PlainAbstractEntity.go must remain an embeddable struct:\n%s", string(baseData))
	}
}

const fixedBytesRuntimeTestSrc = `package battledao

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"

	"example.com/runtimetest/flatdata"
	memorypack "github.com/arisu-archive/memorypack-go/v2"
)

type wireBuilder struct{ b []byte }

func (w *wireBuilder) u8(v byte)      { w.b = append(w.b, v) }
func (w *wireBuilder) boolVal(v bool) { if v { w.u8(1) } else { w.u8(0) } }
func (w *wireBuilder) i16(v int16)    { w.b = binary.LittleEndian.AppendUint16(w.b, uint16(v)) }
func (w *wireBuilder) i32(v int32)    { w.b = binary.LittleEndian.AppendUint32(w.b, uint32(v)) }
func (w *wireBuilder) i64(v int64)    { w.b = binary.LittleEndian.AppendUint64(w.b, uint64(v)) }
func (w *wireBuilder) f32(v float32)  { w.b = binary.LittleEndian.AppendUint32(w.b, math.Float32bits(v)) }
func (w *wireBuilder) zeros(n int)    { w.b = append(w.b, make([]byte, n)...) }
func (w *wireBuilder) nullHeader()    { w.i32(-1) }
func (w *wireBuilder) emptyStr()      { w.i32(0) }
func (w *wireBuilder) nullObj()       { w.u8(255) }
func (w *wireBuilder) utf8Str(s string) {
	w.i32(^int32(len(s)))
	w.i32(int32(len(s)))
	w.b = append(w.b, []byte(s)...)
}

func TestFixedWireUnmanagedAndSwappedEqualWidthFails(t *testing.T) {
	var wb wireBuilder
	wb.i32(6) // TargetSideId_Ally
	wb.i32(3) // TargetingType_Nearest
	wb.i32(5) // TargetEntityType_Student
	wb.i32(7) // MaxTargetCount
	if len(wb.b) != 16 {
		t.Fatalf("wire length = %d, want 16", len(wb.b))
	}

	var decoded EssentialCandidateRule
	if err := memorypack.Deserialize(wb.b, &decoded); err != nil {
		t.Fatalf("Deserialize(EssentialCandidateRule) error = %v", err)
	}
	want := EssentialCandidateRule{
		TargetSide:      TargetSideId_Ally,
		TargetingType:   TargetingType_Nearest,
		ApplyEntityType: TargetEntityType_Student,
		MaxTargetCount:  7,
	}
	if decoded != want {
		t.Fatalf("decoded = %+v, want %+v", decoded, want)
	}

	var swappedWire wireBuilder
	swappedWire.i32(7)
	swappedWire.i32(3)
	swappedWire.i32(5)
	swappedWire.i32(6)
	var swapped EssentialCandidateRule
	if err := memorypack.Deserialize(swappedWire.b, &swapped); err != nil {
		t.Fatalf("Deserialize(swapped) error = %v", err)
	}
	if swapped == want {
		t.Fatalf("swapping first and last equal-width slots unexpectedly matched want: %+v", swapped)
	}
	if swapped.TargetSide != TargetSideId(7) || swapped.MaxTargetCount != 6 {
		t.Fatalf("unexpected swapped field values: %+v", swapped)
	}
}

func TestFixedWireDecodeLogicEffectAndPrivateInclude(t *testing.T) {
	var wb wireBuilder
	wb.u8(1)
	wb.u8(4)
	wb.i32(12)
	wb.utf8Str("grp_a")
	wb.i32(77)
	wb.i32(99)

	decoded, err := DecodeLogicEffect(wb.b)
	if err != nil {
		t.Fatalf("DecodeLogicEffect() error = %v", err)
	}
	eff, ok := decoded.(*IncludedPrivateEffectDAO)
	if !ok {
		t.Fatalf("DecodeLogicEffect() type = %T, want *IncludedPrivateEffectDAO", decoded)
	}
	if eff.LogicEffectDAOBase.Level != 12 || eff.GroupId == nil || *eff.GroupId != "grp_a" || eff.Level != 77 || eff.Count != 99 {
		t.Fatalf("decoded IncludedPrivateEffectDAO = %+v", eff)
	}

	rawJSON, err := json.Marshal(decoded)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	var obj map[string]any
	if err := json.Unmarshal(rawJSON, &obj); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	if obj["$type"] != "IncludedPrivateEffectDAO" || obj["Level"] != float64(12) || obj["_level"] != float64(77) || obj["Count"] != float64(99) || obj["GroupId"] != "grp_a" {
		t.Fatalf("unexpected JSON: %s", string(rawJSON))
	}

	if _, err := DecodeLogicEffect(append(append([]byte(nil), wb.b...), 0x00)); err == nil || !strings.Contains(err.Error(), "trailing") {
		t.Fatalf("DecodeLogicEffect(trailing) err = %v, want trailing error", err)
	}
	if _, err := DecodeLogicEffect([]byte{240}); err == nil {
		t.Fatalf("DecodeLogicEffect(unknown tag) succeeded, want error")
	}
}

func buildFixedSkillLogicWire(offsetX, worldX, fanAngle float32) []byte {
	var wb wireBuilder
	wb.u8(1)
	wb.u8(19)
	wb.utf8Str("atk_name")
	wb.utf8Str("atk_key")
	wb.i32(650)

	wb.u8(30)
	wb.u8(6)
	wb.utf8Str("donut_from_area")
	wb.i32(101)
	wb.boolVal(true)
	wb.f32(5.5)
	wb.f32(fanAngle)
	wb.f32(1.25)

	wb.u8(1)
	wb.u8(4)
	wb.utf8Str("circle_aura")
	wb.i32(202)
	wb.i32(60)
	wb.i32(300)

	wb.nullObj()
	wb.nullObj()
	wb.nullObj()
	wb.nullObj()

	wb.u8(4)
	wb.u8(6)
	wb.utf8Str("donut_from_entity")
	wb.i32(303)
	wb.boolVal(false)
	wb.f32(8.0)
	wb.f32(90.0)
	wb.f32(2.0)

	wb.i32(6)
	wb.i32(3)
	wb.i32(5)
	wb.i32(7)

	wb.i32(1)
	wb.i32(4)
	wb.i32(2)
	wb.f32(offsetX)
	wb.f32(2.5)

	wb.u8(4)
	wb.f32(worldX)
	wb.f32(2.0)
	wb.f32(3.0)
	wb.utf8Str("bip_root")
	wb.i32(int32(flatdata.StatTypeAttackPower))
	wb.u8(byte(flatdata.CompactCodeOne))

	wb.u8(2)
	wb.i32(11)
	wb.i32(22)

	wb.u8(1)
	wb.i32(1)
	wb.i32(int32(SpawnSourceConstraint_SourceType_Character))

	wb.u8(1)
	wb.i32(88)

	wb.u8(4)
	wb.i32(3)
	wb.utf8Str("hp<50")
	wb.i32(2)
	wb.i32(10)
	wb.i32(20)
	wb.boolVal(true)

	wb.i32(120)
	wb.i32(5)
	return wb.b
}

func TestFixedWireDecodeSkillLogicInheritanceUnionsJSONAndFloatGuards(t *testing.T) {
	wire := buildFixedSkillLogicWire(1.5, 1.0, 45.0)
	decoded, err := DecodeSkillLogic(wire)
	if err != nil {
		t.Fatalf("DecodeSkillLogic() error = %v", err)
	}
	act, ok := decoded.(*NormalAttackSkillActionDAO)
	if !ok {
		t.Fatalf("DecodeSkillLogic() type = %T, want *NormalAttackSkillActionDAO", decoded)
	}
	if act.Name == nil || *act.Name != "atk_name" || act.Range != 650 || act.Duration != 120 || act.ShotCount != 5 {
		t.Fatalf("3-level inherited/get-only fields mismatch: %+v", act)
	}
	if !act.AutoUseRule.IsValid || act.AutoUseRule.TryCount != 3 || !reflect.DeepEqual(act.AutoUseRule.Counts, []int32{10, 20}) {
		t.Fatalf("global-namespace AutoUseRuleDAO mismatch: %+v", act.AutoUseRule)
	}
	if act.Essential != (EssentialCandidateRule{TargetSide: TargetSideId_Ally, TargetingType: TargetingType_Nearest, ApplyEntityType: TargetEntityType_Student, MaxTargetCount: 7}) {
		t.Fatalf("unmanaged Essential mismatch: %+v", act.Essential)
	}
	if act.Constraint.Offset != (Vector2{X: 1.5, Y: 2.5}) || act.Pos.Code != flatdata.CompactCodeOne || act.ArmorCondition == nil || act.ArmorCondition.ArmorId != 88 {
		t.Fatalf("nested structs mismatch: %+v", act)
	}
	areaDonut, ok := act.Area.(*DonutAreaEntityDAO)
	if !ok || areaDonut.EntityId != 101 || areaDonut.FanAngle != 45.0 || areaDonut.InnerRadius != 1.25 {
		t.Fatalf("Area (tag 30) decoded unexpectedly: %#v", act.Area)
	}
	entityDonut, ok := act.MainEntity.(*DonutAreaEntityDAO)
	if !ok || entityDonut.EntityId != 303 || entityDonut.FanAngle != 90.0 || entityDonut.InnerRadius != 2.0 {
		t.Fatalf("MainEntity (tag 4) decoded unexpectedly: %#v", act.MainEntity)
	}

	rawJSON, err := json.Marshal(decoded)
	if err != nil {
		t.Fatalf("json.Marshal(SkillLogicDAO) error = %v", err)
	}
	var rootObj map[string]any
	if err := json.Unmarshal(rawJSON, &rootObj); err != nil {
		t.Fatalf("json.Unmarshal error = %v", err)
	}
	if rootObj["$type"] != "NormalAttackSkillActionDAO" || rootObj["Duration"] != float64(120) {
		t.Fatalf("unexpected root JSON: %s", string(rawJSON))
	}
	areaObj, ok := rootObj["Area"].(map[string]any)
	if !ok {
		t.Fatalf("Area JSON is not object: %s", string(rawJSON))
	}
	if areaObj["$type"] != "DonutAreaEntityDAO" || areaObj["name"] != "donut_from_area" || areaObj["AttachTarget"] != true || areaObj["FanAngle"] != float64(45) || areaObj["InnerRadius"] != float64(1.25) {
		t.Fatalf("derived union DonutAreaEntityDAO JSON clobbered or incomplete: %s", string(rawJSON))
	}
	essObj := rootObj["Essential"].(map[string]any)
	if essObj["TargetSide"] != float64(6) {
		t.Fatalf("enum TargetSide must be numeric 6 in JSON, got %#v", essObj["TargetSide"])
	}

	if _, err := DecodeSkillLogic(append(append([]byte(nil), wire...), 0x01)); err == nil || !strings.Contains(err.Error(), "trailing") {
		t.Fatalf("DecodeSkillLogic(trailing) err = %v, want trailing error", err)
	}
	if _, err := DecodeSkillLogic([]byte{240}); err == nil {
		t.Fatalf("DecodeSkillLogic(unknown tag) succeeded, want error")
	}

	for _, bad := range []float32{float32(math.NaN()), float32(math.Inf(1)), float32(math.Inf(-1))} {
		if _, err := DecodeSkillLogic(buildFixedSkillLogicWire(bad, 1.0, 45.0)); err == nil || !strings.Contains(err.Error(), "non-finite float") {
			t.Fatalf("DecodeSkillLogic(Vector2 %v) err = %v, want non-finite float", bad, err)
		}
		if _, err := DecodeSkillLogic(buildFixedSkillLogicWire(1.5, bad, 45.0)); err == nil || !strings.Contains(err.Error(), "non-finite float") {
			t.Fatalf("DecodeSkillLogic(Vector3 %v) err = %v, want non-finite float", bad, err)
		}
		if _, err := DecodeSkillLogic(buildFixedSkillLogicWire(1.5, 1.0, bad)); err == nil || !strings.Contains(err.Error(), "non-finite float") {
			t.Fatalf("DecodeSkillLogic(FanAngle %v) err = %v, want non-finite float", bad, err)
		}
	}
}

func TestFixedWireDecodeSkillVisualBackingFieldKeyedCollectionNullVsEmpty(t *testing.T) {
	buildVisual := func(frame, triggerTag int32, scale float32) []byte {
		var wb wireBuilder
		wb.u8(5)
		wb.nullHeader()
		wb.emptyStr()
		wb.i32(1)
		wb.u8(3)
		wb.i32(frame)
		wb.i32(triggerTag)
		wb.utf8Str("fx/hit")
		wb.i32(1)
		wb.u8(2)
		wb.utf8Str("turret")
		wb.f32(scale)
		wb.i32(3)
		wb.nullHeader()
		wb.emptyStr()
		wb.utf8Str("abc")
		return wb.b
	}

	wire := buildVisual(42, 7, 1.5)
	decoded, err := DecodeSkillVisual(wire)
	if err != nil {
		t.Fatalf("DecodeSkillVisual() error = %v", err)
	}
	if decoded.Name != nil {
		t.Fatalf("decoded.Name = %v, want nil", *decoded.Name)
	}
	if decoded.VisualDataKey == nil || *decoded.VisualDataKey != "" {
		t.Fatalf("decoded.VisualDataKey = %v, want empty string", decoded.VisualDataKey)
	}
	if len(decoded.ActionEffects) != 1 || decoded.ActionEffects[0].Frame != 42 || decoded.ActionEffects[0].TriggerTag != 7 {
		t.Fatalf("ActionEffectDAO backing-field order mismatch: %+v", decoded.ActionEffects)
	}
	if len(decoded.BattleItems) != 1 || *decoded.BattleItems[0].BattleItemName != "turret" || decoded.BattleItems[0].Scale != 1.5 {
		t.Fatalf("KeyedCollection BattleItems mismatch: %+v", decoded.BattleItems)
	}
	if len(decoded.Tags) != 3 || decoded.Tags[0] != nil || decoded.Tags[1] == nil || *decoded.Tags[1] != "" || decoded.Tags[2] == nil || *decoded.Tags[2] != "abc" {
		t.Fatalf("Tags null vs empty mismatch: %+v", decoded.Tags)
	}

	swappedDec, err := DecodeSkillVisual(buildVisual(7, 42, 1.5))
	if err != nil {
		t.Fatalf("DecodeSkillVisual(swapped) error = %v", err)
	}
	if reflect.DeepEqual(swappedDec.ActionEffects[0], decoded.ActionEffects[0]) {
		t.Fatalf("swapped Frame/TriggerTag unexpectedly matched")
	}

	rawJSON, err := json.Marshal(decoded)
	if err != nil {
		t.Fatalf("json.Marshal(SkillVisualDAO) error = %v", err)
	}
	js := string(rawJSON)
	if !strings.Contains(js, "{\"name\":null,\"VisualDataKey\":\"\"") || !strings.Contains(js, "\"Tags\":[null,\"\",\"abc\"]") {
		t.Fatalf("JSON null vs empty mismatch: %s", js)
	}

	if _, err := DecodeSkillVisual(append(append([]byte(nil), wire...), 0xFF)); err == nil || !strings.Contains(err.Error(), "trailing") {
		t.Fatalf("DecodeSkillVisual(trailing) err = %v, want trailing error", err)
	}
	if _, err := DecodeSkillVisual(buildVisual(42, 7, float32(math.NaN()))); err == nil || !strings.Contains(err.Error(), "non-finite float") {
		t.Fatalf("DecodeSkillVisual(NaN in slice) err = %v, want non-finite float", err)
	}
}

func appendAlignedKeyWire(wb *wireBuilder, tag PrivateTag, id int64, rank int16) {
	wb.u8(byte(tag))
	wb.zeros(7)
	wb.i64(id)
	wb.i16(rank)
	wb.zeros(6)
}

func buildStageSaveFixtureWire(shapesLen, contractsLen, bagLen int32) []byte {
	var wb wireBuilder
	wb.u8(12)

	appendAlignedKeyWire(&wb, PrivateTag_Primary, 0x0102030405060708, 0x1234)

	wb.u8(1)
	wb.zeros(7)
	appendAlignedKeyWire(&wb, PrivateTag_Primary, 0x1122334455667788, 0x2345)

	wb.zeros(32)

	wb.i32(101)
	wb.i32(202)
	wb.i32(303)

	wb.i32(404)
	wb.i32(505)

	wb.u8(byte(ParentScopeTag_Active))
	wb.zeros(7)
	wb.i64(0x0a0b0c0d0e0f1011)
	wb.i16(0x3456)
	wb.zeros(6)

	wb.nullHeader()

	wb.i32(shapesLen)
	if shapesLen > 0 {
		wb.u8(0)
	}

	wb.i32(contractsLen)
	if contractsLen > 0 {
		wb.i32(1)
		wb.u8(0)
	}

	wb.i32(bagLen)
	if bagLen > 0 {
		wb.u8(0)
	}

	wb.u8(2)
	wb.i32(9001)
	wb.f32(2.5)

	wb.i32(0x13572468)
	return wb.b
}

func TestFixedWireStageUnmanagedAlignmentOpaqueCollectionsAndAbstractBase(t *testing.T) {
	wire := buildStageSaveFixtureWire(0, 0, 0)
	decoded, err := DecodeStageSaveFixture(wire)
	if err != nil {
		t.Fatalf("DecodeStageSaveFixture() error = %v", err)
	}

	wantPrimary := Key{Tag: PrivateTag_Primary, Id: 0x0102030405060708, Rank: 0x1234}
	if decoded.PrimaryKey != wantPrimary {
		t.Fatalf("PrimaryKey = %+v, want %+v", decoded.PrimaryKey, wantPrimary)
	}
	wantOpt := Key{Tag: PrivateTag_Primary, Id: 0x1122334455667788, Rank: 0x2345}
	if decoded.OptionalKey == nil || *decoded.OptionalKey != wantOpt {
		t.Fatalf("OptionalKey = %+v, want %+v", decoded.OptionalKey, wantOpt)
	}
	if decoded.NullKey != nil {
		t.Fatalf("NullKey = %+v, want nil", decoded.NullKey)
	}
	wantIgnored := IgnoredUnmanagedStruct{First: 101, Hidden: 202, Last: 303}
	if decoded.IgnoredUnmanaged != wantIgnored {
		t.Fatalf("IgnoredUnmanaged = %+v, want %+v", decoded.IgnoredUnmanaged, wantIgnored)
	}
	wantOrdered := OrderedUnmanagedStruct{First: 404, Second: 505}
	if decoded.OrderedUnmanaged != wantOrdered {
		t.Fatalf("OrderedUnmanaged = %+v, want %+v", decoded.OrderedUnmanaged, wantOrdered)
	}
	wantEnclosing := EnclosingScopeKey{Tag: ParentScopeTag_Active, Id: 0x0a0b0c0d0e0f1011, Rank: 0x3456}
	if decoded.EnclosingKey != wantEnclosing {
		t.Fatalf("EnclosingKey = %+v, want %+v", decoded.EnclosingKey, wantEnclosing)
	}
	if decoded.NullShapes != nil {
		t.Fatalf("NullShapes = %#v, want nil", decoded.NullShapes)
	}
	if decoded.EmptyShapes == nil || len(decoded.EmptyShapes) != 0 {
		t.Fatalf("EmptyShapes = %#v, want non-nil empty slice", decoded.EmptyShapes)
	}
	if decoded.EmptyContracts == nil || len(decoded.EmptyContracts) != 0 {
		t.Fatalf("EmptyContracts = %#v, want non-nil empty map", decoded.EmptyContracts)
	}
	if decoded.EmptyBag == nil || len(decoded.EmptyBag) != 0 {
		t.Fatalf("EmptyBag = %#v, want non-nil empty bag", decoded.EmptyBag)
	}
	if decoded.Spawn == nil || decoded.Spawn.EntityId != 9001 || decoded.Spawn.Weight != 2.5 {
		t.Fatalf("Spawn = %+v, want EntityId=9001 Weight=2.5", decoded.Spawn)
	}
	if decoded.Sentinel != 0x13572468 {
		t.Fatalf("Sentinel = 0x%x, want 0x13572468", decoded.Sentinel)
	}

	reencoded, err := memorypack.Serialize(decoded)
	if err != nil {
		t.Fatalf("Serialize(StageSaveFixture) error = %v", err)
	}
	if !reflect.DeepEqual(reencoded, wire) {
		t.Fatalf("re-encoded wire mismatch:\ngot  (%dB): %x\nwant (%dB): %x", len(reencoded), reencoded, len(wire), wire)
	}

	for _, tc := range []struct {
		name                   string
		shapes, contracts, bag int32
	}{
		{"non-empty opaque array", 1, 0, 0},
		{"non-empty opaque map", 0, 1, 0},
		{"non-empty opaque collection subclass", 0, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := DecodeStageSaveFixture(buildStageSaveFixtureWire(tc.shapes, tc.contracts, tc.bag))
			if err == nil || !strings.Contains(err.Error(), "unregistered union interface") {
				t.Fatalf("DecodeStageSaveFixture(%s) error = %v, want unregistered union interface", tc.name, err)
			}
		})
	}
}
`
