namespace Tarvis.Admin;

public sealed class DeployOperationTests
{
    [Fact]
    public void RuntimeBytes_ReturnsLinuxAmd64Executable()
    {
        byte[] bytes = DeployOperation.RuntimeBytes();

        Assert.True(bytes.Length >= 64);
        Assert.Equal(new byte[] { 0x7f, (byte)'E', (byte)'L', (byte)'F', 2, 1 }, bytes[..6]);
        Assert.Equal((byte)62, bytes[18]);
        Assert.Equal((byte)0, bytes[19]);
    }
}
