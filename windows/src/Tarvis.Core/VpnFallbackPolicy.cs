namespace Tarvis.Core;

public enum VpnFallbackFailure
{
    TransportLost, StartFailed, ServerUnavailable, UserDisconnect, AccessRevoked,
    NetworkUnavailable, TrustedNetwork, VpnConflict, UserInteractionRequired, SleepPaused
}

public sealed record VpnFallbackSession(
    long Generation,
    int PreferredSlot,
    int? ActiveSlot,
    IReadOnlySet<int> AttemptedSlots,
    bool AutomaticIntent,
    bool ManualOverride = false,
    long? LastAttemptElapsedMs = null,
    long RetryDelayMs = 30_000);

public sealed record VpnFallbackDecision(string Kind, int? Slot = null, long? RetryAtElapsedMs = null)
{
    public static VpnFallbackDecision None { get; } = new("none");
    public static VpnFallbackDecision Start(int slot) => new("start", slot);
    public static VpnFallbackDecision Recover(int slot) => new("recover_preferred", slot);
    public static VpnFallbackDecision Defer(long until) => new("defer", RetryAtElapsedMs: until);
}

public static class VpnFallbackPolicy
{
    public static bool IsConfirmedEndpointFailure(
        long interfaceReadyGeneration,
        long endpointUnavailableGeneration,
        long expectedGeneration) =>
        expectedGeneration > 0 &&
        interfaceReadyGeneration == expectedGeneration &&
        endpointUnavailableGeneration == expectedGeneration;

    private static readonly HashSet<VpnFallbackFailure> Retryable =
    [
        VpnFallbackFailure.TransportLost,
        VpnFallbackFailure.StartFailed,
        VpnFallbackFailure.ServerUnavailable
    ];

    public static VpnFallbackDecision Next(
        VpnFallbackSession session,
        VpnFallbackFailure failure,
        IEnumerable<int> configuredSlots,
        long nowElapsedMs,
        int profileCount = 3)
    {
        if (session is null || configuredSlots is null || session.AttemptedSlots is null ||
            profileCount <= 0 || nowElapsedMs < 0 || session.Generation < 0 ||
            !session.AutomaticIntent || session.ManualOverride ||
            session.PreferredSlot < 0 || session.PreferredSlot >= profileCount ||
            !Retryable.Contains(failure)) return VpnFallbackDecision.None;

        // A failover is only meaningful after a concrete profile was active.
        // A null slot represents an idle/unknown runtime and must fail closed.
        int? active = session.ActiveSlot;
        if (active is not int activeSlot || activeSlot < 0 || activeSlot >= profileCount)
            return VpnFallbackDecision.None;
        if (session.LastAttemptElapsedMs is < 0) return VpnFallbackDecision.None;
        var candidates = configuredSlots.Where(slot => slot >= 0 && slot < profileCount && slot != activeSlot).ToHashSet();
        if (candidates.Count == 0) return VpnFallbackDecision.None;

        if (session.LastAttemptElapsedMs is long last)
        {
            long delay = Math.Max(0, session.RetryDelayMs);
            long until = last > long.MaxValue - delay ? long.MaxValue : last + delay;
            if (nowElapsedMs < until) return VpnFallbackDecision.Defer(until);
        }

        var order = new List<int>();
        // VPN1 (slot 0) is the reserved fallback for any user profile.
        if (active != 0 && candidates.Contains(0)) order.Add(0);
        // If VPN1 failed, return to the user's preferred profile first.
        if (active == 0 && candidates.Contains(session.PreferredSlot) && !order.Contains(session.PreferredSlot))
            order.Add(session.PreferredSlot);
        foreach (int slot in candidates.Order()) if (!order.Contains(slot)) order.Add(slot);

        int? next = order.FirstOrDefault(slot => !session.AttemptedSlots.Contains(slot), -1);
        return next is int value && value >= 0 ? VpnFallbackDecision.Start(value) : VpnFallbackDecision.None;
    }

    public static VpnFallbackDecision RecoverPreferred(
        VpnFallbackSession session,
        IEnumerable<int> configuredSlots,
        bool preferredReady,
        long? preferredStableSinceElapsedMs,
        long nowElapsedMs,
        long stableForMs = 60_000)
    {
        if (session is null || configuredSlots is null || nowElapsedMs < 0 ||
            session.Generation < 0 || session.PreferredSlot < 0 ||
            !session.AutomaticIntent || session.ManualOverride)
            return VpnFallbackDecision.None;

        int preferred = session.PreferredSlot;
        if (!configuredSlots.Contains(preferred) || session.ActiveSlot == preferred ||
            !preferredReady || preferredStableSinceElapsedMs is not long since ||
            since < 0 || since > nowElapsedMs || nowElapsedMs - since < Math.Max(0, stableForMs))
            return VpnFallbackDecision.None;
        return VpnFallbackDecision.Recover(preferred);
    }
}
