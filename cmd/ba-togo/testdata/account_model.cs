namespace MX.NetworkProtocol
{
    public enum Mode
    {
        None = 0,
        Active = 1
    }

    public class AccountInfo
    {
        public long UserId { get; set; }
        public string Nickname { get; set; }
        public Mode Mode { get; set; }
    }
}
