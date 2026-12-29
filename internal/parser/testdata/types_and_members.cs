global using System;
using System.Collections.Generic;
using static System.Math;
using AliasType = MX.Common.Other;

namespace MX.Stage
{
	using MX.Inner;

	public interface IStageTarget
	{
		long Id { get; }
		string Label { get; set; }
	}

	[MemoryPackable(GenerateType.Object)]
	[MemoryPackUnion(1, typeof(Outer.Inner))]
	[MemoryPackUnion(2, typeof(MX.Stage.Outer_Deep))]
	[JsonConverter(typeof(MX.Converters.CustomJsonConverter))]
	public abstract class Outer : IStageTarget
	{
		public const int ConstVal = 99;
		public static readonly string StaticReadonly = "skip";
		private static int PrivateStatic = 1;
		public override string Overridden;

		public int First, Second;

		[JsonProperty("wire, \"quoted\"", NullValueHandling = NullValueHandling.Ignore, DefaultValueHandling = DefaultValueHandling.IgnoreAndPopulate)]
		[DefaultValue(-1)]
		private string secret;

		[JsonIgnore]
		public string IgnoredField;

		[MemoryPackIgnore]
		[MemoryPackOrder(3)]
		private long _AutoProp_k__BackingField;

		[MemoryPackInclude]
		[CustomByteFormatter]
		private int optedIn;

		public long AutoProp { get; set; }
		public long Id { get; }
		public string Label { get; set; }
		private int HiddenProp { get; set; }
		public static int StaticProp { get; set; }
		public override string OverrideProp { get; set; }

		[JsonProperty("prop, \"quoted\"", NullValueHandling = NullValueHandling.Ignore, DefaultValueHandling = DefaultValueHandling.IgnoreAndPopulate)]
		[DefaultValue("fallback")]
		private string AliasProp { get; set; }

		[MemoryPackInclude]
		private long IncludedProp { get; }

		[MemoryPackable(GenerateType.Object)]
		public class Inner
		{
			public string Name;

			public struct Leaf
			{
				private int rawId;
				public bool Active;
			}
		}
	}
}

namespace MX.Sibling
{
	using MX.SiblingOnly;

	public class SiblingRecord
	{
		public int Value { get; set; }
	}
}
