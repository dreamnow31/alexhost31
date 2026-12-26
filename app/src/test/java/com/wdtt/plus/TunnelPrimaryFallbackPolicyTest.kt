package com.wdtt.plus

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class TunnelPrimaryFallbackPolicyTest {
    @Test
    fun secondaryVpnFailuresFallBackToPrimaryProfile() {
        val failures = listOf(
            TunnelStopReason.VpnInterfaceLost,
            TunnelStopReason.NetworkRecoveryFailed,
            TunnelStopReason.WakeRecoveryFailed,
            TunnelStopReason.CriticalError,
            TunnelStopReason.RestoreFailed,
            TunnelStopReason.AccessExpired,
        )
        failures.forEach { reason ->
            assertTrue(
                "$reason should fall back from VPN2",
                shouldFallbackToPrimaryVpnProfile(reason, TUNNEL_MODE_VPN, 1),
            )
            assertTrue(
                "$reason should fall back from VPN3",
                shouldFallbackToPrimaryVpnProfile(reason, TUNNEL_MODE_VPN, 2),
            )
        }
    }

    @Test
    fun explicitDisconnectReasonsAreTheOnlyReasonsThatPersistManualSuppression() {
        assertTrue(TunnelStopReason.User.isUserInitiated)
        assertTrue(TunnelStopReason.Shortcut.isUserInitiated)
        listOf(
            TunnelStopReason.CriticalError,
            TunnelStopReason.NetworkRecoveryFailed,
            TunnelStopReason.ProxyCapturedByVpn,
            TunnelStopReason.TrustedWifi,
            TunnelStopReason.VpnSlotTransferred,
        ).forEach { reason -> assertFalse("$reason is not a manual disconnect", reason.isUserInitiated) }
    }

    @Test
    fun primaryVpnDoesNotFallbackToItself() {
        assertFalse(
            shouldFallbackToPrimaryVpnProfile(
                TunnelStopReason.CriticalError,
                TUNNEL_MODE_VPN,
                0,
            ),
        )
    }

    @Test
    fun explicitStopsAndPolicyPausesDoNotFallback() {
        val excluded = listOf(
            TunnelStopReason.User,
            TunnelStopReason.Shortcut,
            TunnelStopReason.ProxyCapturedByVpn,
            TunnelStopReason.TrustedWifi,
            TunnelStopReason.CaptchaCancelled,
            TunnelStopReason.VpnSlotTransferred,
            TunnelStopReason.VpnStoppedExternally,
            TunnelStopReason.VpnSlotUnavailable,
        )
        excluded.forEach { reason ->
            assertFalse(
                "$reason must not start VPN1 automatically",
                shouldFallbackToPrimaryVpnProfile(reason, TUNNEL_MODE_VPN, 2),
            )
        }
    }

    @Test
    fun manualStopOverridesPendingFailureFallback() {
        assertTrue(
            mergePendingTunnelStopReason(
                TunnelStopReason.CriticalError,
                TunnelStopReason.User,
            ) == TunnelStopReason.User,
        )
        assertTrue(
            mergePendingTunnelStopReason(
                TunnelStopReason.NetworkRecoveryFailed,
                TunnelStopReason.Shortcut,
            ) == TunnelStopReason.Shortcut,
        )
    }

    @Test
    fun trustedWifiAndVpnSlotHandoverOverridePendingFailureFallback() {
        assertTrue(
            mergePendingTunnelStopReason(
                TunnelStopReason.CriticalError,
                TunnelStopReason.TrustedWifi,
            ) == TunnelStopReason.TrustedWifi,
        )
        assertTrue(
            mergePendingTunnelStopReason(
                TunnelStopReason.RestoreFailed,
                TunnelStopReason.VpnSlotTransferred,
            ) == TunnelStopReason.VpnSlotTransferred,
        )
        assertTrue(
            mergePendingTunnelStopReason(
                TunnelStopReason.CriticalError,
                TunnelStopReason.VpnStoppedExternally,
            ) == TunnelStopReason.VpnStoppedExternally,
        )
        assertTrue(
            mergePendingTunnelStopReason(
                TunnelStopReason.CriticalError,
                TunnelStopReason.ProxyCapturedByVpn,
            ) == TunnelStopReason.ProxyCapturedByVpn,
        )
    }

    @Test
    fun pendingPolicyOrSlotHandoverCannotBeOverriddenByLaterFailure() {
        assertTrue(
            mergePendingTunnelStopReason(
                TunnelStopReason.TrustedWifi,
                TunnelStopReason.CriticalError,
            ) == TunnelStopReason.TrustedWifi,
        )
        assertTrue(
            mergePendingTunnelStopReason(
                TunnelStopReason.VpnSlotTransferred,
                TunnelStopReason.NetworkRecoveryFailed,
            ) == TunnelStopReason.VpnSlotTransferred,
        )
    }

    @Test
    fun pendingManualStopCannotBeOverriddenByLaterFailure() {
        assertTrue(
            mergePendingTunnelStopReason(
                TunnelStopReason.User,
                TunnelStopReason.CriticalError,
            ) == TunnelStopReason.User,
        )
    }

    @Test
    fun localProxyAndInvalidProfileIndexesNeverFallback() {
        assertFalse(
            shouldFallbackToPrimaryVpnProfile(
                TunnelStopReason.CriticalError,
                TUNNEL_MODE_SOCKS5,
                2,
            ),
        )
        assertFalse(
            shouldFallbackToPrimaryVpnProfile(
                TunnelStopReason.CriticalError,
                TUNNEL_MODE_VPN,
                null,
            ),
        )
        assertFalse(
            shouldFallbackToPrimaryVpnProfile(
                TunnelStopReason.CriticalError,
                TUNNEL_MODE_VPN,
                VPN_PROFILE_COUNT,
            ),
        )
    }
}
