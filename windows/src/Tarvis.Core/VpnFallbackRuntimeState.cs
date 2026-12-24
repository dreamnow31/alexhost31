namespace Tarvis.Core;

/// <summary>
/// Serializes Windows fallback decisions for one runtime generation. The service
/// must call CompleteAttempt only after the serialized stop/start operation ends.
/// This class never starts a tunnel and never overrides a manual disconnect.
/// </summary>
public sealed class VpnFallbackRuntimeState
{
    private readonly object sync = new();
    private VpnFallbackSession? session;
    private HashSet<int> configuredSlots = [];
    private int profileCount;
    private int? pendingSlot;

    public bool Begin(VpnFallbackSession value, IEnumerable<int> slots, int count = 3)
    {
        ArgumentNullException.ThrowIfNull(value);
        ArgumentNullException.ThrowIfNull(slots);
        var configured = slots.ToHashSet();
        if (value.Generation <= 0 || count <= 0 || configured.Count == 0 ||
            configured.Any(slot => slot < 0 || slot >= count) ||
            value.PreferredSlot < 0 || value.PreferredSlot >= count ||
            value.ActiveSlot is not int active || active < 0 || active >= count ||
            !configured.Contains(value.PreferredSlot) || !configured.Contains(active) ||
            value.AttemptedSlots is null ||
            value.AttemptedSlots.Any(slot => slot < 0 || slot >= count || !configured.Contains(slot)) ||
            value.LastAttemptElapsedMs is < 0 || value.RetryDelayMs < 0)
            return false;

        lock (sync)
        {
            session = value with { AttemptedSlots = value.AttemptedSlots.ToHashSet() };
            configuredSlots = configured;
            profileCount = count;
            pendingSlot = null;
            return true;
        }
    }

    public VpnFallbackSession? Snapshot(long expectedGeneration)
    {
        lock (sync)
        {
            if (session is null || session.Generation != expectedGeneration) return null;
            return session with { AttemptedSlots = session.AttemptedSlots.ToHashSet() };
        }
    }

    public VpnFallbackDecision Next(long expectedGeneration, VpnFallbackFailure failure, long nowElapsedMs)
    {
        lock (sync)
        {
            if (session is null || session.Generation != expectedGeneration || pendingSlot != null)
                return VpnFallbackDecision.None;

            var decision = VpnFallbackPolicy.Next(session, failure, configuredSlots, nowElapsedMs, profileCount);
            if (decision.Kind == "start" && decision.Slot is int slot)
            {
                var attempted = session.AttemptedSlots.ToHashSet();
                attempted.Add(slot);
                session = session with { AttemptedSlots = attempted, LastAttemptElapsedMs = nowElapsedMs };
                pendingSlot = slot;
            }
            return decision;
        }
    }

    public VpnFallbackDecision RecoverPreferred(long expectedGeneration, bool preferredReady,
        long? preferredStableSinceElapsedMs, long nowElapsedMs, long stableForMs = 60_000)
    {
        lock (sync)
        {
            if (session is null || session.Generation != expectedGeneration || pendingSlot != null)
                return VpnFallbackDecision.None;

            if (session.LastAttemptElapsedMs is long last)
            {
                long delay = Math.Max(0, session.RetryDelayMs);
                long until = last > long.MaxValue - delay ? long.MaxValue : last + delay;
                if (nowElapsedMs < until) return VpnFallbackDecision.Defer(until);
            }
            var decision = VpnFallbackPolicy.RecoverPreferred(session, configuredSlots, preferredReady,
                preferredStableSinceElapsedMs, nowElapsedMs, stableForMs);
            if (decision.Kind == "recover_preferred" && decision.Slot is int slot)
            {
                pendingSlot = slot;
                session = session with { LastAttemptElapsedMs = nowElapsedMs };
            }
            return decision;
        }
    }

    public bool CompleteAttempt(long expectedGeneration, int slot, bool connected)
    {
        lock (sync)
        {
            if (session is null || session.Generation != expectedGeneration || pendingSlot != slot)
                return false;
            if (connected) session = session with { ActiveSlot = slot };
            pendingSlot = null;
            return true;
        }
    }

    public bool SetManualOverride(long expectedGeneration)
    {
        lock (sync)
        {
            if (session is null || session.Generation != expectedGeneration) return false;
            session = session with { AutomaticIntent = false, ManualOverride = true };
            pendingSlot = null;
            return true;
        }
    }

    public bool End(long expectedGeneration)
    {
        lock (sync)
        {
            if (session is null || session.Generation != expectedGeneration) return false;
            session = null;
            configuredSlots.Clear();
            pendingSlot = null;
            profileCount = 0;
            return true;
        }
    }
}
