package com.wdtt.plus

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class WireGuardPeerHealthPresentationTest {
    @Test
    fun unavailableNativeStatsAreReportedAsUnknown() {
        val result = presentWireGuardPeerHealth(null, nowEpochMillis = 1_000_000L)
        assertEquals("Нет данных", result.status)
        assertTrue(result.details.contains("не подтверждает отказ"))
    }

    @Test
    fun recentHandshakeIncludesNativeCounters() {
        val result = presentWireGuardPeerHealth(
            WireGuardPeerStatsSnapshot(12_345L, 67_890L, 990_000L),
            nowEpochMillis = 1_000_000L,
        )
        assertEquals("Недавний handshake", result.status)
        assertTrue(result.details.contains("RX=12345 байт"))
        assertTrue(result.details.contains("TX=67890 байт"))
        assertTrue(result.details.contains("10 с назад"))
    }

    @Test
    fun staleHandshakeIsExplicitlyNotAnAutomaticFailure() {
        val result = presentWireGuardPeerHealth(
            WireGuardPeerStatsSnapshot(1L, 2L, 700_000L),
            nowEpochMillis = 1_000_000L,
        )
        assertEquals("Устаревший handshake", result.status)
        assertTrue(result.details.contains("простаивающий peer"))
    }

    @Test
    fun missingHandshakeAndInvalidStatsRemainDistinct() {
        val noHandshake = presentWireGuardPeerHealth(
            WireGuardPeerStatsSnapshot(0L, 0L, 0L),
            nowEpochMillis = 1_000_000L,
        )
        assertEquals("Handshake ещё не зафиксирован", noHandshake.status)

        val invalid = presentWireGuardPeerHealth(
            WireGuardPeerStatsSnapshot(-1L, 0L, 900_000L),
            nowEpochMillis = 1_000_000L,
        )
        assertEquals("Некорректные данные", invalid.status)
    }
}
