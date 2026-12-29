namespace MX.Enums
{
	[Flags]
	public enum Permission : byte
	{
		None = 0,
		Read = 1,
		Write = 2
	}

	public enum DefaultEnum
	{
		Zero = 0,
		One = 1
	}

	public class BrokenMemberHolder
	{
		public int GoodBefore;
		public ??? broken syntax here === ;
		public string GoodAfter;
	}

	public class SurvivingNextClass
	{
		public long AccountId;
	}
}
