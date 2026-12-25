using Tarvis.Core;

namespace Tarvis.Core.Tests;

public sealed class VpnFallbackPolicyTests
{
    private static VpnFallbackSession Session(int preferred = 2, int? active = 2,
        HashSet<int>? attempted = null, bool automatic = true, bool manualOverride = false,
        long? lastAttempt = null) =>
        new(4, preferred, active, attempted ?? [], automatic, manualOverride, lastAttempt);

    [Theory]
    [InlineData(12, 12, 12, true)]
    [InlineData(11, 12, 12, false)]
    [InlineData(12, 11, 12, false)]
    [InlineData(-1, 12, 12, false)]
    [InlineData(12, 12, 0, false)]
    public void EndpointFailureRequiresMatchingReadyAndFailureGeneration(
        long interfaceReady, long endpointUnavailable, long expected, bool expectedResult) =>
        Assert.Equal(expectedResult, VpnFallbackPolicy.IsConfirmedEndpointFailure(
            interfaceReady, endpointUnavailable, expected));

    [Fact]
    public void UserDisconnectAndManualOverrideNeverFailOver()
    {
        Assert.Equal(VpnFallbackDecision.None,
            VpnFallbackPolicy.Next(Session(), VpnFallbackFailure.UserDisconnect, [0, 1, 2], 90_000));
        Assert.Equal(VpnFallbackDecision.None,
            VpnFallbackPolicy.Next(Session(manualOverride: true), VpnFallbackFailure.TransportLost, [0, 1, 2], 90_000));
    }

    [Theory]
    [InlineData(VpnFallbackFailure.NetworkUnavailable)]
    [InlineData(VpnFallbackFailure.AccessRevoked)]
    [InlineData(VpnFallbackFailure.TrustedNetwork)]
    [InlineData(VpnFallbackFailure.VpnConflict)]
    [InlineData(VpnFallbackFailure.UserInteractionRequired)]
    [InlineData(VpnFallbackFailure.SleepPaused)]
    public void NonTransportConditionsDoNotSwitchProfiles(VpnFallbackFailure failure) =>
        Assert.Equal(VpnFallbackDecision.None, VpnFallbackPolicy.Next(Session(), failure, [0, 1, 2], 90_000));

    [Fact]
    public void UserProfileFailurePrefersReservedVpn1() =>
        Assert.Equal(VpnFallbackDecision.Start(0),
            VpnFallbackPolicy.Next(Session(), VpnFallbackFailure.TransportLost, [0, 1, 2], 90_000));

    [Fact]
    public void Vpn1FailureReturnsToPreferredThenOtherConfiguredProfiles()
    {
        Assert.Equal(VpnFallbackDecision.Start(2),
            VpnFallbackPolicy.Next(Session(active: 0), VpnFallbackFailure.ServerUnavailable, [0, 1, 2], 90_000));
        Assert.Equal(VpnFallbackDecision.Start(1),
            VpnFallbackPolicy.Next(Session(active: 0, attempted: [2]), VpnFallbackFailure.ServerUnavailable, [0, 1, 2], 90_000));
    }

    [Fact]
    public void AttemptsAreBoundedAndCooldownIsHonoured()
    {
        Assert.Equal(VpnFallbackDecision.Defer(40_000),
            VpnFallbackPolicy.Next(Session(attempted: [0, 1], lastAttempt: 10_000), VpnFallbackFailure.StartFailed, [0, 1, 2], 20_000));
        Assert.Equal(VpnFallbackDecision.None,
            VpnFallbackPolicy.Next(Session(attempted: [0, 1]), VpnFallbackFailure.StartFailed, [0, 1, 2], 50_000));
    }


    [Fact]
    public void MissingActiveProfileAndInvalidSessionDataFailClosed()
    {
        Assert.Equal(VpnFallbackDecision.None,
            VpnFallbackPolicy.Next(Session(active: null), VpnFallbackFailure.TransportLost, [0, 1, 2], 90_000));
        Assert.Equal(VpnFallbackDecision.None,
            VpnFallbackPolicy.Next(Session() with { Generation = -1 }, VpnFallbackFailure.TransportLost, [0, 1, 2], 90_000));
        Assert.Equal(VpnFallbackDecision.None,
            VpnFallbackPolicy.Next(Session(), VpnFallbackFailure.TransportLost, [0, 1, 2], -1));
        Assert.Equal(VpnFallbackDecision.None,
            VpnFallbackPolicy.Next(Session(), VpnFallbackFailure.TransportLost, [0, 1, 2], 90_000, profileCount: 0));
    }

    [Fact]
    public void CooldownAdditionSaturatesInsteadOfOverflowing()
    {
        var session = Session(lastAttempt: long.MaxValue - 5) with { RetryDelayMs = 30 };
        Assert.Equal(VpnFallbackDecision.Defer(long.MaxValue),
            VpnFallbackPolicy.Next(session, VpnFallbackFailure.StartFailed, [0, 1, 2], long.MaxValue - 1));
    }

    [Fact]
    public void NegativePreferredAvailabilityTimestampFailsClosed()
    {
        Assert.Equal(VpnFallbackDecision.None,
            VpnFallbackPolicy.RecoverPreferred(Session(active: 0), [0, 2], true, -1, 70_000));
    }

    [Fact]
    public void PreferredRecoveryRequiresStableAvailabilityAndAutomaticIntent()
    {
        var session = Session(active: 0);
        Assert.Equal(VpnFallbackDecision.None,
            VpnFallbackPolicy.RecoverPreferred(session, [0, 2], true, 10_000, 69_999));
        Assert.Equal(VpnFallbackDecision.Recover(2),
            VpnFallbackPolicy.RecoverPreferred(session, [0, 2], true, 10_000, 70_000));
        Assert.Equal(VpnFallbackDecision.None,
            VpnFallbackPolicy.RecoverPreferred(Session(active: 0, manualOverride: true), [0, 2], true, 10_000, 70_000));
    }
}
