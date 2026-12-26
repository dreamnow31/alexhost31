package com.wdtt.plus

internal const val MAX_PERIODIC_RESTART_MINUTES = 24 * 60

internal enum class BootRestoreMode(val storedValue: Int) {
    OFF(0), PREVIOUS(1), ALWAYS(2);
}

/** Legacy first-install gate retained for compatibility with the first-launch migration test. */
internal fun shouldAttemptFirstLaunchVpn(
    isLauncherLaunch: Boolean,
    isUpdatedInstall: Boolean,
    alreadyAttempted: Boolean,
): Boolean = isLauncherLaunch && !isUpdatedInstall && !alreadyAttempted


/** Only a fresh process launcher start with no active tunnel may auto-connect. */
internal fun shouldAttemptPreferredVpnOnProcessLaunch(
    isLauncherLaunch: Boolean,
    alreadyAttemptedInProcess: Boolean,
    hasActiveTunnel: Boolean,
    selectedProfile: Int,
    manualDisconnectSuppressed: Boolean = false,
): Boolean = isLauncherLaunch && !alreadyAttemptedInProcess && !hasActiveTunnel &&
    !manualDisconnectSuppressed && selectedProfile in 0 until VPN_PROFILE_COUNT

/** Process-scoped one-shot gate; recreated only when Android starts a new app process. */
internal class PreferredVpnAutoStartGate {
    private var claimed = false
    private var suppressed = false

    @Synchronized
    fun claim(): Boolean {
        if (claimed || suppressed) return false
        claimed = true
        return true
    }

    /** Explicit user disconnect cancels a claimed but not-yet-dispatched launch. */
    @Synchronized
    fun suppress() {
        suppressed = true
    }

    /** Release a claim when no configuration was available; never undo a manual stop. */
    @Synchronized
    fun releaseClaim() {
        if (!suppressed) claimed = false
    }

    /** A deliberate manual connect re-enables future launch restoration. */
    @Synchronized
    fun allow() {
        suppressed = false
    }

    @Synchronized
    fun mayStart(): Boolean = !suppressed
}

internal fun resolveBootRestoreMode(value: Int?, legacyEnabled: Boolean): BootRestoreMode =
    if (value == null) {
        if (legacyEnabled) BootRestoreMode.PREVIOUS else BootRestoreMode.OFF
    } else BootRestoreMode.entries.firstOrNull { it.storedValue == value } ?: BootRestoreMode.OFF

internal fun normalizePeriodicRestartMinutes(minutes: Int): Int =
    minutes.coerceIn(0, MAX_PERIODIC_RESTART_MINUTES)

internal data class PeriodicRestartSetting(val enabled: Boolean = false, val minutes: Int = 0) {
    val effectiveMinutes: Int get() = if (enabled) normalizePeriodicRestartMinutes(minutes) else 0
}

internal fun resolvePeriodicRestartSetting(enabled: Boolean?, minutes: Int): PeriodicRestartSetting {
    val normalized = normalizePeriodicRestartMinutes(minutes)
    return PeriodicRestartSetting(enabled = normalized > 0 && (enabled ?: true), minutes = normalized)
}

/** Contains only local lifecycle metadata, never connection credentials. */
internal data class TunnelAutomationState(
    val profile: Int? = null,
    val generation: Long = 0L,
    val bootCount: Int = -1,
    val restartElapsedMs: Long = 0L,
    val intervalMinutes: Int = 0,
    val confirmed: Boolean = false,
    val lastProfile: Int? = profile,
    val bootRestorePending: Boolean = false,
    val restartRevision: Long = 0L,
) {
    fun canAcceptControlStart(expectedGeneration: Long): Boolean = generation == expectedGeneration

    fun canRestoreService(currentBootCount: Int): Boolean =
        generation == 0L || (profile != null && bootCount == currentBootCount)

    fun canContinueRestart(expected: TunnelAutomationState, restartStarted: Boolean = false): Boolean =
        profile != null && profile == expected.profile && generation == expected.generation &&
            (restartStarted || (intervalMinutes > 0 && intervalMinutes == expected.intervalMinutes &&
                restartRevision == expected.restartRevision))

    fun canRestoreAfterBoot(mode: BootRestoreMode, currentBootCount: Int): Boolean =
        currentBootCount >= 0 && bootCount != currentBootCount && when (mode) {
            BootRestoreMode.OFF -> false
            BootRestoreMode.PREVIOUS -> confirmed && profile != null &&
                bootCount >= 0 && bootCount == currentBootCount - 1
            BootRestoreMode.ALWAYS -> true
        }

    fun restartDeadline(interval: Int): Long? =
        if (profile == null || interval <= 0 || interval != intervalMinutes) null
        else restartElapsedMs + normalizePeriodicRestartMinutes(interval) * 60_000L
}

internal fun shouldRestoreTunnelAfterBoot(
    state: TunnelAutomationState,
    mode: BootRestoreMode,
    currentBootCount: Int,
    manualDisconnectSuppressed: Boolean,
): Boolean = !manualDisconnectSuppressed && state.canRestoreAfterBoot(mode, currentBootCount)

internal interface TunnelAutomationPersistence {
    fun read(): TunnelAutomationState
    fun write(state: TunnelAutomationState)
}

/** Serialize durable intent changes before asynchronous start/stop work. */
internal class TunnelAutomationJournal(private val persistence: TunnelAutomationPersistence) {
    @Synchronized
    fun snapshot(): TunnelAutomationState = persistence.read()

    @Synchronized
    fun start(
        profile: Int,
        bootCount: Int,
        elapsedMs: Long,
        preferredProfile: Int? = null,
    ): TunnelAutomationState {
        require(profile in 0 until VPN_PROFILE_COUNT)
        val preferred = preferredProfile ?: profile
        require(preferred in 0 until VPN_PROFILE_COUNT)
        val old = persistence.read()
        return old.copy(profile = profile, generation = old.generation + 1L,
            bootCount = bootCount, restartElapsedMs = elapsedMs, confirmed = false,
            lastProfile = preferred, bootRestorePending = false).also(persistence::write)
    }

    /** Start a temporary fallback without replacing the user's preferred profile. */
    @Synchronized
    fun startFallback(
        profile: Int,
        bootCount: Int,
        elapsedMs: Long,
        preferredProfile: Int? = null,
    ): TunnelAutomationState {
        require(profile in 0 until VPN_PROFILE_COUNT)
        val old = persistence.read()
        val preferred = preferredProfile ?: old.lastProfile ?: old.profile ?: profile
        require(preferred in 0 until VPN_PROFILE_COUNT)
        return old.copy(profile = profile, generation = old.generation + 1L,
            bootCount = bootCount, restartElapsedMs = elapsedMs, confirmed = false,
            lastProfile = preferred, bootRestorePending = false).also(persistence::write)
    }

    @Synchronized
    fun remember(profile: Int, bootCount: Int, elapsedMs: Long) {
        val old = persistence.read()
        if (old.profile != profile || old.bootCount != bootCount) start(profile, bootCount, elapsedMs)
    }

    @Synchronized
    fun stop() {
        val old = persistence.read()
        persistence.write(old.copy(profile = null, generation = old.generation + 1L,
            restartElapsedMs = 0L, confirmed = false, bootRestorePending = false))
    }

    @Synchronized
    fun acceptBoot(generation: Long, mode: BootRestoreMode, bootCount: Int, elapsedMs: Long,
        fallbackProfile: Int = 0): TunnelAutomationState? {
        val old = persistence.read()
        if (old.generation != generation || !old.canRestoreAfterBoot(mode, bootCount)) return null
        val profile = old.lastProfile ?: old.profile ?: fallbackProfile
        require(profile in 0 until VPN_PROFILE_COUNT)
        return old.copy(profile = profile, lastProfile = profile,
            generation = old.generation + 1L, bootCount = bootCount,
            restartElapsedMs = elapsedMs, bootRestorePending = true).also(persistence::write)
    }

    @Synchronized
    fun confirm(profile: Int) {
        val old = persistence.read()
        if (old.profile == profile && (!old.confirmed || old.bootRestorePending)) {
            persistence.write(old.copy(confirmed = true, bootRestorePending = false))
        }
    }

    @Synchronized
    fun cancelPendingBootRestore() {
        if (persistence.read().bootRestorePending) stop()
    }

    @Synchronized
    fun observeInterval(minutes: Int, elapsedMs: Long): TunnelAutomationState {
        val old = persistence.read()
        val interval = normalizePeriodicRestartMinutes(minutes)
        if (old.intervalMinutes == interval) return old
        return old.copy(intervalMinutes = interval, restartElapsedMs = elapsedMs,
            restartRevision = old.restartRevision + 1L).also(persistence::write)
    }

    @Synchronized
    fun restarted(generation: Long, elapsedMs: Long) {
        val old = persistence.read()
        if (old.profile != null && old.generation == generation) {
            persistence.write(old.copy(restartElapsedMs = elapsedMs))
        }
    }
}

internal enum class PeriodicRestartDecision { IGNORE, DEFER, RESTART }

internal fun periodicRestartDecision(
    state: TunnelAutomationState,
    intervalMinutes: Int,
    generation: Long,
    deadlineElapsedMs: Long,
    nowElapsedMs: Long,
    running: Boolean,
    transitioning: Boolean,
    paused: Boolean,
    trustedWifiWaiting: Boolean,
    captchaActive: Boolean,
    vpnSlotYieldRequested: Boolean,
    networkAvailable: Boolean,
    stopRequested: Boolean,
): PeriodicRestartDecision {
    val deadline = state.restartDeadline(intervalMinutes)
    if (stopRequested || deadline == null || state.generation != generation ||
        deadlineElapsedMs != deadline || nowElapsedMs < deadline) return PeriodicRestartDecision.IGNORE
    if (!running || transitioning || paused || trustedWifiWaiting || captchaActive ||
        vpnSlotYieldRequested || !networkAvailable) return PeriodicRestartDecision.DEFER
    return PeriodicRestartDecision.RESTART
}

internal enum class TunnelControlCommand { CONNECT, DISCONNECT }
internal enum class TunnelControlDecision { START, STOP, NO_OP, WAIT_FOR_STOP }

internal fun tunnelControlDecision(
    command: TunnelControlCommand,
    running: Boolean,
    starting: Boolean,
    stopping: Boolean,
    waiting: Boolean,
    desiredProfile: Int?,
): TunnelControlDecision = when (command) {
    TunnelControlCommand.CONNECT -> when {
        stopping -> TunnelControlDecision.WAIT_FOR_STOP
        running || starting || waiting -> TunnelControlDecision.NO_OP
        else -> TunnelControlDecision.START
    }
    TunnelControlCommand.DISCONNECT ->
        if (stopping || !(running || starting || waiting || desiredProfile != null)) {
            TunnelControlDecision.NO_OP
        } else TunnelControlDecision.STOP
}

/** Select VPN1 only after an unexpected failure of a non-default profile. */
internal fun shouldSuppressPreferredVpnAutoStartForStopReason(reason: TunnelStopReason): Boolean =
    reason == TunnelStopReason.User ||
        reason == TunnelStopReason.Shortcut ||
        reason == TunnelStopReason.VpnStoppedExternally ||
        reason == TunnelStopReason.VpnSlotTransferred

/** A queued launcher restore must stop if the user disconnects before dispatch. */
internal fun shouldAbortPreferredVpnAutoStart(
    isPreferredAutoStart: Boolean,
    manualDisconnectSuppressed: Boolean,
): Boolean = isPreferredAutoStart && manualDisconnectSuppressed

/** Manual/system stop reasons suppress automatic reconnect instead of triggering fallback. */
internal fun shouldSuppressPreferredVpnAutoStartForStopReason(reason: TunnelStopReason): Boolean =
    reason == TunnelStopReason.User ||
        reason == TunnelStopReason.Shortcut ||
        reason == TunnelStopReason.VpnStoppedExternally ||
        reason == TunnelStopReason.VpnSlotTransferred

internal fun fallbackProfileAfterUnexpectedStop(
    reason: TunnelStopReason,
    activeProfile: Int?,
    wasRunning: Boolean = true,
): Int? {
    val restoreFailure = reason == TunnelStopReason.RestoreFailed || reason == TunnelStopReason.AccessExpired
    if ((!wasRunning && !restoreFailure) ||
        activeProfile == null ||
        activeProfile !in 1 until VPN_PROFILE_COUNT
    ) return null
    return when (reason) {
        TunnelStopReason.NetworkRecoveryFailed,
        TunnelStopReason.WakeRecoveryFailed,
        TunnelStopReason.CriticalError,
        TunnelStopReason.VpnInterfaceLost,
        TunnelStopReason.RestoreFailed,
        TunnelStopReason.AccessExpired -> 0
        TunnelStopReason.User,
        TunnelStopReason.Shortcut,
        TunnelStopReason.ProxyCapturedByVpn,
        TunnelStopReason.VpnSlotTransferred,
        TunnelStopReason.VpnStoppedExternally,
        TunnelStopReason.VpnSlotUnavailable,
        TunnelStopReason.CaptchaCancelled,
        TunnelStopReason.TrustedWifi,
        TunnelStopReason.ServiceDestroyed -> null
    }
}
