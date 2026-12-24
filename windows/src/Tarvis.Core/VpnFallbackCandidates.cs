using Tarvis.Protocol;

namespace Tarvis.Core;

/// <summary>Validates client-supplied local VPN fallback candidates at the service boundary.</summary>
public static class VpnFallbackCandidates
{
    public static void Validate(StartRequest preferred, IReadOnlyList<StartRequest> candidates)
    {
        ArgumentNullException.ThrowIfNull(preferred);
        ArgumentNullException.ThrowIfNull(candidates);
        if (candidates.Count > 2) throw new ArgumentException("At most two fallback profiles are allowed", nameof(candidates));
        if (candidates.Count == 0) return;
        if (preferred.Mode != "vpn" || preferred.ManagedProfile)
            throw new ArgumentException("Fallbacks require a local VPN preferred profile", nameof(preferred));

        var slots = new HashSet<int>();
        foreach (var candidate in candidates)
        {
            if (candidate == null || candidate.Slot == preferred.Slot || !slots.Add(candidate.Slot) ||
                candidate.Mode != "vpn" || candidate.ManagedProfile || candidate.ConfirmRemoteDisconnect ||
                !string.Equals(candidate.DeviceId, preferred.DeviceId, StringComparison.Ordinal))
                throw new ArgumentException("Invalid VPN fallback candidate", nameof(candidates));
            StartValidation.Validate(candidate);
        }
    }
}
