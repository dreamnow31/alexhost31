using Tarvis.Core;

namespace Tarvis.Core.Tests;

public sealed class VpnFallbackRuntimeStateTests
{
    private static VpnFallbackSession Session(long generation = 8, int preferred = 2, int? active = 2) =>
        new(generation, preferred, active, new HashSet<int>(), true);

    [Fact]
    public void BeginRejectsUnconfirmedOrInvalidRuntimeState()
    {
        var state = new VpnFallbackRuntimeState();
        Assert.False(state.Begin(Session(active: null), [0, 1, 2]));
        Assert.False(state.Begin(Session() with { Generation = 0 }, [0, 1, 2]));
        Assert.False(state.Begin(Session(), [0, 1]));
    }

    [Fact]
    public void BeginRejectsConfiguredAndAttemptedSlotsOutsideTheProfileSet()
    {
        var state = new VpnFallbackRuntimeState();
        Assert.False(state.Begin(Session(), [-1, 0, 1, 2]));
        Assert.False(state.Begin(Session(), [0, 1, 2, 3]));
        Assert.False(state.Begin(Session() with { AttemptedSlots = new HashSet<int> { 1 } }, [0, 2]));
    }

    [Fact]
    public void BeginRejectsEmptyConfiguredProfileSet()
    {
        var state = new VpnFallbackRuntimeState();
        Assert.False(state.Begin(Session(), []));
    }

    [Fact]
    public void FallbackAttemptIsReservedUntilSerializedOperationCompletes()
    {
        var state = new VpnFallbackRuntimeState();
        Assert.True(state.Begin(Session(), [0, 1, 2]));

        Assert.Equal(VpnFallbackDecision.Start(0),
            state.Next(8, VpnFallbackFailure.TransportLost, 100_000));
        Assert.Equal(VpnFallbackDecision.None,
            state.Next(8, VpnFallbackFailure.StartFailed, 100_001));

        Assert.True(state.CompleteAttempt(8, 0, connected: false));
        Assert.Equal(VpnFallbackDecision.Start(1),
            state.Next(8, VpnFallbackFailure.StartFailed, 140_000));
    }

    [Fact]
    public void SuccessfulAttemptBecomesConfirmedActiveProfile()
    {
        var state = new VpnFallbackRuntimeState();
        Assert.True(state.Begin(Session(), [0, 1, 2]));
        Assert.Equal(VpnFallbackDecision.Start(0),
            state.Next(8, VpnFallbackFailure.TransportLost, 100_000));
        Assert.True(state.CompleteAttempt(8, 0, connected: true));

        Assert.Equal(0, state.Snapshot(8)!.ActiveSlot);
    }

    [Fact]
    public void StaleGenerationCannotCompleteOrCancelNewSession()
    {
        var state = new VpnFallbackRuntimeState();
        Assert.True(state.Begin(Session(generation: 9), [0, 1, 2]));
        Assert.False(state.CompleteAttempt(8, 0, connected: true));
        Assert.False(state.SetManualOverride(8));
        Assert.False(state.End(8));
        Assert.NotNull(state.Snapshot(9));
    }

    [Fact]
    public void ManualOverrideCancelsPendingFallbackAndPreventsFurtherSwitching()
    {
        var state = new VpnFallbackRuntimeState();
        Assert.True(state.Begin(Session(), [0, 1, 2]));
        Assert.Equal(VpnFallbackDecision.Start(0),
            state.Next(8, VpnFallbackFailure.TransportLost, 100_000));

        Assert.True(state.SetManualOverride(8));
        Assert.False(state.CompleteAttempt(8, 0, connected: true));
        Assert.Equal(VpnFallbackDecision.None,
            state.Next(8, VpnFallbackFailure.TransportLost, 140_000));
    }

    [Fact]
    public void EndRemovesStateAndRejectsLateCallbacks()
    {
        var state = new VpnFallbackRuntimeState();
        Assert.True(state.Begin(Session(), [0, 1, 2]));
        Assert.True(state.End(8));
        Assert.Null(state.Snapshot(8));
        Assert.False(state.End(8));
    }
}
