using Tarvis.Core;
using Tarvis.Protocol;
using Tarvis.Service;

namespace Tarvis.Core.Tests;

public sealed class VpnFallbackCoordinatorTests
{
    private static ProfileStore CreateStore()
    {
        var store = new ProfileStore();
        foreach (var profile in store.Profiles)
        {
            profile.Connection.Host = $"vpn{profile.Slot + 1}.example.com";
            profile.Connection.Password = "valid-test-password";
            profile.Mode = "vpn";
        }
        store.Validate();
        return store;
    }

    [Fact]
    public async Task UnexpectedTransportLossStartsVpn1OnlyOnceAndKeepsGenerationBound()
    {
        var store = CreateStore();
        var preferred = RuntimeSettings.CreateStart(store, 2);
        var fallbacks = new[] { RuntimeSettings.CreateStart(store, 0), RuntimeSettings.CreateStart(store, 1) };
        var coordinator = new VpnFallbackCoordinator();
        Assert.True(coordinator.Begin(10, preferred, fallbacks));
        StartRequest? started = null;
        Task<bool> Start(StartRequest value, CancellationToken _) { started = value; return Task.FromResult(true); }

        Assert.True(await coordinator.TryFailoverAsync(10, VpnFallbackFailure.TransportLost, 100, Start, default));
        Assert.Equal(0, started!.Slot);
        Assert.Equal(0, coordinator.Snapshot(10)!.ActiveSlot);
        Assert.False(await coordinator.TryFailoverAsync(9, VpnFallbackFailure.TransportLost, 200, Start, default));
    }

    [Fact]
    public async Task ConfirmedServerUnavailableStartsReservedVpn1()
    {
        var store = CreateStore();
        var coordinator = new VpnFallbackCoordinator();
        Assert.True(coordinator.Begin(23, RuntimeSettings.CreateStart(store, 2),
            [RuntimeSettings.CreateStart(store, 0)]));
        StartRequest? started = null;
        Task<bool> Start(StartRequest value, CancellationToken _) { started = value; return Task.FromResult(true); }

        Assert.True(await coordinator.TryFailoverAsync(23, VpnFallbackFailure.ServerUnavailable, 100, Start, default));
        Assert.Equal(0, started!.Slot);
    }

    [Fact]
    public async Task FailedCandidateIsNotRepeatedAndNextConfiguredCandidateCanBeTried()
    {
        var store = CreateStore();
        var coordinator = new VpnFallbackCoordinator();
        Assert.True(coordinator.Begin(11, RuntimeSettings.CreateStart(store, 2),
            [RuntimeSettings.CreateStart(store, 0), RuntimeSettings.CreateStart(store, 1)]));
        var attempts = new List<int>();
        Task<bool> Start(StartRequest value, CancellationToken _) { attempts.Add(value.Slot); return Task.FromResult(false); }
        Assert.False(await coordinator.TryFailoverAsync(11, VpnFallbackFailure.TransportLost, 1, Start, default));
        Assert.False(await coordinator.TryFailoverAsync(11, VpnFallbackFailure.StartFailed, 30_001, Start, default));
        Assert.Equal(new[] { 0, 1 }, attempts);
    }

    [Fact]
    public async Task ConcurrentExitSignalsCannotStartTwoFallbackProfiles()
    {
        var store = CreateStore();
        var coordinator = new VpnFallbackCoordinator();
        Assert.True(coordinator.Begin(15, RuntimeSettings.CreateStart(store, 2),
            [RuntimeSettings.CreateStart(store, 0), RuntimeSettings.CreateStart(store, 1)]));
        var release = new TaskCompletionSource<bool>(TaskCreationOptions.RunContinuationsAsynchronously);
        int calls = 0;
        Task<bool> Start(StartRequest value, CancellationToken token) { Interlocked.Increment(ref calls); return release.Task; }
        var first = coordinator.TryFailoverAsync(15, VpnFallbackFailure.TransportLost, 100, Start, default);
        await Task.Yield();
        var second = await coordinator.TryFailoverAsync(15, VpnFallbackFailure.TransportLost, 101, Start, default);
        Assert.False(second);
        Assert.Equal(1, calls);
        release.SetResult(true);
        Assert.True(await first);
    }

    [Fact]
    public async Task ManualOverrideDuringPendingStartPreventsLateCompletion()
    {
        var store = CreateStore();
        var coordinator = new VpnFallbackCoordinator();
        Assert.True(coordinator.Begin(17, RuntimeSettings.CreateStart(store, 2), [RuntimeSettings.CreateStart(store, 0)]));
        var started = new TaskCompletionSource<bool>(TaskCreationOptions.RunContinuationsAsynchronously);
        var release = new TaskCompletionSource<bool>(TaskCreationOptions.RunContinuationsAsynchronously);
        Task<bool> Start(StartRequest value, CancellationToken token) { started.TrySetResult(true); return release.Task; }
        var attempt = coordinator.TryFailoverAsync(17, VpnFallbackFailure.TransportLost, 100, Start, default);
        await started.Task;
        Assert.True(coordinator.SetManualOverride(17));
        release.SetResult(true);
        Assert.False(await attempt);
        Assert.Equal(2, coordinator.Snapshot(17)!.ActiveSlot);
    }

    [Fact]
    public async Task NonRetryableNetworkLossDoesNotStartFallback()
    {
        var store = CreateStore();
        var coordinator = new VpnFallbackCoordinator();
        Assert.True(coordinator.Begin(16, RuntimeSettings.CreateStart(store, 2), [RuntimeSettings.CreateStart(store, 0)]));
        bool called = false;
        Task<bool> Start(StartRequest value, CancellationToken token) { called = true; return Task.FromResult(true); }
        Assert.False(await coordinator.TryFailoverAsync(16, VpnFallbackFailure.NetworkUnavailable, 100, Start, default));
        Assert.False(called);
    }

    [Fact]
    public async Task ManualOverridePreventsFurtherFailover()
    {
        var store = CreateStore();
        var coordinator = new VpnFallbackCoordinator();
        Assert.True(coordinator.Begin(12, RuntimeSettings.CreateStart(store, 2), [RuntimeSettings.CreateStart(store, 0)]));
        Assert.True(coordinator.SetManualOverride(12));
        bool called = false;
        Task<bool> Start(StartRequest ignored, CancellationToken cancellationToken) { called = true; return Task.FromResult(true); }
        Assert.False(await coordinator.TryFailoverAsync(12, VpnFallbackFailure.TransportLost, 1, Start, default));
        Assert.False(called);
    }

    [Fact]
    public async Task FailedPreferredRecoveryHonorsRetryCooldown()
    {
        var store = CreateStore();
        var coordinator = new VpnFallbackCoordinator();
        Assert.True(coordinator.Begin(14, RuntimeSettings.CreateStart(store, 2), [RuntimeSettings.CreateStart(store, 0)]));
        Task<bool> Start(StartRequest ignored, CancellationToken cancellationToken) => Task.FromResult(true);
        Assert.True(await coordinator.TryFailoverAsync(14, VpnFallbackFailure.TransportLost, 100, Start, default));
        int attempts = 0;
        Task<bool> Fail(StartRequest ignored, CancellationToken cancellationToken) { attempts++; return Task.FromResult(false); }
        Assert.False(await coordinator.TryRecoverPreferredAsync(14, true, 1_000, 61_000, Fail, default));
        Assert.False(await coordinator.TryRecoverPreferredAsync(14, true, 1_000, 70_000, Fail, default));
        Assert.Equal(1, attempts);
        Task<bool> Recover(StartRequest ignored, CancellationToken cancellationToken) { attempts++; return Task.FromResult(true); }
        Assert.True(await coordinator.TryRecoverPreferredAsync(14, true, 1_000, 91_000, Recover, default));
        Assert.Equal(2, attempts);
    }

    [Fact]
    public async Task EndingAnOlderGenerationCannotClearNewSessionCandidates()
    {
        var store = CreateStore();
        var coordinator = new VpnFallbackCoordinator();
        Assert.True(coordinator.Begin(20, RuntimeSettings.CreateStart(store, 2),
            [RuntimeSettings.CreateStart(store, 0)]));
        Assert.True(coordinator.Begin(21, RuntimeSettings.CreateStart(store, 2),
            [RuntimeSettings.CreateStart(store, 1)]));

        Assert.False(coordinator.End(20));
        StartRequest? started = null;
        Task<bool> Start(StartRequest value, CancellationToken _) { started = value; return Task.FromResult(true); }

        Assert.True(await coordinator.TryFailoverAsync(21, VpnFallbackFailure.TransportLost, 100, Start, default));
        Assert.Equal(1, started!.Slot);
    }

    [Fact]
    public async Task PreferredProfileIsRecoveredOnlyAfterStabilityWindow()
    {
        var store = CreateStore();
        var coordinator = new VpnFallbackCoordinator();
        Assert.True(coordinator.Begin(13, RuntimeSettings.CreateStart(store, 2), [RuntimeSettings.CreateStart(store, 0)]));
        Task<bool> Start(StartRequest ignored, CancellationToken cancellationToken) => Task.FromResult(true);
        Assert.True(await coordinator.TryFailoverAsync(13, VpnFallbackFailure.TransportLost, 100, Start, default));
        StartRequest? recovered = null;
        Task<bool> Recover(StartRequest value, CancellationToken _) { recovered = value; return Task.FromResult(true); }
        Assert.False(await coordinator.TryRecoverPreferredAsync(13, true, 1_000, 30_000, Recover, default));
        Assert.True(await coordinator.TryRecoverPreferredAsync(13, true, 1_000, 61_000, Recover, default));
        Assert.Equal(2, recovered!.Slot);
    }
}
