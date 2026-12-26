package com.wdtt.plus.ui

import org.junit.Assert.assertEquals
import org.junit.Test
import java.time.ZoneId

class BillingHistoryDatePresentationTest {
    @Test
    fun formatsIsoTimestampInTheRequestedTimeZone() {
        assertEquals(
            "25.12.2026 15:30",
            formatBillingHistoryDate("2026-12-25T15:30:00Z", ZoneId.of("UTC")),
        )
        assertEquals(
            "25.12.2026 16:30",
            formatBillingHistoryDate("2026-12-25T15:30:00Z", ZoneId.of("Europe/Berlin")),
        )
    }

    @Test
    fun formatsDateOnlyAndPreservesUnrecognizedServerValues() {
        assertEquals("25.12.2026", formatBillingHistoryDate("2026-12-25", ZoneId.of("UTC")))
        assertEquals("legacy-date", formatBillingHistoryDate("legacy-date", ZoneId.of("UTC")))
        assertEquals("Дата не указана", formatBillingHistoryDate(" ", ZoneId.of("UTC")))
    }
}
