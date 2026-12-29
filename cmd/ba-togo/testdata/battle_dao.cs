using MemoryPack;

namespace MX.GameData.DAO.Battle
{
    [MemoryPackable(GenerateType.Object)]
    public struct SampleStat : IMemoryPackable<SampleStat>
    {
        private int id;
        public int Power;
    }

    [MemoryPackable(GenerateType.Object)]
    [MemoryPackUnion(0, typeof(SampleHitDAO))]
    public abstract class SampleEffectDAO : IMemoryPackFormatterRegister
    {
        public int Level;
        public string GroupId;
    }

    [MemoryPackable(GenerateType.Object)]
    public class SampleHitDAO : SampleEffectDAO, IMemoryPackable<SampleHitDAO>
    {
        public SampleStat Stat;
        public int DamageRate;
    }
}
