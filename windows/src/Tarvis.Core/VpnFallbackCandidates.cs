using Tarvis.Protocol;

namespace Tarvis.Core;

/// <summary>
/// Validates fallback profiles received from the interactive client. The service
/// treats the pipe payload as untrusted even though the pipe ACL restricts callers.
/// </summary>
public static class VpnFallbackCandidates
{
    public const int MaximumCandidates = 2;
    public const int ProfileCount = 3;

    public static IReadOnlyList<StartRequest> Validate(StartRequest active,
        IReadOnlyList<StartRequest>? candidates)
    {
        ArgumentNullException.ThrowIfNull(active);
        if (candidates == null || candidates.Count == 0) return Array.Empty<StartRequest>();
        if (active.Mode != "vpn" || active.ManagedProfile ||
            active.Slot < 0 || active.Slot >= ProfileCount ||
            candidates.Count > MaximumCandidates)
            throw new ArgumentException("Invalid VPN fallback request");

        var slots = new HashSet<int> { active.Slot };
        var result = new List<StartRequest>(candidates.Count);
        foreach (var candidate in candidates)
        {
            if (candidate == null || candidate.Mode != "vpn" || candidate.ManagedProfile ||
                candidate.Slot < 0 || candidate.Slot >= ProfileCount ||
                candidate.DeviceId != active.DeviceId || !slots.Add(candidate.Slot))
                throw new ArgumentException("Invalid VPN fallback candidate");

            // Full connection validation is performed by TransportRuntime before
            // the candidate can be launched; this boundary validates ownership
            // and profile eligibility without starting or probing anything.
            result.Add(candidate);
        }
        return result.AsReadOnly();
    }
}
