package com.wdtt.plus

/**
 * Native WireGuard counters and the peer's last successful handshake.
 *
 * Handshake age is telemetry, not proof that a tunnel is broken: an idle peer can
 * legitimately have an old handshake when persistent keepalive is disabled.
 */
internal data class WireGuardPeerStatsSnapshot(
    val rxBytes: Long,
    val txBytes: Long,
    val latestHandshakeEpochMillis: Long,
)

internal enum class WireGuardPeerHandshakeState {
    NO_DATA,
    NO_HANDSHAKE,
    RECENT,
    STALE,
    INVALID,
}

internal fun classifyWireGuardPeerHandshake(
    snapshot: WireGuardPeerStatsSnapshot?,
    nowEpochMillis: Long,
    freshnessWindowMs: Long = DEFAULT_WIREGUARD_HANDSHAKE_FRESHNESS_MS,
): WireGuardPeerHandshakeState {
    if (snapshot == null) return WireGuardPeerHandshakeState.NO_DATA
    if (nowEpochMillis < 0L || freshnessWindowMs <= 0L ||
        snapshot.rxBytes < 0L || snapshot.txBytes < 0L ||
        snapshot.latestHandshakeEpochMillis < 0L ||
        snapshot.latestHandshakeEpochMillis > nowEpochMillis
    ) return WireGuardPeerHandshakeState.INVALID
    if (snapshot.latestHandshakeEpochMillis == 0L) {
        return WireGuardPeerHandshakeState.NO_HANDSHAKE
    }
    return if (nowEpochMillis - snapshot.latestHandshakeEpochMillis <= freshnessWindowMs) {
        WireGuardPeerHandshakeState.RECENT
    } else {
        WireGuardPeerHandshakeState.STALE
    }
}

internal const val DEFAULT_WIREGUARD_HANDSHAKE_FRESHNESS_MS = 180_000L
