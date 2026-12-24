using Tarvis.Core;
using Tarvis.Protocol;

namespace Tarvis.Core.Tests;

public sealed class VpnFallbackCandidatesTests
{
    private static StartRequest Profile(int slot, string mode = "vpn", bool managed = false) =>
        new() { Slot = slot, Mode = mode, ManagedProfile = managed, DeviceId = "device-1" };

    [Fact]
    public void EmptyCandidatesAreAValidNoFallbackRequest()
    {
        Assert.Empty(VpnFallbackCandidates.Validate(Profile(2), null));
        Assert.Empty(VpnFallbackCandidates.Validate(Profile(2), []));
    }

    [Fact]
    public void AcceptsAtMostTwoDistinctNonManagedVpnProfiles()
    {
        var result = VpnFallbackCandidates.Validate(Profile(2), [Profile(0), Profile(1)]);
        Assert.Equal(new[] { 0, 1 }, result.Select(value => value.Slot));
    }

    [Fact]
    public void RejectsCandidatesForNonVpnOrManagedActiveProfile()
    {
        Assert.Throws<ArgumentException>(() =>
            VpnFallbackCandidates.Validate(Profile(2, mode: "socks5"), [Profile(0)]));
        Assert.Throws<ArgumentException>(() =>
            VpnFallbackCandidates.Validate(Profile(2, managed: true), [Profile(0)]));
    }

    [Fact]
    public void RejectsManagedNonVpnDuplicateAndActiveSlotCandidates()
    {
        Assert.Throws<ArgumentException>(() =>
            VpnFallbackCandidates.Validate(Profile(2), [Profile(0, managed: true)]));
        Assert.Throws<ArgumentException>(() =>
            VpnFallbackCandidates.Validate(Profile(2), [Profile(0, mode: "socks5")]));
        Assert.Throws<ArgumentException>(() =>
            VpnFallbackCandidates.Validate(Profile(2), [Profile(0), Profile(0)]));
        Assert.Throws<ArgumentException>(() =>
            VpnFallbackCandidates.Validate(Profile(2), [Profile(2)]));
    }

    [Fact]
    public void RejectsOutOfRangeSlotsAndTooManyCandidates()
    {
        Assert.Throws<ArgumentException>(() =>
            VpnFallbackCandidates.Validate(Profile(2), [Profile(3)]));
        Assert.Throws<ArgumentException>(() =>
            VpnFallbackCandidates.Validate(Profile(2), [Profile(0), Profile(1), Profile(2)]));
    }

    [Fact]
    public void RejectsCandidatesBelongingToAnotherDevice()
    {
        var other = Profile(0);
        other.DeviceId = "different-device";
        Assert.Throws<ArgumentException>(() =>
            VpnFallbackCandidates.Validate(Profile(2), [other]));
    }
}
