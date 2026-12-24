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
    if (!session.automaticIntent || session.manualOverride ||
        session.preferredSlot !in 0 until profileCount ||
        failure !in setOf(
            VpnFallbackFailure.TRANSPORT_LOST,
            VpnFallbackFailure.START_FAILED,
            VpnFallbackFailure.SERVER_UNAVAILABLE,
        )
    ) return VpnFallbackDecision.NoAction

    val active = session.activeSlot
    if (active != null && active !in 0 until profileCount) return VpnFallbackDecision.NoAction
    val candidates = configuredSlots.filter { it in 0 until profileCount && it != active }.toSet()
    if (candidates.isEmpty()) return VpnFallbackDecision.NoAction

    val lastAttempt = session.lastAttemptElapsedMs
    if (lastAttempt != null && nowElapsedMs < lastAttempt + session.retryDelayMs.coerceAtLeast(0L)) {
        return VpnFallbackDecision.DeferUntil(lastAttempt + session.retryDelayMs.coerceAtLeast(0L))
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
    val preferred = session.preferredSlot
    if (!session.automaticIntent || session.manualOverride || preferred !in configuredSlots ||
        session.activeSlot == preferred || !preferredReady || preferredStableSinceElapsedMs == null ||
        preferredStableSinceElapsedMs > nowElapsedMs ||
        nowElapsedMs - preferredStableSinceElapsedMs < stableForMs.coerceAtLeast(0L)
    ) return VpnFallbackDecision.NoAction
    return VpnFallbackDecision.RecoverPreferred(preferred)
}
