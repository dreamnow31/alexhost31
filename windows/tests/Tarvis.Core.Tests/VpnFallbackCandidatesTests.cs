using Tarvis.Protocol;

namespace Tarvis.Core.Tests;

public sealed class VpnFallbackCandidatesTests
{
    private static ProfileStore Store()
    {
        var store = new ProfileStore();
        foreach (var profile in store.Profiles)
        {
            profile.Connection.Host = $"vpn{profile.Slot + 1}.example.com";
            profile.Connection.Password = "valid-test-password";
            profile.Mode = "vpn";
            profile.VkTeams = true;
        }
        store.Validate();
        return store;
    }

    [Fact]
    public void AcceptsAtMostTwoCompleteLocalVpnProfilesFromSameDevice()
    {
        var store = Store();
        var preferred = RuntimeSettings.CreateStart(store, 2);
        var fallbacks = new[] { RuntimeSettings.CreateStart(store, 0), RuntimeSettings.CreateStart(store, 1) };
        VpnFallbackCandidates.Validate(preferred, fallbacks);
    }

    [Fact]
    public void RejectsMoreThanTwoCandidates()
    {
        var store = Store();
        var preferred = RuntimeSettings.CreateStart(store, 0);
        var candidates = new[] { RuntimeSettings.CreateStart(store, 1), RuntimeSettings.CreateStart(store, 2), RuntimeSettings.CreateStart(store, 1) };
        Assert.Throws<ArgumentException>(() => VpnFallbackCandidates.Validate(preferred, candidates));
    }

    [Fact]
    public void RejectsDuplicateAndPreferredSlots()
    {
        var store = Store();
        var preferred = RuntimeSettings.CreateStart(store, 0);
        Assert.Throws<ArgumentException>(() => VpnFallbackCandidates.Validate(preferred, [RuntimeSettings.CreateStart(store, 0)]));
        Assert.Throws<ArgumentException>(() => VpnFallbackCandidates.Validate(preferred,
            [RuntimeSettings.CreateStart(store, 1), RuntimeSettings.CreateStart(store, 1)]));
    }

    [Fact]
    public void RejectsManagedNonVpnForeignDeviceAndRemoteConfirmationCandidates()
    {
        var store = Store();
        var preferred = RuntimeSettings.CreateStart(store, 2);
        var managed = RuntimeSettings.CreateStart(store, 0); managed.ManagedProfile = true;
        var nonVpn = RuntimeSettings.CreateStart(store, 0); nonVpn.Mode = "http";
        var foreign = RuntimeSettings.CreateStart(store, 0); foreign.DeviceId = Guid.NewGuid().ToString("D");
        var confirmed = RuntimeSettings.CreateStart(store, 0); confirmed.ConfirmRemoteDisconnect = true;
        foreach (var invalid in new[] { managed, nonVpn, foreign, confirmed })
            Assert.Throws<ArgumentException>(() => VpnFallbackCandidates.Validate(preferred, [invalid]));
    }
}
