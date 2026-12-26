package com.wdtt.plus.ui

import java.time.ZoneId
import org.junit.Assert.assertEquals
import org.junit.Test

class AccountBillingHistoryDateTest {
    private val berlin = ZoneId.of("Europe/Berlin")

    @Test
    fun formatsUtcTimestampInTheRequestedLocalTimeZone() {
        assertEquals(
            "26.12.2026 13:30",
            formatBillingHistoryDate("2026-12-26T12:30:00Z", berlin),
        )
    }

    @Test
    fun formatsOffsetTimestampAsTheSameInstant() {
        assertEquals(
            "26.12.2026 13:30",
            formatBillingHistoryDate("2026-12-26T14:30:00+02:00", berlin),
        )
    }

    @Test
    fun formatsDateOnlyWithoutAddingATime() {
        assertEquals("26.12.2026", formatBillingHistoryDate("2026-12-26", berlin))
    }

    @Test
    fun handlesMissingAndUnrecognizedDatesWithoutCrashing() {
        assertEquals("Дата не указана", formatBillingHistoryDate("   ", berlin))
        assertEquals("legacy-date-value", formatBillingHistoryDate("legacy-date-value", berlin))
    }
}
