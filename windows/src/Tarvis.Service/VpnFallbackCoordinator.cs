using Tarvis.Core;
using Tarvis.Protocol;

namespace Tarvis.Service;

/// <summary>
/// Coordinates one-shot failover attempts for a single connected VPN generation.
/// The host supplies the serialized start callback; this type never starts a process itself.
/// </summary>
public sealed class VpnFallbackCoordinator
{
    private readonly VpnFallbackRuntimeState state = new();
    private readonly object sync = new();
    private Dictionary<int, StartRequest> candidates = [];

    public bool Begin(long generation, StartRequest preferredStart, IReadOnlyList<StartRequest> fallbackStarts)
    {
        ArgumentNullException.ThrowIfNull(preferredStart);
        ArgumentNullException.ThrowIfNull(fallbackStarts);
        VpnFallbackCandidates.Validate(preferredStart, fallbackStarts);
        if (preferredStart.Mode != "vpn" || preferredStart.ManagedProfile) return false;

        var all = new Dictionary<int, StartRequest> { [preferredStart.Slot] = preferredStart };
        foreach (var candidate in fallbackStarts) all.Add(candidate.Slot, candidate);
        var session = new VpnFallbackSession(generation, preferredStart.Slot, preferredStart.Slot,
            new HashSet<int> { preferredStart.Slot }, AutomaticIntent: true);
        lock (sync)
        {
            if (!state.Begin(session, all.Keys)) return false;
            candidates = all;
            return true;
        }
    }

    public async Task<bool> TryFailoverAsync(long generation, VpnFallbackFailure failure, long nowElapsedMs,
        Func<StartRequest, CancellationToken, Task<bool>> start, CancellationToken token)
    {
        ArgumentNullException.ThrowIfNull(start);
        VpnFallbackDecision decision;
        StartRequest? candidate;
        int slot;
        lock (sync)
        {
            decision = state.Next(generation, failure, nowElapsedMs);
            if (decision.Kind != "start" || decision.Slot is not int selectedSlot) return false;
            slot = selectedSlot;
            candidates.TryGetValue(slot, out candidate);
        }
        if (candidate == null) { state.CompleteAttempt(generation, slot, connected: false); return false; }
        bool connected;
        try { connected = await start(candidate, token).ConfigureAwait(false); }
        catch { state.CompleteAttempt(generation, slot, connected: false); throw; }
        bool completed = state.CompleteAttempt(generation, slot, connected);
        return connected && completed;
    }

    public async Task<bool> TryRecoverPreferredAsync(long generation, bool preferredReady,
        long? preferredStableSinceElapsedMs, long nowElapsedMs,
        Func<StartRequest, CancellationToken, Task<bool>> start, CancellationToken token,
        long stableForMs = 60_000)
    {
        ArgumentNullException.ThrowIfNull(start);
        VpnFallbackDecision decision;
        StartRequest? candidate;
        int slot;
        lock (sync)
        {
            decision = state.RecoverPreferred(generation, preferredReady, preferredStableSinceElapsedMs, nowElapsedMs, stableForMs);
            if (decision.Kind != "recover_preferred" || decision.Slot is not int selectedSlot) return false;
            slot = selectedSlot;
            candidates.TryGetValue(slot, out candidate);
        }
        if (candidate == null) { state.CompleteAttempt(generation, slot, connected: false); return false; }
        bool connected;
        try { connected = await start(candidate, token).ConfigureAwait(false); }
        catch { state.CompleteAttempt(generation, slot, connected: false); throw; }
        bool completed = state.CompleteAttempt(generation, slot, connected);
        return connected && completed;
    }

    public bool SetManualOverride(long generation) => state.SetManualOverride(generation);

    public bool End(long generation)
    {
        lock (sync)
        {
            bool ended = state.End(generation);
            if (ended) candidates.Clear();
            return ended;
        }
    }

    public VpnFallbackSession? Snapshot(long generation) => state.Snapshot(generation);
}
