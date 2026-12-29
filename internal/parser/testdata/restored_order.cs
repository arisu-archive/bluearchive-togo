namespace MX.Order
{
	[MemoryPackable(GenerateType.Object)]
	public class RestoredClass
	{
		public string UIPath { get; } // wire-order: verified
		public string PrefabPath;
		public bool Flag;
	}

	[MemoryPackable(GenerateType.Object)]
	public struct DiffableRule
	{
		public int SortCriteria; // 0x0
		public bool Reindexing; // 0x4
		public int AllowedCount; // 0x8

		public bool IsValid { get; } // 0x089EB5DC-0x089EB5EC
		public bool RandomSelect { get; } // 0x089EB7A8-0x089EB7B8

		public bool ShouldSerializeReindexing(); // 0x089EB5EC-0x089EB680
		public bool ShouldSerializeAllowedCount(); // 0x089EB680-0x089EB7A8
	}

	[MemoryPackable(GenerateType.Object)]
	public struct AlreadyRestoredRule
	{
		public bool IsValid { get; } // wire-order: verified
		public int SortCriteria; // 0x0
		public bool Reindexing; // 0x4
		public int AllowedCount; // 0x8
		public bool RandomSelect { get; } // 0x089EB7A8-0x089EB7B8

		public bool ShouldSerializeReindexing(); // 0x089EB5EC-0x089EB680
		public bool ShouldSerializeAllowedCount(); // 0x089EB680-0x089EB7A8
	}
}
