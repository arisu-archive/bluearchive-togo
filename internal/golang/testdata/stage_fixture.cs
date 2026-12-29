using System;
using System.Collections.Generic;
using System.Collections.ObjectModel;
using MemoryPack;

namespace MX.Other
{
	public enum ParentScopeTag : byte
	{
		Wrong = 9
	}
}

namespace MX.Logic
{
	public enum ParentScopeTag : byte
	{
		None = 0,
		Active = 3
	}
}

namespace MX.Logic.Battles
{
	public enum PrivateTag : byte
	{
		None = 0,
		Primary = 7
	}

	public enum ComputedOnlyKind
	{
		Unused = 0,
		Derived = 1
	}

	[MemoryPackable(GenerateType.Object)]
	public struct Key : IMemoryPackable<Key>
	{
		private PrivateTag tag;
		private long id;
		private short rank;

		public ComputedOnlyKind Kind { get; }
	}

	[MemoryPackable(GenerateType.Object)]
	public struct EnclosingScopeKey : IMemoryPackable<EnclosingScopeKey>
	{
		private ParentScopeTag tag;
		private long id;
		private short rank;

		public ComputedOnlyKind Kind { get; }
	}

	[MemoryPackable(GenerateType.Object)]
	public struct IgnoredUnmanagedStruct : IMemoryPackable<IgnoredUnmanagedStruct>
	{
		public int First;
		[MemoryPackIgnore]
		public int Hidden;
		public int Last;
	}

	[MemoryPackable(GenerateType.Object)]
	public struct OrderedUnmanagedStruct : IMemoryPackable<OrderedUnmanagedStruct>
	{
		[MemoryPackOrder(1)]
		public int First;
		[MemoryPackOrder(0)]
		public int Second;
	}

	public abstract class OpaqueShape : UnresolvedExternalBase
	{
		public UnresolvedExternalMember BadMember;
	}

	public interface OpaqueContract : UnresolvedExternalBase
	{
		UnresolvedExternalMember BadProp { get; }
	}

	public interface IPureImplementedContract
	{
		int EntityId { get; }
	}

	[MemoryPackable(GenerateType.Collection)]
	public class OpaqueShapeBag : Collection<OpaqueShape>
	{
	}

	public abstract class PlainAbstractEntity
	{
		public int EntityId;
	}

	[MemoryPackable(GenerateType.Object)]
	public class ConcreteSpawnPoint : PlainAbstractEntity, IPureImplementedContract
	{
		public float Weight;
	}

	[MemoryPackable(GenerateType.Object)]
	public class StageSaveFixture : IMemoryPackable<StageSaveFixture>
	{
		public Key PrimaryKey;
		public Key? OptionalKey;
		public Key? NullKey;
		public IgnoredUnmanagedStruct IgnoredUnmanaged;
		public OrderedUnmanagedStruct OrderedUnmanaged;
		public EnclosingScopeKey EnclosingKey;
		public List<OpaqueShape> NullShapes;
		public OpaqueShape[] EmptyShapes;
		public Dictionary<int, OpaqueContract> EmptyContracts;
		public OpaqueShapeBag EmptyBag;
		public ConcreteSpawnPoint Spawn;
		public int Sentinel;
	}
}
