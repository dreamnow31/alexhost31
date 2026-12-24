package com.wdtt.plus

import org.junit.Assert.assertEquals
import org.junit.Test

class WireGuardPeerHealthTest {
    @Test
    fun missingStatisticsAreUnknownRatherThanFailed() {
        assertEquals(
            WireGuardPeerHandshakeState.NO_DATA,
            classifyWireGuardPeerHandshake(null, nowEpochMillis = 1_000_000L),
        )
    }

    @Test
    fun zeroHandshakeIsReportedSeparately() {
        assertEquals(
            WireGuardPeerHandshakeState.NO_HANDSHAKE,
            classifyWireGuardPeerHandshake(
                WireGuardPeerStatsSnapshot(0L, 0L, 0L),
                nowEpochMillis = 1_000_000L,
            ),
        )
    }

    @Test
    fun recentHandshakeIsRecognizedAtWindowBoundary() {
        assertEquals(
            WireGuardPeerHandshakeState.RECENT,
            classifyWireGuardPeerHandshake(
                WireGuardPeerStatsSnapshot(10L, 20L, 820_000L),
                nowEpochMillis = 1_000_000L,
                freshnessWindowMs = 180_000L,
            ),
        )
    }

    @Test
    fun oldHandshakeIsStaleTelemetryNotAutomaticFailure() {
        assertEquals(
            WireGuardPeerHandshakeState.STALE,
            classifyWireGuardPeerHandshake(
                WireGuardPeerStatsSnapshot(10L, 20L, 819_999L),
                nowEpochMillis = 1_000_000L,
                freshnessWindowMs = 180_000L,
            ),
        )
    }

    @Test
    fun futureHandshakeAndInvalidCountersFailClosed() {
        assertEquals(
            WireGuardPeerHandshakeState.INVALID,
            classifyWireGuardPeerHandshake(
                WireGuardPeerStatsSnapshot(0L, 0L, 1_000_001L),
                nowEpochMillis = 1_000_000L,
            ),
        )
        assertEquals(
            WireGuardPeerHandshakeState.INVALID,
            classifyWireGuardPeerHandshake(
                WireGuardPeerStatsSnapshot(-1L, 0L, 900_000L),
                nowEpochMillis = 1_000_000L,
            ),
        )
    }

    @Test
    fun invalidClockAndFreshnessWindowFailClosed() {
        val snapshot = WireGuardPeerStatsSnapshot(1L, 2L, 900_000L)
        assertEquals(
            WireGuardPeerHandshakeState.INVALID,
            classifyWireGuardPeerHandshake(snapshot, nowEpochMillis = -1L),
        )
        assertEquals(
            WireGuardPeerHandshakeState.INVALID,
            classifyWireGuardPeerHandshake(snapshot, nowEpochMillis = 1_000_000L, freshnessWindowMs = 0L),
        )
    }
}
