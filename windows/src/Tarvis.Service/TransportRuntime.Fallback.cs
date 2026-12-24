using System.Runtime.CompilerServices;
using Tarvis.Core;
using Tarvis.Protocol;

namespace Tarvis.Service;

internal sealed partial class TransportRuntime
{
    private sealed class FallbackCandidateSet(IReadOnlyList<StartRequest> candidates)
    {
        public IReadOnlyList<StartRequest> Candidates { get; } = candidates;
        public HashSet<int> AttemptedSlots { get; } = [];
    }

    private readonly ConditionalWeakTable<StartRequest, FallbackCandidateSet> fallbackCandidateSets = new();

    internal void AttachFallbackCandidates(StartRequest active, IReadOnlyList<StartRequest> candidates)
    {
        ArgumentNullException.ThrowIfNull(active);
        ArgumentNullException.ThrowIfNull(candidates);
        if (candidates.Count == 0) return;

        fallbackCandidateSets.Remove(active);
        var set = new FallbackCandidateSet(candidates.ToArray());
        set.AttemptedSlots.Add(active.Slot);
        fallbackCandidateSets.Add(active, set);
    }

    // Called only while the runtime gate is held and after an established VPN
    // process exits unexpectedly. Explicit errors, user interaction, network
    // loss, trusted Wi-Fi, and manual disconnect paths never enter this method.
    private async Task<bool> TryStartFallbackAfterUnexpectedExitAsync(long failedGeneration)
    {
        StartRequest? active = desired;
        if (active == null || generation != failedGeneration || process is not { HasExited: true } ||
            checkingHashes || state != "vpn_ready" || readyState != "vpn_ready" ||
            active.Mode != "vpn" || !fallbackCandidateSets.TryGetValue(active, out var set) ||
            sleeping || !networkLifecycle.Available)
            return false;

        Underlay? network = selectUnderlay();
        if (network == null || IsTrusted(active, network) || remoteManagementActive())
            return false;
        if (VpnCoexistence.RequiresExclusiveRouting(active.Routing) && otherVpnActive(vpnInterfaceIndex))
            return false;

        foreach (var candidate in set.Candidates)
        {
            if (!set.AttemptedSlots.Add(candidate.Slot)) continue;
            if (candidate.Mode != "vpn" || candidate.ManagedProfile ||
                VpnSharingPolicy.Enabled(candidate) || VpnSharingPolicy.Mobile(candidate))
                continue;

            try
            {
                StartValidation.Validate(candidate);
                network = selectUnderlay();
                if (network == null || sleeping || IsTrusted(candidate, network) ||
                    remoteManagementActive() ||
                    VpnCoexistence.RequiresExclusiveRouting(candidate.Routing) && otherVpnActive(vpnInterfaceIndex))
                    return false;

                sharing.Preflight(candidate, network);
                await StopChildAsync();
                lock (stateLock)
                {
                    desired = candidate;
                    trusted.Reset();
                    lastSlot = candidate.Slot;
                    lastVkAuthorized = candidate.VkAuthorized;
                    lastVkTeams = candidate.VkTeams;
                    teamsIssues.Clear();
                    startedAt = 0;
                    runtimeVersion = transportPath = "";
                    pathSamples.Reset();
                }
                underlay = network;
                networkLifecycle = new();
                networkLifecycle.Update(false, true);
                fallbackCandidateSets.Remove(candidate);
                fallbackCandidateSets.Add(candidate, set);
                Event("connecting", $"Основной VPN завершился. Пробуем резервный профиль {candidate.Slot + 1}.");
                await LaunchAsync(candidate, network, CancellationToken.None);
                return true;
            }
            catch (Exception error) when (error is not OperationCanceledException)
            {
                await StopChildAsync();
                Event(null, $"Резервный профиль {candidate.Slot + 1} не запустился. Проверяем следующий.", "warning");
            }
        }
        return false;
    }
}
