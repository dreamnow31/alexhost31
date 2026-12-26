package com.wdtt.plus

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class TunnelPrimaryFallbackPolicyTest {
    @Test
    fun secondaryVpnFailuresFallBackToPrimaryProfile() {
        val failures = listOf(
            TunnelStopReason.VpnStoppedExternally,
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
            TunnelStopReason.TrustedWifi,
            TunnelStopReason.CaptchaCancelled,
            TunnelStopReason.VpnSlotTransferred,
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
