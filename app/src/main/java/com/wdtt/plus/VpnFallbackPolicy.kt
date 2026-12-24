package com.wdtt.plus

/** Only a confirmed automatic session may enter failover; user stops are terminal. */
internal enum class VpnFallbackFailure {
    TRANSPORT_LOST,
    START_FAILED,
    SERVER_UNAVAILABLE,
    USER_DISCONNECT,
    ACCESS_REVOKED,
    NETWORK_UNAVAILABLE,
    TRUSTED_NETWORK,
    VPN_CONFLICT,
    USER_INTERACTION_REQUIRED,
    SLEEP_PAUSED,
}

internal data class VpnFallbackSession(
    val generation: Long,
    val preferredSlot: Int,
    val activeSlot: Int?,
    val attemptedSlots: Set<Int> = emptySet(),
    val automaticIntent: Boolean = false,
    val manualOverride: Boolean = false,
    val lastAttemptElapsedMs: Long? = null,
    val retryDelayMs: Long = 30_000L,
)

internal sealed interface VpnFallbackDecision {
    data class Start(val slot: Int) : VpnFallbackDecision
    data class RecoverPreferred(val slot: Int) : VpnFallbackDecision
    data class DeferUntil(val elapsedMs: Long) : VpnFallbackDecision
    data object NoAction : VpnFallbackDecision
}

internal fun nextVpnFallback(
    session: VpnFallbackSession,
    failure: VpnFallbackFailure,
    configuredSlots: Set<Int>,
    profileCount: Int = VPN_PROFILE_COUNT,
    nowElapsedMs: Long,
): VpnFallbackDecision {
    if (profileCount <= 0 || nowElapsedMs < 0L || session.generation < 0L ||
        !session.automaticIntent || session.manualOverride ||
        session.preferredSlot !in 0 until profileCount ||
        failure !in setOf(
            VpnFallbackFailure.TRANSPORT_LOST,
            VpnFallbackFailure.START_FAILED,
            VpnFallbackFailure.SERVER_UNAVAILABLE,
        )
    ) return VpnFallbackDecision.NoAction

    // Fail closed when there is no concrete active profile to replace.
    val active = session.activeSlot ?: return VpnFallbackDecision.NoAction
    if (active !in 0 until profileCount) return VpnFallbackDecision.NoAction
    val candidates = configuredSlots.filter { it in 0 until profileCount && it != active }.toSet()
    if (candidates.isEmpty()) return VpnFallbackDecision.NoAction

    val lastAttempt = session.lastAttemptElapsedMs
    if (lastAttempt != null) {
        if (lastAttempt < 0L) return VpnFallbackDecision.NoAction
        val delayMs = session.retryDelayMs.coerceAtLeast(0L)
        val retryAt = if (lastAttempt > Long.MAX_VALUE - delayMs) Long.MAX_VALUE else lastAttempt + delayMs
        if (nowElapsedMs < retryAt) return VpnFallbackDecision.DeferUntil(retryAt)
    }

    val order = buildList {
        // VPN1 (slot 0) is the reserved fallback for any user profile.
        if (active != 0 && 0 in candidates) add(0)
        // If VPN1 failed, return to the user's preferred profile first.
        if (active == 0 && session.preferredSlot in candidates) add(session.preferredSlot)
        // Continue through the remaining configured profiles in stable slot order.
        candidates.sorted().forEach { if (it !in this) add(it) }
    }
    val next = order.firstOrNull { it !in session.attemptedSlots } ?: return VpnFallbackDecision.NoAction
    return VpnFallbackDecision.Start(next)
}

internal fun recoverPreferredVpnProfile(
    session: VpnFallbackSession,
    configuredSlots: Set<Int>,
    preferredReady: Boolean,
    preferredStableSinceElapsedMs: Long?,
    nowElapsedMs: Long,
    stableForMs: Long = 60_000L,
): VpnFallbackDecision {
    if (nowElapsedMs < 0L || session.generation < 0L ||
        !session.automaticIntent || session.manualOverride
    ) return VpnFallbackDecision.NoAction
    val preferred = session.preferredSlot
    val stableSince = preferredStableSinceElapsedMs ?: return VpnFallbackDecision.NoAction
    if (preferred !in configuredSlots || session.activeSlot == preferred || !preferredReady ||
        stableSince < 0L || stableSince > nowElapsedMs ||
        nowElapsedMs - stableSince < stableForMs.coerceAtLeast(0L)
    ) return VpnFallbackDecision.NoAction
    return VpnFallbackDecision.RecoverPreferred(preferred)
}

/** Runtime gate: only a confirmed VPN session with a transport-loss reason may fail over. */
internal fun shouldAttemptVpnFallback(
    activeProfile: Int?,
    mode: String,
    stopReason: TunnelStopReason?,
    sessionConfirmed: Boolean,
    endpointHealthConfirmed: Boolean,
    networkAvailable: Boolean,
    stopRequested: Boolean,
    paused: Boolean,
    trustedWifiWaiting: Boolean,
    captchaActive: Boolean,
    vpnSlotYieldRequested: Boolean,
): Boolean =
    activeProfile != null &&
        activeProfile in 0 until VPN_PROFILE_COUNT &&
        normalizeTunnelMode(mode) == TUNNEL_MODE_VPN &&
        stopReason in setOf(TunnelStopReason.TransportLost, TunnelStopReason.StartFailed) &&
        sessionConfirmed &&
        networkAvailable &&
        !stopRequested &&
        !paused &&
        !trustedWifiWaiting &&
        !captchaActive &&
        !vpnSlotYieldRequested



/** Runtime gate for recovery to the preferred profile while a fallback tunnel is active. */
internal fun shouldRunPreferredVpnRecovery(
    activeProfile: Int?,
    preferredProfile: Int?,
    mode: String,
    tunnelRunning: Boolean,
    sessionConfirmed: Boolean,
    endpointHealthConfirmed: Boolean,
    networkAvailable: Boolean,
    stopRequested: Boolean,
    paused: Boolean,
    trustedWifiWaiting: Boolean,
    captchaActive: Boolean,
    vpnSlotYieldRequested: Boolean,
): Boolean =
    activeProfile != null &&
        preferredProfile != null &&
        activeProfile in 0 until VPN_PROFILE_COUNT &&
        preferredProfile in 0 until VPN_PROFILE_COUNT &&
        activeProfile != preferredProfile &&
        normalizeTunnelMode(mode) == TUNNEL_MODE_VPN &&
        tunnelRunning &&
        sessionConfirmed &&
        endpointHealthConfirmed &&
        networkAvailable &&
        !stopRequested &&
        !paused &&
        !trustedWifiWaiting &&
        !captchaActive &&
        !vpnSlotYieldRequested

/** Claims at most one automatic attempt per profile and confirmed session generation. */
internal class VpnFallbackAttemptGate {
    private var currentGeneration: Long = -1L
    private val attemptedProfiles = linkedSetOf<Int>()

    @Synchronized
    fun claim(generation: Long, profile: Int): Boolean {
        if (generation <= 0L || profile !in 0 until VPN_PROFILE_COUNT || generation < currentGeneration) {
            return false
        }
        if (generation > currentGeneration) {
            currentGeneration = generation
            attemptedProfiles.clear()
        }
        return attemptedProfiles.add(profile)
    }

    @Synchronized
    fun attemptedProfiles(generation: Long): Set<Int> =
        if (generation == currentGeneration) attemptedProfiles.toSet() else emptySet()

    @Synchronized
    fun attempted(generation: Long, profile: Int): Boolean =
        generation == currentGeneration && profile in attemptedProfiles
}
