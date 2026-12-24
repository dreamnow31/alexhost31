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
internal data class WireGuardPeerHealthPresentation(
    val status: String,
    val details: String,
)

/** Present native telemetry without treating an old idle handshake as a failed tunnel. */
internal fun presentWireGuardPeerHealth(
    snapshot: WireGuardPeerStatsSnapshot?,
    nowEpochMillis: Long,
): WireGuardPeerHealthPresentation {
    val state = classifyWireGuardPeerHandshake(snapshot, nowEpochMillis)
    if (snapshot == null) {
        return WireGuardPeerHealthPresentation(
            status = "Нет данных",
            details = "Нативная статистика WireGuard сейчас недоступна. Это не подтверждает отказ VPN.",
        )
    }
    val counters = "RX=" + snapshot.rxBytes + " байт; TX=" + snapshot.txBytes + " байт."
    val handshake = snapshot.latestHandshakeEpochMillis
    val age = if (handshake > 0L && nowEpochMillis >= handshake) {
        val seconds = (nowEpochMillis - handshake) / 1_000L
        if (seconds < 60L) seconds.toString() + " с назад" else (seconds / 60L).toString() + " мин назад"
    } else {
        "не зафиксирован"
    }
    return when (state) {
        WireGuardPeerHandshakeState.NO_DATA -> WireGuardPeerHealthPresentation("Нет данных", counters)
        WireGuardPeerHandshakeState.NO_HANDSHAKE ->
            WireGuardPeerHealthPresentation("Handshake ещё не зафиксирован", counters + " Последний handshake: " + age + ".")
        WireGuardPeerHandshakeState.RECENT ->
            WireGuardPeerHealthPresentation("Недавний handshake", counters + " Последний handshake: " + age + ".")
        WireGuardPeerHandshakeState.STALE ->
            WireGuardPeerHealthPresentation(
                "Устаревший handshake",
                counters + " Последний handshake: " + age + ". У старого handshake нет самостоятельного значения отказа: простаивающий peer может не обмениваться handshake.",
            )
        WireGuardPeerHandshakeState.INVALID ->
            WireGuardPeerHealthPresentation(
                "Некорректные данные",
                "Нативная статистика содержит отрицательные счётчики или невозможное время handshake; автоматические решения по ней запрещены.",
            )
    }
}
