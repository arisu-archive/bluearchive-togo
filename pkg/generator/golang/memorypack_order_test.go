package golang_test

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter"
	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
	csp "github.com/arisu-archive/bluearchive-togo/pkg/parser"
	"github.com/sirupsen/logrus"
)

func parseStructFieldNames(t *testing.T, goSrc, structName string) []string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, structName+".go", goSrc, 0)
	if err != nil {
		t.Fatalf("parse generated %s.go: %v\n%s", structName, err, goSrc)
	}
	for _, decl := range file.Decls {
		genDecl, ok := decl.(*ast.GenDecl)
		if !ok || genDecl.Tok != token.TYPE {
			continue
		}
		for _, spec := range genDecl.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name.Name != structName {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				t.Fatalf("%s is not a struct", structName)
			}
			names := make([]string, 0, len(st.Fields.List))
			for _, field := range st.Fields.List {
				for _, ident := range field.Names {
					names = append(names, ident.Name)
				}
			}
			return names
		}
	}
	t.Fatalf("struct %s not found in generated source:\n%s", structName, goSrc)
	return nil
}

func TestMemoryPackDiffableStructOrderInference(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		root           string
		structName     string
		csSource       string
		wantFields     []string
		wantUnmanaged  bool
		checkLegacy    bool
		wantLegacyCols []string
	}{
		{
			name:       "target_sort_rule_bracketed_helper_chain",
			root:       "MX.Logic.Skills.TargetSortRule",
			structName: "TargetSortRule",
			csSource: `
using System;
using System.Collections.Generic;
using MemoryPack;
using Newtonsoft.Json;

namespace MX.Logic.Skills
{
	public enum TargetSortCriteria { None = 0, Distance = 4 }
	public enum StatType { None = 0 }
	public enum TargetSortOrder { None = 0, Highest = 2 }
	public struct Hash64 { public ulong Value; }

	[Serializable]
	[MemoryPackable(GenerateType.Object)]
	public struct TargetSortRule : IMemoryPackable<TargetSortRule>
	{
		// Fields
		public static readonly TargetSortRule Empty; // 0x00
		public TargetSortCriteria SortCriteria; // 0x00
		public StatType SortStat; // 0x04
		public string SortParameter; // 0x08
		public TargetSortOrder OrderBy; // 0x10
		public int Reindexing; // 0x14
		public int AllowedSummonedCount; // 0x18
		[JsonIgnore]
		[MemoryPackIgnore]
		public List<Hash64> SortParameterHashes; // 0x20

		// Properties
		[JsonIgnore]
		public bool IsValid { get; } // 0x089EB5DC-0x089EB5EC 
		[JsonIgnore]
		public bool RandomTargetSelect { get; } // 0x089EB7A8-0x089EB7B8 

		// Constructors
		static TargetSortRule(); // 0x089EB93C-0x089EB9A0

		// Methods
		public bool ShouldSerializeReindexing(); // 0x089EB5EC-0x089EB614
		public bool ShouldSerializeAllowedSummonedCount(); // 0x089EB614-0x089EB624
		public IReadOnlyList<Hash64> GetSortParameterHashes(); // 0x089EB624-0x089EB7A8
		public bool Equals(TargetSortRule other); // 0x089EB7B8-0x089EB7F4
		public override bool Equals(object obj); // 0x089EB7F4-0x089EB8A4
		public override int GetHashCode(); // 0x089EACA8-0x089EACFC
		public static bool operator ==(TargetSortRule left, TargetSortRule right); // 0x089EAB44-0x089EABD4
		public static bool operator !=(TargetSortRule left, TargetSortRule right); // 0x089EB8A4-0x089EB93C
	}
}
`,
			wantFields: []string{
				"IsValid",
				"SortCriteria",
				"SortStat",
				"SortParameter",
				"OrderBy",
				"Reindexing",
				"AllowedSummonedCount",
				"RandomTargetSelect",
			},
			checkLegacy: true,
			wantLegacyCols: []string{
				"SortCriteria",
				"SortStat",
				"SortParameter",
				"OrderBy",
				"Reindexing",
				"AllowedSummonedCount",
			},
		},
		{
			name:       "renamed_synthetic_struct_relocated_addresses",
			root:       "Custom.Planning.SyntheticSortPlan",
			structName: "SyntheticSortPlan",
			csSource: `
using System.Collections.Generic;
using MemoryPack;
using Newtonsoft.Json;

namespace Custom.Planning
{
	public enum PlanMode { Zero = 0, Four = 4 }
	public enum MetricKind { Zero = 0 }
	public enum PlanDirection { Zero = 0, Two = 2 }
	public struct Digest64 { public ulong Raw; }

	[MemoryPackable(GenerateType.Object)]
	public struct SyntheticSortPlan : IMemoryPackable<SyntheticSortPlan>
	{
		// Fields
		public static readonly SyntheticSortPlan Empty; // 0x00
		public PlanMode Mode; // 0x00
		public MetricKind Metric; // 0x04
		public string Label; // 0x08
		public PlanDirection Direction; // 0x10
		public int RankOffset; // 0x14
		public int SummonLimit; // 0x18
		[JsonIgnore]
		[MemoryPackIgnore]
		public List<Digest64> CachedDigests; // 0x20

		// Properties
		[JsonIgnore]
		public bool Ready { get; } // 0x123450000-0x123450010
		[JsonIgnore]
		public bool PickRandom { get; } // 0x123450070-0x123450080

		// Methods
		public bool ShouldSerializeRankOffset(); // 0x123450010-0x123450028
		public bool ShouldSerializeSummonLimit(); // 0x123450028-0x12345003C
		public IReadOnlyList<Digest64> GetCachedDigests(); // 0x12345003C-0x123450070
		public bool Equals(SyntheticSortPlan other); // 0x123450080-0x1234500C0
	}
}
`,
			wantFields: []string{
				"Ready",
				"Mode",
				"Metric",
				"Label",
				"Direction",
				"RankOffset",
				"SummonLimit",
				"PickRandom",
			},
		},
		{
			name:       "auto_use_rule_single_unbacked_getter_stays_last",
			root:       "AutoUseRuleDAO",
			structName: "AutoUseRuleDAO",
			csSource: `
using System;
using System.Collections.Generic;
using MemoryPack;
using Newtonsoft.Json;

[MemoryPackable(GenerateType.Object)]
public struct AutoUseRuleDAO : IEquatable<AutoUseRuleDAO>, IMemoryPackable<AutoUseRuleDAO>
{
	// Fields
	public static readonly AutoUseRuleDAO Empty; // 0x00
	public int ConditionType; // 0x00
	public string ConditionArgument; // 0x08
	public int ConditionCheckTarget; // 0x10
	public long CoolTimeNotTrigger; // 0x18
	public int TryCount; // 0x20
	public bool ResetTryCountUseSkill; // 0x24
	public int TriggerRate; // 0x28
	public int MaxTriggerCount; // 0x2C
	public bool CheckMountStatus; // 0x30
	public List<int> TryToUseSkillModifiers; // 0x38

	// Properties
	[JsonIgnore]
	public bool IsValid { get; } // 0x095AA928-0x095AA9B8 

	// Constructors
	static AutoUseRuleDAO(); // 0x095AAC6C-0x095AACD0

	// Methods
	public override bool Equals(object obj); // 0x095AAA50-0x095AAB0C
	public bool Equals(AutoUseRuleDAO other); // 0x095AAB0C-0x095AAB6C
	public override int GetHashCode(); // 0x095AAB6C-0x095AABD0
	public static bool operator ==(AutoUseRuleDAO left, AutoUseRuleDAO right); // 0x095AABD0-0x095AAC6C
	public static bool operator !=(AutoUseRuleDAO left, AutoUseRuleDAO right); // 0x095AA9B8-0x095AAA50
}
`,
			wantFields: []string{
				"ConditionType",
				"ConditionArgument",
				"ConditionCheckTarget",
				"CoolTimeNotTrigger",
				"TryCount",
				"ResetTryCountUseSkill",
				"TriggerRate",
				"MaxTriggerCount",
				"CheckMountStatus",
				"TryToUseSkillModifiers",
				"IsValid",
			},
		},
		{
			name:       "negative_missing_rva_comments",
			root:       "TestNS.NoRvaRule",
			structName: "NoRvaRule",
			csSource: `
using System.Collections.Generic;
using MemoryPack;
using Newtonsoft.Json;

namespace TestNS
{
	[MemoryPackable(GenerateType.Object)]
	public struct NoRvaRule : IMemoryPackable<NoRvaRule>
	{
		public string Key;
		public int First;
		public int Second;
		[MemoryPackIgnore]
		public List<int> Cache;

		[JsonIgnore]
		public bool IsValid { get; }
		[JsonIgnore]
		public bool Trailing { get; }

		public bool ShouldSerializeFirst();
		public bool ShouldSerializeSecond();
		public IReadOnlyList<int> GetCache();
	}
}
`,
			wantFields: []string{"Key", "First", "Second", "IsValid", "Trailing"},
		},
		{
			name:       "negative_broken_rva_gap",
			root:       "TestNS.GapRule",
			structName: "GapRule",
			csSource: `
using System.Collections.Generic;
using MemoryPack;
using Newtonsoft.Json;

namespace TestNS
{
	[MemoryPackable(GenerateType.Object)]
	public struct GapRule : IMemoryPackable<GapRule>
	{
		public string Key;
		public int First;
		public int Second;
		[MemoryPackIgnore]
		public List<int> Cache;

		[JsonIgnore]
		public bool IsValid { get; } // 0x1000-0x1010
		[JsonIgnore]
		public bool Trailing { get; } // 0x1044-0x1054

		public bool ShouldSerializeFirst(); // 0x1010-0x1020
		public bool ShouldSerializeSecond(); // 0x1024-0x1034
		public IReadOnlyList<int> GetCache(); // 0x1034-0x1044
	}
}
`,
			wantFields: []string{"Key", "First", "Second", "IsValid", "Trailing"},
		},
		{
			name:       "negative_unrelated_method_in_chain",
			root:       "TestNS.UnrelatedChainRule",
			structName: "UnrelatedChainRule",
			csSource: `
using System.Collections.Generic;
using MemoryPack;
using Newtonsoft.Json;

namespace TestNS
{
	[MemoryPackable(GenerateType.Object)]
	public struct UnrelatedChainRule : IMemoryPackable<UnrelatedChainRule>
	{
		public string Key;
		public int First;
		[MemoryPackIgnore]
		public List<int> Cache;

		[JsonIgnore]
		public bool IsValid { get; } // 0x2000-0x2010
		[JsonIgnore]
		public bool Trailing { get; } // 0x2040-0x2050

		public bool ShouldSerializeFirst(); // 0x2010-0x2020
		public bool CheckSomethingElse(); // 0x2020-0x2030
		public IReadOnlyList<int> GetCache(); // 0x2030-0x2040
	}
}
`,
			wantFields: []string{"Key", "First", "IsValid", "Trailing"},
		},
		{
			name:       "negative_out_of_order_field_helpers",
			root:       "TestNS.ReversedHelpersRule",
			structName: "ReversedHelpersRule",
			csSource: `
using System.Collections.Generic;
using MemoryPack;
using Newtonsoft.Json;

namespace TestNS
{
	[MemoryPackable(GenerateType.Object)]
	public struct ReversedHelpersRule : IMemoryPackable<ReversedHelpersRule>
	{
		public string Key;
		public int First;
		public int Second;
		[MemoryPackIgnore]
		public List<int> Cache;

		[JsonIgnore]
		public bool IsValid { get; } // 0x3000-0x3010
		[JsonIgnore]
		public bool Trailing { get; } // 0x3040-0x3050

		public bool ShouldSerializeSecond(); // 0x3010-0x3020
		public bool ShouldSerializeFirst(); // 0x3020-0x3030
		public IReadOnlyList<int> GetCache(); // 0x3030-0x3040
	}
}
`,
			wantFields: []string{"Key", "First", "Second", "IsValid", "Trailing"},
		},
		{
			name:       "negative_single_helper_insufficient",
			root:       "TestNS.SingleHelperRule",
			structName: "SingleHelperRule",
			csSource: `
using MemoryPack;
using Newtonsoft.Json;

namespace TestNS
{
	[MemoryPackable(GenerateType.Object)]
	public struct SingleHelperRule : IMemoryPackable<SingleHelperRule>
	{
		public string Key;
		public int First;

		[JsonIgnore]
		public bool IsValid { get; } // 0x4000-0x4010
		[JsonIgnore]
		public bool Trailing { get; } // 0x4020-0x4030

		public bool ShouldSerializeFirst(); // 0x4010-0x4020
	}
}
`,
			wantFields: []string{"Key", "First", "IsValid", "Trailing"},
		},
		{
			name:       "negative_parameterized_or_static_helper",
			root:       "TestNS.BadHelperSignatureRule",
			structName: "BadHelperSignatureRule",
			csSource: `
using System.Collections.Generic;
using MemoryPack;
using Newtonsoft.Json;

namespace TestNS
{
	[MemoryPackable(GenerateType.Object)]
	public struct BadHelperSignatureRule : IMemoryPackable<BadHelperSignatureRule>
	{
		public string Key;
		public int First;
		[MemoryPackIgnore]
		public List<int> Cache;

		[JsonIgnore]
		public bool IsValid { get; } // 0x5000-0x5010
		[JsonIgnore]
		public bool Trailing { get; } // 0x5030-0x5040

		public static bool ShouldSerializeFirst(); // 0x5010-0x5020
		public IReadOnlyList<int> GetCache(int capacity); // 0x5020-0x5030
	}
}
`,
			wantFields: []string{"Key", "First", "IsValid", "Trailing"},
		},
		{
			name:       "negative_class_not_struct",
			root:       "TestNS.ClassNotStructRule",
			structName: "ClassNotStructRule",
			csSource: `
using System.Collections.Generic;
using MemoryPack;
using Newtonsoft.Json;

namespace TestNS
{
	[MemoryPackable(GenerateType.Object)]
	public class ClassNotStructRule : IMemoryPackable<ClassNotStructRule>
	{
		public string Key;
		public int First;
		public int Second;
		[MemoryPackIgnore]
		public List<int> Cache;

		[JsonIgnore]
		public bool IsValid { get; } // 0x6000-0x6010
		[JsonIgnore]
		public bool Trailing { get; } // 0x6040-0x6050

		public bool ShouldSerializeFirst(); // 0x6010-0x6020
		public bool ShouldSerializeSecond(); // 0x6020-0x6030
		public IReadOnlyList<int> GetCache(); // 0x6030-0x6040
	}
}
`,
			wantFields: []string{"Key", "First", "Second", "IsValid", "Trailing"},
		},
		{
			name:       "negative_serialized_field_after_last_helper",
			root:       "TestNS.TrailingFieldRule",
			structName: "TrailingFieldRule",
			csSource: `
using MemoryPack;
using Newtonsoft.Json;

namespace TestNS
{
	[MemoryPackable(GenerateType.Object)]
	public struct TrailingFieldRule : IMemoryPackable<TrailingFieldRule>
	{
		public string Key;
		public int First;
		public int Second;
		public int AfterHelpers;

		[JsonIgnore]
		public bool IsValid { get; } // 0x7000-0x7010
		[JsonIgnore]
		public bool Trailing { get; } // 0x7030-0x7040

		public bool ShouldSerializeFirst(); // 0x7010-0x7020
		public bool ShouldSerializeSecond(); // 0x7020-0x7030
	}
}
`,
			wantFields: []string{"Key", "First", "Second", "AfterHelpers", "IsValid", "Trailing"},
		},
		{
			name:       "negative_three_unbacked_getters",
			root:       "TestNS.ThreeGettersRule",
			structName: "ThreeGettersRule",
			csSource: `
using System.Collections.Generic;
using MemoryPack;
using Newtonsoft.Json;

namespace TestNS
{
	[MemoryPackable(GenerateType.Object)]
	public struct ThreeGettersRule : IMemoryPackable<ThreeGettersRule>
	{
		public string Key;
		public int First;
		[MemoryPackIgnore]
		public List<int> Cache;

		[JsonIgnore]
		public bool IsValid { get; } // 0x8000-0x8010
		[JsonIgnore]
		public bool Middle { get; } // 0x8030-0x8040
		[JsonIgnore]
		public bool Trailing { get; } // 0x8040-0x8050

		public bool ShouldSerializeFirst(); // 0x8010-0x8020
		public IReadOnlyList<int> GetCache(); // 0x8020-0x8030
	}
}
`,
			wantFields: []string{"Key", "First", "IsValid", "Middle", "Trailing"},
		},
		{
			name:       "negative_overlapping_private_property_in_chain_interval",
			root:       "TestNS.OverlappingPrivatePropRule",
			structName: "OverlappingPrivatePropRule",
			csSource: `
using System.Collections.Generic;
using MemoryPack;
using Newtonsoft.Json;

namespace TestNS
{
	[MemoryPackable(GenerateType.Object)]
	public struct OverlappingPrivatePropRule : IMemoryPackable<OverlappingPrivatePropRule>
	{
		public string Key;
		public int First;
		[MemoryPackIgnore]
		public List<int> Cache;

		[JsonIgnore]
		public bool IsValid { get; } // 0x9000-0x9010
		private bool Hidden { get; } // 0x9018-0x9028
		[JsonIgnore]
		public bool Trailing { get; } // 0x9030-0x9040

		public bool ShouldSerializeFirst(); // 0x9010-0x9020
		public IReadOnlyList<int> GetCache(); // 0x9020-0x9030
	}
}
`,
			wantFields: []string{"Key", "First", "IsValid", "Trailing"},
		},
		{
			name:       "negative_reversed_property_rva_order",
			root:       "TestNS.ReversedPropRvaRule",
			structName: "ReversedPropRvaRule",
			csSource: `
using System.Collections.Generic;
using MemoryPack;
using Newtonsoft.Json;

namespace TestNS
{
	[MemoryPackable(GenerateType.Object)]
	public struct ReversedPropRvaRule : IMemoryPackable<ReversedPropRvaRule>
	{
		public string Key;
		public int First;
		[MemoryPackIgnore]
		public List<int> Cache;

		[JsonIgnore]
		public bool FirstListed { get; } // 0xA030-0xA040
		[JsonIgnore]
		public bool SecondListed { get; } // 0xA000-0xA010

		public bool ShouldSerializeFirst(); // 0xA010-0xA020
		public IReadOnlyList<int> GetCache(); // 0xA020-0xA030
	}
}
`,
			wantFields: []string{"Key", "First", "FirstListed", "SecondListed"},
		},
		{
			name:       "negative_normal_interleaved_source_order_preserved",
			root:       "TestNS.InterleavedRule",
			structName: "InterleavedRule",
			csSource: `
using System.Collections.Generic;
using MemoryPack;
using Newtonsoft.Json;

namespace TestNS
{
	[MemoryPackable(GenerateType.Object)]
	public struct InterleavedRule : IMemoryPackable<InterleavedRule>
	{
		public string Key;
		[JsonIgnore]
		public bool MidProp { get; } // 0xB000-0xB010
		public int First;
		[MemoryPackIgnore]
		public List<int> Cache;
		[JsonIgnore]
		public bool EndProp { get; } // 0xB030-0xB040

		public bool ShouldSerializeFirst(); // 0xB010-0xB020
		public IReadOnlyList<int> GetCache(); // 0xB020-0xB030
	}
}
`,
			wantFields: []string{"Key", "MidProp", "First", "EndProp"},
		},
		{
			name:       "backing_fields_and_ignored_unbacked_getter_handled_cleanly",
			root:       "TestNS.BackedAndIgnoredRule",
			structName: "BackedAndIgnoredRule",
			csSource: `
using System.Collections.Generic;
using MemoryPack;
using Newtonsoft.Json;

namespace TestNS
{
	[MemoryPackable(GenerateType.Object)]
	public struct BackedAndIgnoredRule : IMemoryPackable<BackedAndIgnoredRule>
	{
		// Fields
		private readonly string _Tag_k__BackingField; // 0x00
		public int First; // 0x08
		[MemoryPackIgnore]
		public List<int> Cache; // 0x10

		// Properties
		public string Tag { get; set; } // 0xC090-0xC098 0xC098-0xC0A0
		[JsonIgnore]
		public bool LeadFlag { get; } // 0xC000-0xC010
		[MemoryPackIgnore]
		public bool IgnoredFlag { get; } // 0xC050-0xC060
		[JsonIgnore]
		public bool TrailFlag { get; } // 0xC030-0xC040

		// Methods
		public bool ShouldSerializeFirst(); // 0xC010-0xC020
		public IReadOnlyList<int> GetCache(); // 0xC020-0xC030
	}
}
`,
			wantFields: []string{"LeadFlag", "Tag", "First", "TrailFlag"},
		},
		{
			name:       "negative_backing_field_only_one_unbacked_getter",
			root:       "TestNS.BackedSingleUnbackedRule",
			structName: "BackedSingleUnbackedRule",
			csSource: `
using MemoryPack;
using Newtonsoft.Json;

namespace TestNS
{
	[MemoryPackable(GenerateType.Object)]
	public struct BackedSingleUnbackedRule : IMemoryPackable<BackedSingleUnbackedRule>
	{
		private readonly string _Tag_k__BackingField;
		public int First;

		public string Tag { get; set; } // 0xD000-0xD010 0xD010-0xD020
		[JsonIgnore]
		public bool IsValid { get; } // 0xD030-0xD040

		public bool ShouldSerializeFirst(); // 0xD020-0xD030
	}
}
`,
			wantFields: []string{"Tag", "First", "IsValid"},
		},
		{
			name:          "unmanaged_struct_still_excludes_unbacked_getters",
			root:          "TestNS.UnmanagedWithTwoGetters",
			structName:    "UnmanagedWithTwoGetters",
			wantUnmanaged: true,
			csSource: `
using MemoryPack;
using Newtonsoft.Json;

namespace TestNS
{
	[MemoryPackable(GenerateType.Object)]
	public struct UnmanagedWithTwoGetters : IMemoryPackable<UnmanagedWithTwoGetters>
	{
		public int First;
		public int Second;

		[JsonIgnore]
		public bool Lead { get; } // 0xE000-0xE010
		[JsonIgnore]
		public bool Trail { get; } // 0xE030-0xE040

		public bool ShouldSerializeFirst(); // 0xE010-0xE020
		public bool ShouldSerializeSecond(); // 0xE020-0xE030
	}
}
`,
			wantFields: []string{"First", "Second"},
		},
		{
			name:       "backing_field_order_with_skipped_private_storage_preserved",
			root:       "TestNS.CatalogBundleRecord",
			structName: "CatalogBundleRecord",
			csSource: `
using System.Collections.Generic;
using MemoryPack;

namespace TestNS
{
	[MemoryPackable(GenerateType.Object)]
	public class CatalogBundleRecord : IMemoryPackable<CatalogBundleRecord>
	{
		// Fields
		private string _Name_k__BackingField; // 0x10
		private long _Size_k__BackingField; // 0x18
		private byte[] _cachedBytes; // 0x20
		private long _Crc_k__BackingField; // 0x28
		public List<string> Includes; // 0x30

		// Properties
		public string Name { get; set; } // 0xF000-0xF008 0xF008-0xF010
		public long Size { get; set; } // 0xF010-0xF018 0xF018-0xF020
		public long Crc { get; set; } // 0xF020-0xF028 0xF028-0xF030
	}
}
`,
			wantFields: []string{"Name", "Size", "Crc", "Includes"},
		},
		{
			name:       "restored_target_sort_rule_with_wire_order_verified_comment",
			root:       "MX.Logic.Skills.TargetSortRule",
			structName: "TargetSortRule",
			csSource: `
using System;
using System.Collections.Generic;
using MemoryPack;
using Newtonsoft.Json;

namespace MX.Logic.Skills
{
	public enum TargetSortCriteria { None = 0, Distance = 4 }
	public enum StatType { None = 0 }
	public enum TargetSortOrder { None = 0, Highest = 2 }
	public struct Hash64 { public ulong Value; }

	[Serializable]
	[MemoryPackable(GenerateType.Object)]
	public struct TargetSortRule : IMemoryPackable<TargetSortRule>
	{
		// Fields
		public static readonly TargetSortRule Empty; // 0x00
		[JsonIgnore]
		public bool IsValid { get; } // 0x089EB5DC-0x089EB5EC // wire-order: verified
		public TargetSortCriteria SortCriteria; // 0x00
		public StatType SortStat; // 0x04
		public string SortParameter; // 0x08
		public TargetSortOrder OrderBy; // 0x10
		public int Reindexing; // 0x14
		public int AllowedSummonedCount; // 0x18
		[JsonIgnore]
		[MemoryPackIgnore]
		public List<Hash64> SortParameterHashes; // 0x20

		// Properties
		[JsonIgnore]
		public bool RandomTargetSelect { get; } // 0x089EB7A8-0x089EB7B8

		// Methods
		public bool ShouldSerializeReindexing(); // 0x089EB5EC-0x089EB614
		public bool ShouldSerializeAllowedSummonedCount(); // 0x089EB614-0x089EB624
		public IReadOnlyList<Hash64> GetSortParameterHashes(); // 0x089EB624-0x089EB7A8
		public bool Equals(TargetSortRule other); // 0x089EB7B8-0x089EB7F4
	}
}
`,
			wantFields: []string{
				"IsValid",
				"SortCriteria",
				"SortStat",
				"SortParameter",
				"OrderBy",
				"Reindexing",
				"AllowedSummonedCount",
				"RandomTargetSelect",
			},
		},
		{
			name:       "restored_mid_struct_verified_comment_preserves_lexical_order",
			root:       "MX.Logic.Skills.RestoredMidRule",
			structName: "RestoredMidRule",
			csSource: `
using System.Collections.Generic;
using MemoryPack;
using Newtonsoft.Json;

namespace MX.Logic.Skills
{
	public enum TargetSortCriteria { None = 0, Distance = 4 }
	public enum StatType { None = 0 }
	public enum TargetSortOrder { None = 0, Highest = 2 }
	public struct Hash64 { public ulong Value; }

	[MemoryPackable(GenerateType.Object)]
	public struct RestoredMidRule : IMemoryPackable<RestoredMidRule>
	{
		// Fields
		public static readonly RestoredMidRule Empty; // 0x00
		public TargetSortCriteria SortCriteria; // 0x00
		[JsonIgnore]
		public bool IsValid { get; } // 0x089EB5DC-0x089EB5EC // wire-order: verified
		public StatType SortStat; // 0x04
		public string SortParameter; // 0x08
		public TargetSortOrder OrderBy; // 0x10
		public int Reindexing; // 0x14
		public int AllowedSummonedCount; // 0x18
		[JsonIgnore]
		[MemoryPackIgnore]
		public List<Hash64> SortParameterHashes; // 0x20

		// Properties
		[JsonIgnore]
		public bool RandomTargetSelect { get; } // 0x089EB7A8-0x089EB7B8

		// Methods
		public bool ShouldSerializeReindexing(); // 0x089EB5EC-0x089EB614
		public bool ShouldSerializeAllowedSummonedCount(); // 0x089EB614-0x089EB624
		public IReadOnlyList<Hash64> GetSortParameterHashes(); // 0x089EB624-0x089EB7A8
	}
}
`,
			wantFields: []string{
				"SortCriteria",
				"IsValid",
				"SortStat",
				"SortParameter",
				"OrderBy",
				"Reindexing",
				"AllowedSummonedCount",
				"RandomTargetSelect",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			artifacts, err := runMemoryPackPipeline(t, tc.csSource, []string{tc.root}, nil)
			if err != nil {
				t.Fatalf("runMemoryPackPipeline() error = %v", err)
			}
			byPath := artifactsByPath(artifacts)
			goSrc, ok := byPath[tc.structName+".go"]
			if !ok {
				t.Fatalf("missing generated artifact %s.go", tc.structName)
			}
			gotFields := parseStructFieldNames(t, goSrc, tc.structName)
			if !reflect.DeepEqual(gotFields, tc.wantFields) {
				t.Fatalf("%s fields = %v, want %v", tc.structName, gotFields, tc.wantFields)
			}

			hasUnmanaged := strings.Contains(goSrc, "MemoryPackUnmanaged()")
			if hasUnmanaged != tc.wantUnmanaged {
				t.Fatalf("%s MemoryPackUnmanaged() = %v, want %v", tc.structName, hasUnmanaged, tc.wantUnmanaged)
			}

			if tc.checkLegacy {
				dir := t.TempDir()
				srcPath := filepath.Join(dir, "Legacy.cs")
				if err := os.WriteFile(srcPath, []byte(tc.csSource), 0o600); err != nil {
					t.Fatalf("write legacy fixture: %v", err)
				}
				p := csp.NewParser()
				classes, err := p.ParseFile(context.Background(), srcPath)
				if err != nil {
					t.Fatalf("ParseFile() error = %v", err)
				}
				reg := types.NewRegistry()
				var target *types.ClassInfo
				for _, c := range classes {
					if err := reg.Register(c); err != nil {
						t.Fatalf("Register() error = %v", err)
					}
					if c.Name == tc.structName {
						target = c
					}
				}
				schema, err := types.BuildSchema([]*types.ClassInfo{target}, reg)
				if err != nil {
					t.Fatalf("BuildSchema() error = %v", err)
				}
				if len(schema.Declarations) != 1 {
					t.Fatalf("legacy declarations = %d, want 1", len(schema.Declarations))
				}
				gotLegacy := make([]string, 0, len(schema.Declarations[0].Members))
				for _, m := range schema.Declarations[0].Members {
					gotLegacy = append(gotLegacy, m.Name)
				}
				if !reflect.DeepEqual(gotLegacy, tc.wantLegacyCols) {
					t.Fatalf("legacy schema members = %v, want %v", gotLegacy, tc.wantLegacyCols)
				}
			}
		})
	}
}

// TestMemoryPackDiffableOrderRuntimeFixedBytes compiles generated structs for
// both distinct layouts (TargetSortRule-like, renamed synthetic analog at
// relocated addresses, and AutoUseRuleDAO-like) against memorypack-go/v2 and
// verifies fixed hand-crafted wire bytes including the 27-byte real sample.
func TestMemoryPackDiffableOrderRuntimeFixedBytes(t *testing.T) {
	mempackDir := resolveMemoryPackV2Dir(t)

	const fixtureCS = `
using System;
using System.Collections.Generic;
using MemoryPack;
using Newtonsoft.Json;

[Serializable]
[MemoryPackable(GenerateType.Object)]
public struct AutoUseRuleDAO : IEquatable<AutoUseRuleDAO>, IMemoryPackable<AutoUseRuleDAO>
{
	// Fields
	public static readonly AutoUseRuleDAO Empty; // 0x00
	public int ConditionType; // 0x00
	public string ConditionArgument; // 0x08
	public int ConditionCheckTarget; // 0x10
	public long CoolTimeNotTrigger; // 0x18
	public int TryCount; // 0x20
	public bool ResetTryCountUseSkill; // 0x24
	public int TriggerRate; // 0x28
	public int MaxTriggerCount; // 0x2C
	public bool CheckMountStatus; // 0x30
	public List<int> TryToUseSkillModifiers; // 0x38

	// Properties
	[JsonIgnore]
	public bool IsValid { get; } // 0x032FBB9C-0x032FBC2C 

	// Constructors
	static AutoUseRuleDAO(); // 0x032FBEF4-0x032FBF58

	// Methods
	public override bool Equals(object obj); // 0x032FBCC4-0x032FBD94
	public bool Equals(AutoUseRuleDAO other); // 0x032FBD94-0x032FBDF4
	public static bool operator !=(AutoUseRuleDAO left, AutoUseRuleDAO right); // 0x032FBC2C-0x032FBCC4
}

namespace MX.Logic.Skills
{
	public enum TargetSortCriteria { None = 0, Distance = 4 }
	public enum StatType { None = 0, AttackPower = 1 }
	public enum TargetSortOrder { None = 0, Lowest = 1, Highest = 2 }
	public struct Hash64 { public ulong Value; }

	[Serializable]
	[MemoryPackable(GenerateType.Object)]
	public struct TargetSortRule : IEquatable<TargetSortRule>, IMemoryPackable<TargetSortRule>
	{
		// Fields
		public static readonly TargetSortRule Empty; // 0x00
		public TargetSortCriteria SortCriteria; // 0x00
		public StatType SortStat; // 0x04
		public string SortParameter; // 0x08
		public TargetSortOrder OrderBy; // 0x10
		public int Reindexing; // 0x14
		public int AllowedSummonedCount; // 0x18
		[JsonIgnore]
		[MemoryPackIgnore]
		public List<Hash64> SortParameterHashes; // 0x20

		// Properties
		[JsonIgnore]
		public bool IsValid { get; } // 0x026B4674-0x026B4684 
		[JsonIgnore]
		public bool RandomTargetSelect { get; } // 0x026B47F4-0x026B4804 

		// Methods
		public bool ShouldSerializeReindexing(); // 0x026B4684-0x026B46AC
		public bool ShouldSerializeAllowedSummonedCount(); // 0x026B46AC-0x026B46BC
		public IReadOnlyList<Hash64> GetSortParameterHashes(); // 0x026B46BC-0x026B47F4
		public bool Equals(TargetSortRule other); // 0x026B4804-0x026B4840
	}

	[MemoryPackable(GenerateType.Object)]
	public struct RenamedSortPlan : IMemoryPackable<RenamedSortPlan>
	{
		// Fields
		public TargetSortCriteria Criteria; // 0x00
		public StatType Metric; // 0x04
		public string Param; // 0x08
		public TargetSortOrder Direction; // 0x10
		public int Reindex; // 0x14
		public int SummonCap; // 0x18
		[MemoryPackIgnore]
		public List<Hash64> ParamHashes; // 0x20

		// Properties
		[JsonIgnore]
		public bool Active { get; } // 0x99000100-0x99000110
		[JsonIgnore]
		public bool RandomPick { get; } // 0x990001A0-0x990001B0

		// Methods
		public bool ShouldSerializeReindex(); // 0x99000110-0x99000130
		public bool ShouldSerializeSummonCap(); // 0x99000130-0x99000150
		public IReadOnlyList<Hash64> GetParamHashes(); // 0x99000150-0x990001A0
	}
}
`

	modRoot := t.TempDir()
	daoDir := filepath.Join(modRoot, "orderdao")
	inputDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(inputDir, "OrderFixture.cs"), []byte(fixtureCS), 0o600); err != nil {
		t.Fatalf("write order fixture: %v", err)
	}

	logger := logrus.New()
	logger.SetLevel(logrus.ErrorLevel)
	conv := converter.NewConverter(
		inputDir,
		daoDir,
		converter.WithLogger(logger),
		converter.WithModulePath("example.com/ordertest"),
		converter.WithTargets(converter.TargetGoMemoryPack),
		converter.WithRoots(
			"MX.Logic.Skills.TargetSortRule",
			"MX.Logic.Skills.RenamedSortPlan",
			"AutoUseRuleDAO",
		),
	)
	if err := conv.Convert(context.Background()); err != nil {
		t.Fatalf("Convert() error = %v", err)
	}

	goMod := fmt.Sprintf(`module example.com/ordertest

go 1.24.3

require github.com/arisu-archive/memorypack-go/v2 v2.0.0

replace github.com/arisu-archive/memorypack-go/v2 => %s
`, mempackDir)
	if err := os.WriteFile(filepath.Join(modRoot, "go.mod"), []byte(goMod), 0o600); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}

	const runtimeTestSrc = `package orderdao

import (
	"encoding/binary"
	"encoding/hex"
	"reflect"
	"testing"

	memorypack "github.com/arisu-archive/memorypack-go/v2"
)

func TestFixedWireTwoDistinctStructLayouts(t *testing.T) {
	// Real 27-byte sample for TargetSortRule:
	// 08 (8 members), 01 (IsValid=true), 04000000 (Criteria=4), 00000000 (Stat=0),
	// ffffffff (SortParameter=nil), 02000000 (OrderBy=2), 00000000 (Reindexing=0),
	// 00000000 (AllowedSummonedCount=0), 00 (RandomTargetSelect=false).
	sample, err := hex.DecodeString("08010400000000000000ffffffff02000000000000000000000000")
	if err != nil {
		t.Fatalf("decode sample hex: %v", err)
	}

	gotRule, err := DecodeTargetSortRule(sample)
	if err != nil {
		t.Fatalf("DecodeTargetSortRule(sample) error = %v", err)
	}
	if !gotRule.IsValid || gotRule.SortCriteria != TargetSortCriteria_Distance || gotRule.SortStat != StatType_None ||
		gotRule.SortParameter != nil || gotRule.OrderBy != TargetSortOrder_Highest ||
		gotRule.Reindexing != 0 || gotRule.AllowedSummonedCount != 0 || gotRule.RandomTargetSelect {
		t.Fatalf("TargetSortRule mismatch: %+v", gotRule)
	}

	// Same fixed wire bytes decoded into completely renamed RenamedSortPlan at relocated addresses.
	gotRenamed, err := DecodeRenamedSortPlan(sample)
	if err != nil {
		t.Fatalf("DecodeRenamedSortPlan(sample) error = %v", err)
	}
	if !gotRenamed.Active || gotRenamed.Criteria != TargetSortCriteria_Distance || gotRenamed.Metric != StatType_None ||
		gotRenamed.Param != nil || gotRenamed.Direction != TargetSortOrder_Highest ||
		gotRenamed.Reindex != 0 || gotRenamed.SummonCap != 0 || gotRenamed.RandomPick {
		t.Fatalf("RenamedSortPlan mismatch: %+v", gotRenamed)
	}

	// Non-zero values on every slot of TargetSortRule to ensure no trailing/middle slot swap.
	var full []byte
	full = append(full, 8)                                         // 8 members
	full = append(full, 1)                                         // IsValid = true
	full = binary.LittleEndian.AppendUint32(full, 4)               // SortCriteria = 4
	full = binary.LittleEndian.AppendUint32(full, 1)               // SortStat = 1
	full = binary.LittleEndian.AppendUint32(full, ^uint32(3))      // UTF-8 string len 3
	full = binary.LittleEndian.AppendUint32(full, 3)               // UTF-16 len 3
	full = append(full, "atk"...)                                  // SortParameter = "atk"
	full = binary.LittleEndian.AppendUint32(full, 1)               // OrderBy = 1
	full = binary.LittleEndian.AppendUint32(full, 7)               // Reindexing = 7
	full = binary.LittleEndian.AppendUint32(full, 3)               // AllowedSummonedCount = 3
	full = append(full, 1)                                         // RandomTargetSelect = true

	gotFull, err := DecodeTargetSortRule(full)
	if err != nil {
		t.Fatalf("DecodeTargetSortRule(full) error = %v", err)
	}
	if !gotFull.IsValid || gotFull.SortCriteria != 4 || gotFull.SortStat != 1 ||
		gotFull.SortParameter == nil || *gotFull.SortParameter != "atk" ||
		gotFull.OrderBy != 1 || gotFull.Reindexing != 7 || gotFull.AllowedSummonedCount != 3 || !gotFull.RandomTargetSelect {
		t.Fatalf("TargetSortRule(full) mismatch: %+v", gotFull)
	}

	// AutoUseRuleDAO: 11 members with IsValid LAST after TryToUseSkillModifiers.
	var auto []byte
	auto = append(auto, 11)                                        // 11 members
	auto = binary.LittleEndian.AppendUint32(auto, 2)               // ConditionType = 2
	auto = binary.LittleEndian.AppendUint32(auto, ^uint32(2))      // UTF-8 len 2
	auto = binary.LittleEndian.AppendUint32(auto, 2)               // UTF-16 len 2
	auto = append(auto, "ok"...)                                   // ConditionArgument = "ok"
	auto = binary.LittleEndian.AppendUint32(auto, 3)               // ConditionCheckTarget = 3
	auto = binary.LittleEndian.AppendUint64(auto, 500)             // CoolTimeNotTrigger = 500
	auto = binary.LittleEndian.AppendUint32(auto, 4)               // TryCount = 4
	auto = append(auto, 1)                                         // ResetTryCountUseSkill = true
	auto = binary.LittleEndian.AppendUint32(auto, 75)              // TriggerRate = 75
	auto = binary.LittleEndian.AppendUint32(auto, 9)               // MaxTriggerCount = 9
	auto = append(auto, 0)                                         // CheckMountStatus = false
	auto = binary.LittleEndian.AppendUint32(auto, 2)               // TryToUseSkillModifiers len = 2
	auto = binary.LittleEndian.AppendUint32(auto, 11)
	auto = binary.LittleEndian.AppendUint32(auto, 22)
	auto = append(auto, 1)                                         // IsValid = true (LAST!)

	gotAuto, err := DecodeAutoUseRule(auto)
	if err != nil {
		t.Fatalf("DecodeAutoUseRule() error = %v", err)
	}
	if gotAuto.ConditionType != 2 || gotAuto.ConditionArgument == nil || *gotAuto.ConditionArgument != "ok" ||
		gotAuto.ConditionCheckTarget != 3 || gotAuto.CoolTimeNotTrigger != 500 || gotAuto.TryCount != 4 ||
		!gotAuto.ResetTryCountUseSkill || gotAuto.TriggerRate != 75 || gotAuto.MaxTriggerCount != 9 ||
		gotAuto.CheckMountStatus || !reflect.DeepEqual(gotAuto.TryToUseSkillModifiers, []int32{11, 22}) || !gotAuto.IsValid {
		t.Fatalf("AutoUseRuleDAO mismatch: %+v", gotAuto)
	}
	var direct AutoUseRuleDAO
	if err := memorypack.Deserialize(auto, &direct); err != nil {
		t.Fatalf("memorypack.Deserialize(AutoUseRuleDAO) error = %v", err)
	}
	if !direct.IsValid {
		t.Fatalf("direct.IsValid = false, want true")
	}
}
`
	if err := os.WriteFile(filepath.Join(daoDir, "order_runtime_test.go"), []byte(runtimeTestSrc), 0o600); err != nil {
		t.Fatalf("write runtime test: %v", err)
	}

	cmd := exec.Command("go", "test", "-v", "-race", "./orderdao")
	cmd.Dir = modRoot
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOPROXY=off")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("generated package runtime order test failed: %v\n%s", err, string(output))
	}
}
