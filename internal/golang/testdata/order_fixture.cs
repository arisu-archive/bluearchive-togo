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
