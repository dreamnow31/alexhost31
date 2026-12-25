package com.wdtt.plus.ui

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AccountHeaderLayoutTest {
    @Test
    fun usesStackedHeaderBelowCompactWidthBreakpoint() {
        assertTrue(accountHeaderUsesCompactLayout(320f))
        assertTrue(accountHeaderUsesCompactLayout(379f))
        assertFalse(accountHeaderUsesCompactLayout(380f))
        assertFalse(accountHeaderUsesCompactLayout(420f))
    }

    @Test
    fun usesSingleColumnSummaryBelowTabletLikeWidth() {
        assertTrue(accountSummaryUsesSingleColumn(360f))
        assertTrue(accountSummaryUsesSingleColumn(419f))
        assertFalse(accountSummaryUsesSingleColumn(420f))
        assertFalse(accountSummaryUsesSingleColumn(600f))
    }
}
