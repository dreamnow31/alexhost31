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
        assertEquals(
            "25.12.2026 15:30",
            formatBillingHistoryDate("2026-12-25T18:30:00+03:00", ZoneId.of("UTC")),
        )
    }

    @Test
    fun appliesDaylightSavingTransitionsInTheRequestedTimeZone() {
        val berlin = ZoneId.of("Europe/Berlin")
        assertEquals("29.03.2026 01:30", formatBillingHistoryDate("2026-03-29T00:30:00Z", berlin))
        assertEquals("29.03.2026 03:30", formatBillingHistoryDate("2026-03-29T01:30:00Z", berlin))
        assertEquals("25.10.2026 02:30", formatBillingHistoryDate("2026-10-25T00:30:00Z", berlin))
        assertEquals("25.10.2026 02:30", formatBillingHistoryDate("2026-10-25T01:30:00Z", berlin))
    }

    @Test
    fun formatsDateOnlyAndPreservesUnrecognizedServerValues() {
        assertEquals("25.12.2026", formatBillingHistoryDate("2026-12-25", ZoneId.of("UTC")))
        assertEquals("legacy-date", formatBillingHistoryDate("legacy-date", ZoneId.of("UTC")))
        assertEquals("Дата не указана", formatBillingHistoryDate(" ", ZoneId.of("UTC")))
    }
}
