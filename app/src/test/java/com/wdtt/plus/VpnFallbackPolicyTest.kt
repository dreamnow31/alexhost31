package com.wdtt.plus

import org.junit.Assert.assertEquals
import org.junit.Test

class VpnFallbackPolicyTest {
    @Test fun userDisconnectAndManualOverrideNeverFailOver() {
        val session = VpnFallbackSession(1, preferredSlot = 1, activeSlot = 1, automaticIntent = true)
        assertEquals(VpnFallbackDecision.NoAction,
            nextVpnFallback(session, VpnFallbackFailure.USER_DISCONNECT, setOf(0, 2), nowElapsedMs = 90_000))
        assertEquals(VpnFallbackDecision.NoAction,
            nextVpnFallback(session.copy(manualOverride = true), VpnFallbackFailure.TRANSPORT_LOST, setOf(0, 2), nowElapsedMs = 90_000))
    }

    @Test fun transientNetworkAndAccessFailuresDoNotSwitchProfiles() {
        val session = VpnFallbackSession(1, 2, 2, automaticIntent = true)
        listOf(VpnFallbackFailure.NETWORK_UNAVAILABLE, VpnFallbackFailure.ACCESS_REVOKED,
            VpnFallbackFailure.TRUSTED_NETWORK, VpnFallbackFailure.VPN_CONFLICT,
            VpnFallbackFailure.USER_INTERACTION_REQUIRED, VpnFallbackFailure.SLEEP_PAUSED).forEach { failure ->
            assertEquals(VpnFallbackDecision.NoAction,
                nextVpnFallback(session, failure, setOf(0, 1, 2), nowElapsedMs = 90_000))
        }
    }

    @Test fun userProfileFailurePrefersReservedVpn1() {
        val session = VpnFallbackSession(4, preferredSlot = 2, activeSlot = 2, automaticIntent = true)
        assertEquals(VpnFallbackDecision.Start(0),
            nextVpnFallback(session, VpnFallbackFailure.TRANSPORT_LOST, setOf(0, 1, 2), nowElapsedMs = 90_000))
    }

    @Test fun vpn1FailureReturnsToPreferredThenOtherConfiguredProfiles() {
        val session = VpnFallbackSession(4, preferredSlot = 2, activeSlot = 0, automaticIntent = true)
        assertEquals(VpnFallbackDecision.Start(2),
            nextVpnFallback(session, VpnFallbackFailure.SERVER_UNAVAILABLE, setOf(0, 1, 2), nowElapsedMs = 90_000))
        assertEquals(VpnFallbackDecision.Start(1),
            nextVpnFallback(session.copy(attemptedSlots = setOf(2)), VpnFallbackFailure.SERVER_UNAVAILABLE, setOf(0, 1, 2), nowElapsedMs = 90_000))
    }

    @Test fun failedVpn1SkipsAlreadyFailedPreferredProfileAndContinuesInOrder() {
        val session = VpnFallbackSession(
            generation = 9,
            preferredSlot = 2,
            activeSlot = 0,
            attemptedSlots = setOf(2, 0),
            automaticIntent = true,
        )
        assertEquals(VpnFallbackDecision.Start(1),
            nextVpnFallback(session, VpnFallbackFailure.START_FAILED, setOf(0, 1, 2, 3), nowElapsedMs = 90_000))
        assertEquals(VpnFallbackDecision.NoAction,
            nextVpnFallback(session.copy(activeSlot = 1, attemptedSlots = setOf(0, 1, 2)),
                VpnFallbackFailure.START_FAILED, setOf(0, 1, 2), nowElapsedMs = 90_000))
        assertEquals(VpnFallbackDecision.NoAction,
            nextVpnFallback(session.copy(activeSlot = 3, attemptedSlots = setOf(0, 1, 2, 3)),
                VpnFallbackFailure.START_FAILED, setOf(0, 1, 2), nowElapsedMs = 90_000))
    }

    @Test fun exhaustedCandidatesDoNotLoopAndCooldownIsHonoured() {
        val session = VpnFallbackSession(4, 2, 2, attemptedSlots = setOf(0, 1),
            automaticIntent = true, lastAttemptElapsedMs = 10_000, retryDelayMs = 30_000)
        assertEquals(VpnFallbackDecision.DeferUntil(40_000),
            nextVpnFallback(session, VpnFallbackFailure.START_FAILED, setOf(0, 1, 2), nowElapsedMs = 20_000))
        assertEquals(VpnFallbackDecision.NoAction,
            nextVpnFallback(session.copy(lastAttemptElapsedMs = null), VpnFallbackFailure.START_FAILED, setOf(0, 1, 2), nowElapsedMs = 50_000))
    }

    @Test fun missingActiveProfileAndInvalidSessionDataFailClosed() {
        val session = VpnFallbackSession(4, 2, 2, automaticIntent = true)
        assertEquals(VpnFallbackDecision.NoAction,
            nextVpnFallback(session.copy(activeSlot = null), VpnFallbackFailure.TRANSPORT_LOST, setOf(0, 1, 2), nowElapsedMs = 90_000))
        assertEquals(VpnFallbackDecision.NoAction,
            nextVpnFallback(session.copy(generation = -1), VpnFallbackFailure.TRANSPORT_LOST, setOf(0, 1, 2), nowElapsedMs = 90_000))
        assertEquals(VpnFallbackDecision.NoAction,
            nextVpnFallback(session, VpnFallbackFailure.TRANSPORT_LOST, setOf(0, 1, 2), nowElapsedMs = -1))
        assertEquals(VpnFallbackDecision.NoAction,
            nextVpnFallback(session, VpnFallbackFailure.TRANSPORT_LOST, setOf(0, 1, 2), profileCount = 0, nowElapsedMs = 90_000))
        assertEquals(VpnFallbackDecision.NoAction,
            nextVpnFallback(session.copy(lastAttemptElapsedMs = -1), VpnFallbackFailure.START_FAILED, setOf(0, 1, 2), nowElapsedMs = 90_000))
    }

    @Test fun cooldownAdditionSaturatesInsteadOfOverflowing() {
        val session = VpnFallbackSession(4, 2, 2, automaticIntent = true,
            lastAttemptElapsedMs = Long.MAX_VALUE - 5, retryDelayMs = 30)
        assertEquals(VpnFallbackDecision.DeferUntil(Long.MAX_VALUE),
            nextVpnFallback(session, VpnFallbackFailure.START_FAILED, setOf(0, 1, 2), nowElapsedMs = Long.MAX_VALUE - 1))
    }

    @Test fun negativePreferredAvailabilityTimestampFailsClosed() {
        val session = VpnFallbackSession(4, 2, 0, automaticIntent = true)
        assertEquals(VpnFallbackDecision.NoAction,
            recoverPreferredVpnProfile(session, setOf(0, 2), true, -1, 70_000))
    }

    @Test fun preferredRecoveryRequiresStableAvailabilityAndAutomaticIntent() {
        val session = VpnFallbackSession(4, 2, 0, automaticIntent = true)
        assertEquals(VpnFallbackDecision.NoAction,
            recoverPreferredVpnProfile(session, setOf(0, 2), true, 10_000, 69_999))
        assertEquals(VpnFallbackDecision.RecoverPreferred(2),
            recoverPreferredVpnProfile(session, setOf(0, 2), true, 10_000, 70_000))
        assertEquals(VpnFallbackDecision.NoAction,
            recoverPreferredVpnProfile(session.copy(manualOverride = true), setOf(0, 2), true, 10_000, 70_000))
    }
}

class VpnFallbackRuntimeGateTest {
    private fun allowed(
        activeProfile: Int? = 2,
        mode: String = TUNNEL_MODE_VPN,
        reason: TunnelStopReason? = TunnelStopReason.TransportLost,
        confirmed: Boolean = true,
        endpointHealthConfirmed: Boolean = false,
        network: Boolean = true,
        stop: Boolean = false,
        paused: Boolean = false,
        trusted: Boolean = false,
        captcha: Boolean = false,
        yield: Boolean = false,
    ) = shouldAttemptVpnFallback(
        activeProfile, mode, reason, confirmed, network, stop, paused, trusted, captcha, yield,
    )

    @Test fun onlyConfirmedVpnTransportLossCanStartFallback() {
        assertEquals(true, allowed())
        assertEquals(false, allowed(reason = TunnelStopReason.User))
        assertEquals(false, allowed(reason = TunnelStopReason.CriticalError))
        assertEquals(true, allowed(reason = TunnelStopReason.StartFailed))
        assertEquals(false, allowed(reason = TunnelStopReason.StartFailed, confirmed = false))
        assertEquals(false, allowed(confirmed = false))
        assertEquals(false, allowed(mode = TUNNEL_MODE_SOCKS5))
        assertEquals(true, allowed(activeProfile = 0))
        assertEquals(false, allowed(activeProfile = null))
    }

    @Test fun runtimeSafetyBlocksPreventFallback() {
        assertEquals(false, allowed(network = false))
        assertEquals(false, allowed(stop = true))
        assertEquals(false, allowed(paused = true))
        assertEquals(false, allowed(trusted = true))
        assertEquals(false, allowed(captcha = true))
        assertEquals(false, allowed(yield = true))
    }
}


class VpnFallbackAttemptGateTest {
    @Test fun claimsEachProfileOncePerGenerationAndRejectsStaleGenerations() {
        val gate = VpnFallbackAttemptGate()
        assertEquals(false, gate.claim(0L, 0))
        assertEquals(false, gate.claim(-1L, 0))
        assertEquals(true, gate.claim(10L, 2))
        assertEquals(true, gate.attempted(10L, 2))
        assertEquals(false, gate.claim(10L, 2))
        assertEquals(true, gate.claim(10L, 0))
        assertEquals(false, gate.claim(9L, 3))
        assertEquals(setOf(2, 0), gate.attemptedProfiles(10L))
        assertEquals(true, gate.claim(11L, 1))
        assertEquals(false, gate.attempted(10L, 2))
        assertEquals(setOf(1), gate.attemptedProfiles(11L))
    }

    @Test fun concurrentClaimsForSameProfileHaveSingleWinner() {
        val gate = VpnFallbackAttemptGate()
        val claims = java.util.concurrent.CountDownLatch(1)
        val results = java.util.Collections.synchronizedList(mutableListOf<Boolean>())
        val workers = (0 until 16).map {
            Thread {
                claims.await()
                results += gate.claim(42L, 0)
            }.apply { start() }
        }
        claims.countDown()
        workers.forEach(Thread::join)
        assertEquals(1, results.count { it })
        assertEquals(15, results.count { !it })
    }
}

 
class VpnPreferredRecoveryRuntimeGateTest {
    private fun allowed(
        activeProfile: Int? = 0,
        preferredProfile: Int? = 2,
        mode: String = TUNNEL_MODE_VPN,
        running: Boolean = true,
        confirmed: Boolean = true,
        network: Boolean = true,
        stop: Boolean = false,
        paused: Boolean = false,
        trusted: Boolean = false,
        captcha: Boolean = false,
        yield: Boolean = false,
    ) = shouldRunPreferredVpnRecovery(
        activeProfile, preferredProfile, mode, running, confirmed, endpointHealthConfirmed, network,
        stop, paused, trusted, captcha, yield,
    )

    @Test fun onlyConfirmedFallbackVpnCanRecoverPreferredProfile() {
        assertEquals(false, allowed()) // Unknown preferred-endpoint health must fail closed.
        assertEquals(true, allowed(endpointHealthConfirmed = true))
        assertEquals(false, allowed(activeProfile = null))
        assertEquals(false, allowed(preferredProfile = null))
        assertEquals(false, allowed(activeProfile = 2))
        assertEquals(false, allowed(mode = TUNNEL_MODE_SOCKS5))
        assertEquals(false, allowed(activeProfile = -1))
        assertEquals(false, allowed(activeProfile = VPN_PROFILE_COUNT))
        assertEquals(false, allowed(preferredProfile = -1))
        assertEquals(false, allowed(preferredProfile = VPN_PROFILE_COUNT))
        assertEquals(false, allowed(running = false))
        assertEquals(false, allowed(confirmed = false))
        assertEquals(false, allowed(network = false))
    }

    @Test fun userAndPolicyStatesBlockPreferredRecovery() {
        assertEquals(false, allowed(stop = true))
        assertEquals(false, allowed(paused = true))
        assertEquals(false, allowed(trusted = true))
        assertEquals(false, allowed(captcha = true))
        assertEquals(false, allowed(yield = true))
    }
}
