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

	public enum TargetingType
	{
		None = 0,
		Nearest = 3
	}

	public enum TargetEntityType
	{
		None = 0,
		Student = 5
	}

	[MemoryPackable(GenerateType.Object)]
	public struct EssentialCandidateRule : IMemoryPackable<EssentialCandidateRule>
	{
		public static readonly EssentialCandidateRule Default;
		public TargetSideId TargetSide;
		public TargetingType TargetingType;
		public TargetEntityType ApplyEntityType;
		public int MaxTargetCount;

		[JsonIgnore]
		public bool IsValid { get; }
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
	[MemoryPackUnion(0, typeof(DamageEffectDAO))]
	[MemoryPackUnion(1, typeof(IncludedPrivateEffectDAO))]
	public abstract class LogicEffectDAO : IMemoryPackFormatterRegister
	{
		public int Level;
		public string GroupId;
	}

	[MemoryPackable(GenerateType.Object)]
	public class DamageEffectDAO : LogicEffectDAO, IMemoryPackable<DamageEffectDAO>
	{
		public int DamageRate;
	}

	[MemoryPackable(GenerateType.Object)]
	public class IncludedPrivateEffectDAO : LogicEffectDAO, IMemoryPackable<IncludedPrivateEffectDAO>
	{
		[MemoryPackInclude]
		private int _level;
		public int Count;
	}

	[MemoryPackable(GenerateType.Object)]
	[MemoryPackUnion(0, typeof(AreaEntityDAO))]
	[MemoryPackUnion(1, typeof(CircleAreaEntityDAO))]
	[MemoryPackUnion(3, typeof(FanAreaEntityDAO))]
	[MemoryPackUnion(4, typeof(DonutAreaEntityDAO))]
	[MemoryPackUnion(10, typeof(AuraEntityDAO))]
	[MemoryPackUnion(11, typeof(CircleAuraEntityDAO))]
	[MemoryPackUnion(19, typeof(ProjectileEntityDAO))]
	[MemoryPackUnion(20, typeof(TargetProjectileEntityDAO))]
	[MemoryPackUnion(21, typeof(FixedFrameProjectileEntityDAO))]
	[MemoryPackUnion(22, typeof(FixedFrameTargetProjectileEntityDAO))]
	[MemoryPackUnion(37, typeof(SummonEntityDAO))]
	[MemoryPackUnion(38, typeof(BattleItemEntityDAO))]
	[MemoryPackUnion(52, typeof(BreathAreaEntityDAO))]
	[MemoryPackUnion(60, typeof(RootMotionMoveBaseDAO))]
	[MemoryPackUnion(62, typeof(RootMotionMoveDAO))]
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
	[MemoryPackUnion(1, typeof(CircleAuraEntityDAO))]
	public abstract class AuraEntityDAO : SkillEntityDAO, IMemoryPackFormatterRegister
	{
		public int AuraDuration;
	}

	[MemoryPackable(GenerateType.Object)]
	public class CircleAuraEntityDAO : AuraEntityDAO, IMemoryPackable<CircleAuraEntityDAO>
	{
		public int AuraRadius;
	}

	[MemoryPackable(GenerateType.Object)]
	[MemoryPackUnion(1, typeof(TargetProjectileEntityDAO))]
	public abstract class ProjectileEntityDAO : SkillEntityDAO, IMemoryPackFormatterRegister
	{
		public int Speed;
	}

	[MemoryPackable(GenerateType.Object)]
	public class TargetProjectileEntityDAO : ProjectileEntityDAO, IMemoryPackable<TargetProjectileEntityDAO>
	{
		public bool Homing;
	}

	[MemoryPackable(GenerateType.Object)]
	[MemoryPackUnion(1, typeof(FixedFrameTargetProjectileEntityDAO))]
	public abstract class FixedFrameProjectileEntityDAO : SkillEntityDAO, IMemoryPackFormatterRegister
	{
		public int FixedFrames;
	}

	[MemoryPackable(GenerateType.Object)]
	public class FixedFrameTargetProjectileEntityDAO : FixedFrameProjectileEntityDAO, IMemoryPackable<FixedFrameTargetProjectileEntityDAO>
	{
		public int HitDelay;
	}

	[MemoryPackable(GenerateType.Object)]
	[MemoryPackUnion(1, typeof(BattleItemEntityDAO))]
	public abstract class SummonEntityDAO : SkillEntityDAO, IMemoryPackFormatterRegister
	{
		public int SummonCount;
	}

	[MemoryPackable(GenerateType.Object)]
	public class BattleItemEntityDAO : SummonEntityDAO, IMemoryPackable<BattleItemEntityDAO>
	{
		public string ItemKey;
	}

	[MemoryPackable(GenerateType.Object)]
	[MemoryPackUnion(1, typeof(RootMotionMoveDAO))]
	public abstract class RootMotionMoveBaseDAO : SkillEntityDAO, IMemoryPackFormatterRegister
	{
		public int MotionFrame;
	}

	[MemoryPackable(GenerateType.Object)]
	public class RootMotionMoveDAO : RootMotionMoveBaseDAO, IMemoryPackable<RootMotionMoveDAO>
	{
		public float MoveDistance;
	}

	[MemoryPackable(GenerateType.Object)]
	[MemoryPackUnion(1, typeof(NormalAttackSkillActionDAO))]
	[MemoryPackUnion(2, typeof(TimelineSkillActionDAO))]
	[MemoryPackUnion(4, typeof(NewSkillActionDAO))]
	[MemoryPackUnion(6, typeof(TimelineSkillActionBaseDAO))]
	[MemoryPackUnion(7, typeof(BundledTimelineActionDAO))]
	public abstract class SkillLogicDAO : IMemoryPackFormatterRegister
	{
		public string name;
		public string SkillDataKey;
	}

	[MemoryPackable(GenerateType.Object)]
	[MemoryPackUnion(0, typeof(NormalAttackSkillActionDAO))]
	[MemoryPackUnion(1, typeof(TimelineSkillActionBaseDAO))]
	[MemoryPackUnion(2, typeof(TimelineSkillActionDAO))]
	[MemoryPackUnion(3, typeof(BundledTimelineActionDAO))]
	public abstract class NewSkillActionDAO : SkillLogicDAO, IMemoryPackFormatterRegister
	{
		public int Range;
		public AreaEntityDAO Area;
		public AuraEntityDAO Aura;
		public ProjectileEntityDAO Projectile;
		public FixedFrameProjectileEntityDAO FixedProjectile;
		public SummonEntityDAO Summon;
		public RootMotionMoveBaseDAO RootMotion;
		public SkillEntityDAO MainEntity;
		public MX.Logic.Skills.EssentialCandidateRule Essential;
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

	[MemoryPackable(GenerateType.Object)]
	[MemoryPackUnion(1, typeof(TimelineSkillActionDAO))]
	[MemoryPackUnion(2, typeof(BundledTimelineActionDAO))]
	public abstract class TimelineSkillActionBaseDAO : NewSkillActionDAO, IMemoryPackFormatterRegister
	{
		public int TimelineSteps;

		public override int Duration { get; }
	}

	[MemoryPackable(GenerateType.Object)]
	public class TimelineSkillActionDAO : TimelineSkillActionBaseDAO, IMemoryPackable<TimelineSkillActionDAO>
	{
		public int TrackCount;
	}

	[MemoryPackable(GenerateType.Object)]
	public class BundledTimelineActionDAO : TimelineSkillActionBaseDAO, IMemoryPackable<BundledTimelineActionDAO>
	{
		public TimelineSkillActionBaseDAO SubTimeline;
		public NewSkillActionDAO NestedAction;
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
		public string VisualDataKey;
		public List<ActionEffectDAO> ActionEffects;
		public BattleItemEffectCollection BattleItems;
		public List<string> Tags;
	}
}
