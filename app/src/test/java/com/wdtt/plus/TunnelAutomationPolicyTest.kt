package com.wdtt.plus

import org.junit.Assert.*
import org.junit.Test

class TunnelAutomationPolicyTest {
    private class MemoryPersistence : TunnelAutomationPersistence {
        var state = TunnelAutomationState()
        override fun read() = state
        override fun write(state: TunnelAutomationState) { this.state = state }
    }

@Test fun `first-launch VPN1 is skipped for upgrades and repeated launches`() {
        assertTrue(shouldAttemptFirstLaunchVpn(
            isLauncherLaunch = true,
            isUpdatedInstall = false,
            alreadyAttempted = false,
        ))
        assertFalse(shouldAttemptFirstLaunchVpn(
            isLauncherLaunch = false,
            isUpdatedInstall = false,
            alreadyAttempted = false,
        ))
        assertFalse(shouldAttemptFirstLaunchVpn(
            isLauncherLaunch = true,
            isUpdatedInstall = true,
            alreadyAttempted = false,
        ))
        assertFalse(shouldAttemptFirstLaunchVpn(
            isLauncherLaunch = true,
            isUpdatedInstall = false,
            alreadyAttempted = true,
        ))
    }

@Test fun `launcher restores the selected profile only when no tunnel is active`() {
        assertTrue(shouldAttemptPreferredVpnOnProcessLaunch(
            isLauncherLaunch = true,
            alreadyAttemptedInProcess = false,
            hasActiveTunnel = false,
            selectedProfile = 2,
        ))
        assertFalse(shouldAttemptPreferredVpnOnProcessLaunch(
            isLauncherLaunch = true,
            alreadyAttemptedInProcess = false,
            hasActiveTunnel = true,
            selectedProfile = 2,
        ))
        assertFalse(shouldAttemptPreferredVpnOnProcessLaunch(
            isLauncherLaunch = false,
            alreadyAttemptedInProcess = false,
            hasActiveTunnel = false,
            selectedProfile = 2,
        ))
        assertFalse(shouldAttemptPreferredVpnOnProcessLaunch(
            isLauncherLaunch = true,
            alreadyAttemptedInProcess = false,
            hasActiveTunnel = false,
            selectedProfile = VPN_PROFILE_COUNT,
        ))
    }

@Test fun `preferred auto-start gate allows one claim and can release it`() {
        val gate = PreferredVpnAutoStartGate()
        assertTrue(gate.claim())
        assertFalse(gate.claim())
        gate.releaseClaim()
        assertTrue(gate.claim())
    }

    @Test fun `preferred VPN auto start is one-shot per process and resets after process restart`() {
        val currentProcessGate = PreferredVpnAutoStartGate()
        assertTrue(currentProcessGate.claim())
        // A manual disconnect and later foreground return share this process gate.
        assertFalse(currentProcessGate.claim())

        // A new Android process gets a fresh gate and may restore the saved profile.
        val nextProcessGate = PreferredVpnAutoStartGate()
        assertTrue(nextProcessGate.claim())
    }

    @Test fun `manual disconnect suppresses a launch after its process gate was claimed`() {
        val gate = PreferredVpnAutoStartGate()

        // Launcher entry claims the one-shot gate and schedules asynchronous preparation.
        assertTrue(gate.claim())
        assertTrue(gate.mayStart())

        // The user disconnects before the scheduled coroutine gets to prepare the start.
        // Suppression must still be recorded even though claim() has already succeeded.
        gate.suppress()

        assertFalse(gate.mayStart())
        assertFalse(gate.claim())
        assertFalse(gate.mayStart())

        // The suppression lasts for this process; only a fresh process gets a new gate.
        val nextProcessGate = PreferredVpnAutoStartGate()
        assertTrue(nextProcessGate.claim())
        assertTrue(nextProcessGate.mayStart())
    }

    @Test fun `launcher process start connects the persisted profile unless already active or attempted`() {
        assertTrue(shouldAttemptPreferredVpnOnProcessLaunch(
            isLauncherLaunch = true,
            alreadyAttemptedInProcess = false,
            hasActiveTunnel = false,
            selectedProfile = 0,
        ))
        assertTrue(shouldAttemptPreferredVpnOnProcessLaunch(
            isLauncherLaunch = true,
            alreadyAttemptedInProcess = false,
            hasActiveTunnel = false,
            selectedProfile = 2,
        ))
        assertFalse(shouldAttemptPreferredVpnOnProcessLaunch(
            isLauncherLaunch = false,
            alreadyAttemptedInProcess = false,
            hasActiveTunnel = false,
            selectedProfile = 0,
        ))
        assertFalse(shouldAttemptPreferredVpnOnProcessLaunch(
            isLauncherLaunch = true,
            alreadyAttemptedInProcess = true,
            hasActiveTunnel = false,
            selectedProfile = 0,
        ))
        assertFalse(shouldAttemptPreferredVpnOnProcessLaunch(
            isLauncherLaunch = true,
            alreadyAttemptedInProcess = false,
            hasActiveTunnel = true,
            selectedProfile = 0,
        ))
        assertFalse(shouldAttemptPreferredVpnOnProcessLaunch(
            isLauncherLaunch = true,
            alreadyAttemptedInProcess = false,
            hasActiveTunnel = false,
            selectedProfile = -1,
        ))
        assertFalse(shouldAttemptPreferredVpnOnProcessLaunch(
            isLauncherLaunch = true,
            alreadyAttemptedInProcess = false,
            hasActiveTunnel = false,
            selectedProfile = VPN_PROFILE_COUNT,
        ))
        assertFalse(shouldAttemptPreferredVpnOnProcessLaunch(
            isLauncherLaunch = true,
            alreadyAttemptedInProcess = false,
            hasActiveTunnel = false,
            selectedProfile = 2,
            manualDisconnectSuppressed = true,
        ))
    }

    @Test fun `fresh install and disabled settings never restore or restart`() {
        val state = TunnelAutomationState()
        assertFalse(state.canRestoreAfterBoot(BootRestoreMode.PREVIOUS, 1))
        assertNull(state.restartDeadline(60))
        assertFalse(state.copy(profile = 1, bootCount = 1).canRestoreAfterBoot(BootRestoreMode.OFF, 2))
        assertEquals(0, normalizePeriodicRestartMinutes(-1))
        assertEquals(24 * 60, normalizePeriodicRestartMinutes(Int.MAX_VALUE))
    }

    @Test fun `boot restores the connected profile once without following UI selection`() {
        val persistence = MemoryPersistence()
        val journal = TunnelAutomationJournal(persistence)
        val active = journal.start(2, 10, 500_000L)
        journal.confirm(2)
        val coldJournal = TunnelAutomationJournal(persistence)
        assertTrue(coldJournal.snapshot().canRestoreAfterBoot(BootRestoreMode.PREVIOUS, 11))
        val accepted = coldJournal.acceptBoot(active.generation, BootRestoreMode.PREVIOUS, 11, 8_000L)!!
        assertEquals(2, accepted.profile)
        assertEquals(8_000L, accepted.restartElapsedMs)
        assertNull(coldJournal.acceptBoot(active.generation, BootRestoreMode.PREVIOUS, 11, 9_000L))
        assertFalse(accepted.canRestoreAfterBoot(BootRestoreMode.PREVIOUS, 11))
        assertFalse(accepted.canRestoreAfterBoot(BootRestoreMode.PREVIOUS, -1))
    }

    @Test fun `manual stop or VPN transfer invalidates an already queued boot request`() {
        val persistence = MemoryPersistence()
        val journal = TunnelAutomationJournal(persistence)
        val queued = journal.start(1, 3, 100L)
        journal.confirm(1)
        journal.stop()
        assertNull(journal.acceptBoot(queued.generation, BootRestoreMode.PREVIOUS, 4, 1L))
        assertNull(TunnelAutomationJournal(persistence).snapshot().profile)
        assertFalse(journal.snapshot().canRestoreAfterBoot(BootRestoreMode.PREVIOUS, 4))
    }

    @Test fun `a new explicit connection supersedes a queued boot for another profile`() {
        val journal = TunnelAutomationJournal(MemoryPersistence())
        val queued = journal.start(2, 3, 100L)
        journal.confirm(2)
        journal.start(0, 4, 20L)
        assertNull(journal.acceptBoot(queued.generation, BootRestoreMode.PREVIOUS, 4, 30L))
        assertEquals(0, journal.snapshot().profile)
    }

    @Test fun `uncompleted start is never restored after reboot`() {
        val journal = TunnelAutomationJournal(MemoryPersistence())
        journal.start(1, 3, 100L)
        assertFalse(journal.snapshot().canRestoreAfterBoot(BootRestoreMode.PREVIOUS, 4))
        journal.confirm(2)
        assertFalse(journal.snapshot().canRestoreAfterBoot(BootRestoreMode.PREVIOUS, 4))
        journal.confirm(1)
        assertTrue(journal.snapshot().canRestoreAfterBoot(BootRestoreMode.PREVIOUS, 4))
    }

    @Test fun `disconnect even while stopped invalidates a permission dialog and its queued start`() {
        val journal = TunnelAutomationJournal(MemoryPersistence())
        val permissionGeneration = journal.snapshot().generation
        assertTrue(journal.snapshot().canAcceptControlStart(permissionGeneration))
        journal.stop()
        assertFalse(journal.snapshot().canAcceptControlStart(permissionGeneration))
        assertNull(journal.snapshot().profile)
    }

    @Test fun `sticky restore keeps timer but a new boot or new interval starts a new countdown`() {
        val persistence = MemoryPersistence()
        val journal = TunnelAutomationJournal(persistence)
        journal.start(1, 10, 1_000L)
        val state = journal.observeInterval(60, 2_000L)
        val deadline = state.restartDeadline(60)
        val recreated = TunnelAutomationJournal(persistence)
        recreated.remember(1, 10, 5_000L)
        recreated.observeInterval(60, 6_000L)
        assertEquals(deadline, recreated.snapshot().restartDeadline(60))
        recreated.remember(1, 11, 10L)
        assertEquals(3_600_010L, recreated.snapshot().restartDeadline(60))
        recreated.observeInterval(30, 100L)
        assertEquals(1_800_100L, recreated.snapshot().restartDeadline(30))
        recreated.observeInterval(0, 200L)
        assertNull(recreated.snapshot().restartDeadline(0))
        recreated.observeInterval(30, 1_000L)
        assertEquals(1_801_000L, recreated.snapshot().restartDeadline(30))
    }

    @Test fun `always starts after reboot even after manual stop but never repeats in one boot`() {
        val journal = TunnelAutomationJournal(MemoryPersistence())
        journal.start(2, 10, 0L)
        journal.confirm(2)
        journal.stop()
        val stopped = journal.snapshot()
        assertFalse(stopped.canRestoreAfterBoot(BootRestoreMode.PREVIOUS, 11))
        assertTrue(stopped.canRestoreAfterBoot(BootRestoreMode.ALWAYS, 11))
        val accepted = journal.acceptBoot(stopped.generation, BootRestoreMode.ALWAYS, 11, 5L, 0)!!
        assertEquals(2, accepted.profile)
        assertTrue(accepted.bootRestorePending)
        assertFalse(accepted.canRestoreAfterBoot(BootRestoreMode.ALWAYS, 11))
        journal.stop()
        assertFalse(journal.snapshot().canRestoreAfterBoot(BootRestoreMode.ALWAYS, 11))
        assertTrue(journal.snapshot().canRestoreAfterBoot(BootRestoreMode.ALWAYS, 12))
    }

    @Test fun `always uses selected profile only when no previous connection exists`() {
        val journal = TunnelAutomationJournal(MemoryPersistence())
        assertNull(journal.acceptBoot(0L, BootRestoreMode.OFF, 1, 0L, 2))
        assertEquals(2, journal.acceptBoot(0L, BootRestoreMode.ALWAYS, 1, 0L, 2)!!.profile)
    }

    @Test fun `previous mode never revives a connection from an older boot after automation was off`() {
        val state = TunnelAutomationState(profile = 2, bootCount = 5, confirmed = true)
        assertTrue(state.canRestoreAfterBoot(BootRestoreMode.PREVIOUS, 6))
        assertFalse(state.canRestoreAfterBoot(BootRestoreMode.PREVIOUS, 7))
        assertTrue(state.canRestoreAfterBoot(BootRestoreMode.ALWAYS, 7))
        assertFalse(state.copy(bootCount = -1).canRestoreAfterBoot(BootRestoreMode.PREVIOUS, 0))
    }

    @Test fun `sticky service recreation cannot revive an older boot or an intentionally stopped session`() {
        val state = TunnelAutomationState(profile = 2, generation = 3, bootCount = 5, confirmed = true)
        assertTrue(state.canRestoreService(5))
        assertFalse(state.canRestoreService(6))
        assertFalse(state.copy(profile = null).canRestoreService(5))
        assertTrue(TunnelAutomationState().canRestoreService(5))
        assertTrue(state.copy(bootRestorePending = true).canRestoreService(5))
    }

    @Test fun `pending boot survives process loss and disabling cancels only pending restoration`() {
        val persistence = MemoryPersistence()
        val journal = TunnelAutomationJournal(persistence)
        val started = journal.start(1, 10, 0L)
        journal.confirm(1)
        journal.acceptBoot(started.generation, BootRestoreMode.PREVIOUS, 11, 0L)
        val recreated = TunnelAutomationJournal(persistence)
        assertTrue(recreated.snapshot().bootRestorePending)
        recreated.cancelPendingBootRestore()
        assertNull(recreated.snapshot().profile)
        assertFalse(recreated.snapshot().bootRestorePending)
        recreated.start(2, 11, 10L)
        recreated.confirm(2)
        recreated.cancelPendingBootRestore()
        assertEquals(2, recreated.snapshot().profile)
    }

    @Test fun `confirmed restored connection clears pending boot without losing previous mode eligibility`() {
        val journal = TunnelAutomationJournal(MemoryPersistence())
        val started = journal.start(1, 1, 0L)
        journal.confirm(1)
        journal.acceptBoot(started.generation, BootRestoreMode.PREVIOUS, 2, 0L)
        journal.confirm(1)
        assertFalse(journal.snapshot().bootRestorePending)
        assertTrue(journal.snapshot().canRestoreAfterBoot(BootRestoreMode.PREVIOUS, 3))
    }

    @Test fun `old switches migrate conservatively and disabling timer keeps its interval`() {
        assertEquals(BootRestoreMode.OFF, resolveBootRestoreMode(null, false))
        assertEquals(BootRestoreMode.PREVIOUS, resolveBootRestoreMode(null, true))
        assertEquals(BootRestoreMode.ALWAYS, resolveBootRestoreMode(2, false))
        assertEquals(BootRestoreMode.OFF, resolveBootRestoreMode(99, true))
        assertEquals(60, resolvePeriodicRestartSetting(null, 60).effectiveMinutes)
        val disabled = resolvePeriodicRestartSetting(false, 60)
        assertEquals(0, disabled.effectiveMinutes)
        assertEquals(60, disabled.minutes)
        assertEquals(60, disabled.copy(enabled = true).effectiveMinutes)
        assertFalse(resolvePeriodicRestartSetting(true, 0).enabled)
    }

    private fun decision(state: TunnelAutomationState, interval: Int = 60,
        generation: Long = state.generation, deadline: Long = state.restartDeadline(60)!!,
        now: Long = deadline, running: Boolean = true, transitioning: Boolean = false,
        paused: Boolean = false, wifi: Boolean = false, captcha: Boolean = false,
        yielded: Boolean = false, network: Boolean = true, stopped: Boolean = false,
    ) = periodicRestartDecision(state, interval, generation, deadline, now,
        running, transitioning, paused, wifi, captcha, yielded, network, stopped)

    @Test fun `changing timer invalidates queued restart even when previous interval returns`() {
        val journal = TunnelAutomationJournal(MemoryPersistence())
        journal.start(1, 1, 0L)
        val queued = journal.observeInterval(60, 10L)
        assertTrue(journal.snapshot().canContinueRestart(queued))
        journal.restarted(queued.generation, 100L)
        assertTrue(journal.snapshot().canContinueRestart(queued))
        journal.observeInterval(0, 100L)
        assertFalse(journal.snapshot().canContinueRestart(queued))
        journal.observeInterval(60, 100L)
        assertFalse(journal.snapshot().canContinueRestart(queued))
        assertTrue(journal.snapshot().canAcceptControlStart(queued.generation))
        val next = journal.snapshot()
        journal.stop()
        assertFalse(journal.snapshot().canContinueRestart(next))
    }

    @Test fun `disabling timer completes an already started restart but manual stop cancels both phases`() {
        val journal = TunnelAutomationJournal(MemoryPersistence())
        journal.start(1, 1, 0L)
        val started = journal.observeInterval(60, 10L)
        journal.observeInterval(0, 100L)
        assertFalse(journal.snapshot().canContinueRestart(started))
        assertTrue(journal.snapshot().canContinueRestart(started, restartStarted = true))
        journal.stop()
        assertFalse(journal.snapshot().canContinueRestart(started))
        assertFalse(journal.snapshot().canContinueRestart(started, restartStarted = true))
    }

    @Test fun `timer ignores early stale disabled and stopped alarms`() {
        val persistence = MemoryPersistence()
        val journal = TunnelAutomationJournal(persistence)
        journal.start(1, 1, 10L)
        val due = journal.observeInterval(60, 10L)
        val deadline = due.restartDeadline(60)!!
        assertEquals(PeriodicRestartDecision.IGNORE, decision(due, now = deadline - 1))
        assertEquals(PeriodicRestartDecision.IGNORE, decision(due, generation = due.generation - 1))
        assertEquals(PeriodicRestartDecision.IGNORE, decision(due, interval = 0))
        assertEquals(PeriodicRestartDecision.IGNORE, decision(due, stopped = true))
        journal.stop()
        assertEquals(PeriodicRestartDecision.IGNORE, decision(journal.snapshot(), deadline = deadline))
    }

    @Test fun `due timer waits for sleep WiFi captcha network and ongoing recovery`() {
        val state = TunnelAutomationState(1, 2, 1, 10L, 60)
        assertEquals(PeriodicRestartDecision.RESTART, decision(state))
        assertEquals(PeriodicRestartDecision.DEFER, decision(state, running = false))
        assertEquals(PeriodicRestartDecision.DEFER, decision(state, transitioning = true))
        assertEquals(PeriodicRestartDecision.DEFER, decision(state, paused = true))
        assertEquals(PeriodicRestartDecision.DEFER, decision(state, wifi = true))
        assertEquals(PeriodicRestartDecision.DEFER, decision(state, captcha = true))
        assertEquals(PeriodicRestartDecision.DEFER, decision(state, yielded = true))
        assertEquals(PeriodicRestartDecision.DEFER, decision(state, network = false))
    }

    @Test fun `completed restart cannot reset a later connection or reuse a delivered alarm`() {
        val persistence = MemoryPersistence()
        val journal = TunnelAutomationJournal(persistence)
        val state = journal.start(1, 1, 0L)
        journal.observeInterval(60, 0L)
        val oldDeadline = journal.snapshot().restartDeadline(60)!!
        journal.restarted(state.generation, oldDeadline)
        assertEquals(PeriodicRestartDecision.IGNORE,
            decision(journal.snapshot(), deadline = oldDeadline, now = oldDeadline + 1))
        val new = journal.start(2, 1, oldDeadline + 50)
        journal.restarted(state.generation, oldDeadline + 100)
        assertEquals(new.restartElapsedMs, journal.snapshot().restartElapsedMs)
    }

    @Test fun `connect and disconnect are idempotent including pending start and trusted WiFi`() {
        fun control(command: TunnelControlCommand, running: Boolean = false,
            starting: Boolean = false, stopping: Boolean = false, waiting: Boolean = false,
            desired: Int? = null) = tunnelControlDecision(command, running, starting, stopping, waiting, desired)
        assertEquals(TunnelControlDecision.START, control(TunnelControlCommand.CONNECT))
        assertEquals(TunnelControlDecision.NO_OP, control(TunnelControlCommand.CONNECT, running = true))
        assertEquals(TunnelControlDecision.NO_OP, control(TunnelControlCommand.CONNECT, starting = true))
        assertEquals(TunnelControlDecision.NO_OP, control(TunnelControlCommand.CONNECT, waiting = true))
        assertEquals(TunnelControlDecision.WAIT_FOR_STOP, control(TunnelControlCommand.CONNECT, stopping = true))
        assertEquals(TunnelControlDecision.NO_OP, control(TunnelControlCommand.DISCONNECT))
        assertEquals(TunnelControlDecision.NO_OP, control(TunnelControlCommand.DISCONNECT, stopping = true))
        assertEquals(TunnelControlDecision.STOP, control(TunnelControlCommand.DISCONNECT, running = true))
        assertEquals(TunnelControlDecision.STOP, control(TunnelControlCommand.DISCONNECT, starting = true))
        assertEquals(TunnelControlDecision.STOP, control(TunnelControlCommand.DISCONNECT, waiting = true))
        assertEquals(TunnelControlDecision.STOP, control(TunnelControlCommand.DISCONNECT, desired = 1))
    }

    @Test fun `temporary VPN1 fallback preserves the preferred secondary profile`() {
        val journal = TunnelAutomationJournal(MemoryPersistence())
        journal.start(2, 10, 100L)
        journal.confirm(2)

        val fallback = journal.startFallback(0, 10, 200L)
        assertEquals(0, fallback.profile)
        assertEquals(2, fallback.lastProfile)
        journal.confirm(0)
        assertEquals(0, journal.snapshot().profile)
        assertEquals(2, journal.snapshot().lastProfile)

        val restored = journal.acceptBoot(
            fallback.generation,
            BootRestoreMode.PREVIOUS,
            11,
            300L,
        )
        assertEquals(2, restored?.profile)
        assertEquals(2, restored?.lastProfile)
    }

    @Test fun `launch fallback can preserve a selected profile when its configuration is unavailable`() {
        val journal = TunnelAutomationJournal(MemoryPersistence())
        journal.start(1, 10, 100L)
        journal.confirm(1)

        val fallback = journal.startFallback(
            profile = 0,
            bootCount = 10,
            elapsedMs = 200L,
            preferredProfile = 2,
        )
        assertEquals(0, fallback.profile)
        assertEquals(2, fallback.lastProfile)
        journal.confirm(0)

        val restored = journal.acceptBoot(
            fallback.generation,
            BootRestoreMode.PREVIOUS,
            11,
            300L,
        )
        assertEquals(2, restored?.profile)
    }

    @Test fun `auto-start journal records the active fallback and retains the selected preference`() {
        val journal = TunnelAutomationJournal(MemoryPersistence())
        val started = journal.start(
            profile = 0,
            bootCount = 10,
            elapsedMs = 100L,
            preferredProfile = 2,
        )
        assertEquals(0, started.profile)
        assertEquals(2, started.lastProfile)
        journal.confirm(0)

        val restored = journal.acceptBoot(
            started.generation,
            BootRestoreMode.PREVIOUS,
            11,
            200L,
        )
        assertEquals(2, restored?.profile)
    }

    @Test fun `unexpected failure of a secondary profile falls back to VPN1`() {
        val failures = listOf(
            TunnelStopReason.NetworkRecoveryFailed,
            TunnelStopReason.WakeRecoveryFailed,
            TunnelStopReason.CriticalError,
            TunnelStopReason.VpnInterfaceLost,
            TunnelStopReason.AccessExpired,
        )
        failures.forEach { reason ->
            assertEquals("$reason", 0, fallbackProfileAfterUnexpectedStop(reason, 2))
        }
        assertNull(fallbackProfileAfterUnexpectedStop(TunnelStopReason.NetworkRecoveryFailed, 0))
        assertNull(fallbackProfileAfterUnexpectedStop(TunnelStopReason.NetworkRecoveryFailed, null))
    }

    @Test fun `fallback requires a previously running tunnel`() {
        assertNull(
            fallbackProfileAfterUnexpectedStop(
                TunnelStopReason.NetworkRecoveryFailed,
                2,
                wasRunning = false,
            ),
        )
        assertEquals(
            0,
            fallbackProfileAfterUnexpectedStop(
                TunnelStopReason.NetworkRecoveryFailed,
                2,
                wasRunning = true,
            ),
        )
    }

    @Test fun `restore failure of a saved secondary profile falls back before tunnel activation`() {
        assertEquals(
            0,
            fallbackProfileAfterUnexpectedStop(
                TunnelStopReason.RestoreFailed,
                activeProfile = 2,
                wasRunning = false,
            ),
        )
        assertNull(
            fallbackProfileAfterUnexpectedStop(
                TunnelStopReason.RestoreFailed,
                activeProfile = 0,
                wasRunning = false,
            ),
        )
    }

    @Test fun `manual stop VPN slot transfer pause and access end never trigger fallback`() {
        val excluded = listOf(
            TunnelStopReason.User,
            TunnelStopReason.Shortcut,
            TunnelStopReason.ProxyCapturedByVpn,
            TunnelStopReason.VpnSlotTransferred,
            TunnelStopReason.VpnStoppedExternally,
            TunnelStopReason.VpnSlotUnavailable,
            TunnelStopReason.CaptchaCancelled,
            TunnelStopReason.TrustedWifi,
            TunnelStopReason.ServiceDestroyed,
        )
        excluded.forEach { reason ->
            assertNull("$reason", fallbackProfileAfterUnexpectedStop(reason, 2))
        }
        assertNull(fallbackProfileAfterUnexpectedStop(TunnelStopReason.User, 0))
    }

    @Test fun `fallback covers every valid secondary profile and rejects invalid indices`() {
        for (profile in 1 until VPN_PROFILE_COUNT) {
            assertEquals(
                0,
                fallbackProfileAfterUnexpectedStop(
                    TunnelStopReason.CriticalError,
                    profile,
                ),
            )
        }
        assertNull(
            fallbackProfileAfterUnexpectedStop(
                TunnelStopReason.CriticalError,
                VPN_PROFILE_COUNT,
            ),
        )
        assertNull(
            fallbackProfileAfterUnexpectedStop(
                TunnelStopReason.CriticalError,
                -1,
            ),
        )
    }
    @Test
    fun manualAndExternalStopReasonsSuppressPreferredVpnAutoStart() {
        listOf(
            TunnelStopReason.User,
            TunnelStopReason.Shortcut,
            TunnelStopReason.VpnStoppedExternally,
            TunnelStopReason.VpnSlotTransferred,
        ).forEach { reason ->
            assertTrue(shouldSuppressPreferredVpnAutoStartForStopReason(reason))
        }

        listOf(
            TunnelStopReason.CriticalError,
            TunnelStopReason.VpnInterfaceLost,
            TunnelStopReason.AccessExpired,
            TunnelStopReason.ServiceDestroyed,
            TunnelStopReason.VpnSlotUnavailable,
        ).forEach { reason ->
            assertFalse(shouldSuppressPreferredVpnAutoStartForStopReason(reason))
        }
    }

    @Test
    fun persistedManualDisconnectSuppressesFreshProcessAutoStartUntilManualConnect() {
        assertFalse(
            shouldAttemptPreferredVpnOnProcessLaunch(
                isLauncherLaunch = true,
                alreadyAttemptedInProcess = false,
                hasActiveTunnel = false,
                selectedProfile = 0,
                manualDisconnectSuppressed = true,
            )
        )

        val freshProcessGate = PreferredVpnAutoStartGate()
        freshProcessGate.suppress()
        assertFalse(freshProcessGate.claim())

        // An explicit manual connect clears the persisted suppression and gate.
        freshProcessGate.allow()
        assertTrue(freshProcessGate.claim())
    }

    @Test
    fun missingProfileConfigurationCanReleaseAutoStartClaimWithoutUndoingManualStop() {
        val gate = PreferredVpnAutoStartGate()
        assertTrue(gate.claim())
        gate.releaseClaim()
        assertTrue(gate.claim())

        gate.suppress()
        gate.releaseClaim()
        assertFalse(gate.claim())
        assertFalse(gate.mayStart())
    }

    @Test
    fun manualDisconnectDuringStopSequenceInvalidatesPendingVpn1Fallback() {
        val persistence = MemoryPersistence()
        val journal = TunnelAutomationJournal(persistence)
        val failedSecondary = journal.start(profile = 2, bootCount = 10, elapsedMs = 100L)
        val gate = PreferredVpnAutoStartGate()
        assertTrue(gate.claim())

        // The unexpected stop sequence is still cleaning up when the user taps Disconnect.
        gate.suppress()
        journal.stop()

        assertFalse(gate.mayStart())
        assertFalse(journal.snapshot().canAcceptControlStart(failedSecondary.generation))
        assertNull(journal.snapshot().profile)
    }

    @Test
    fun manualDisconnectCancelsQueuedLauncherRestoreButNotExplicitManualConnect() {
        assertTrue(shouldAbortPreferredVpnAutoStart(
            isPreferredAutoStart = true,
            manualDisconnectSuppressed = true,
        ))
        assertFalse(shouldAbortPreferredVpnAutoStart(
            isPreferredAutoStart = true,
            manualDisconnectSuppressed = false,
        ))
        assertFalse(shouldAbortPreferredVpnAutoStart(
            isPreferredAutoStart = false,
            manualDisconnectSuppressed = true,
        ))
    }

    @Test
    fun manualDisconnectOverridesAlwaysBootRestoreAcrossReboots() {
        val stopped = TunnelAutomationState(
            profile = null,
            generation = 8L,
            bootCount = 10,
            confirmed = false,
            lastProfile = 2,
        )
        assertTrue(stopped.canRestoreAfterBoot(BootRestoreMode.ALWAYS, 11))
        assertFalse(
            shouldRestoreTunnelAfterBoot(
                state = stopped,
                mode = BootRestoreMode.ALWAYS,
                currentBootCount = 11,
                manualDisconnectSuppressed = true,
            )
        )
        assertTrue(
            shouldRestoreTunnelAfterBoot(
                state = stopped,
                mode = BootRestoreMode.ALWAYS,
                currentBootCount = 11,
                manualDisconnectSuppressed = false,
            )
        )
    }

    @Test fun `expired secondary profile falls back even if restore never reached running state`() {
        assertEquals(
            0,
            fallbackProfileAfterUnexpectedStop(
                TunnelStopReason.AccessExpired,
                activeProfile = 2,
                wasRunning = false,
            ),
        )
        assertNull(
            fallbackProfileAfterUnexpectedStop(
                TunnelStopReason.AccessExpired,
                activeProfile = 0,
                wasRunning = false,
            ),
        )
    }

}
