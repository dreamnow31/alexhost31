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
    fun stacksHeaderEarlierWhenSystemFontScaleIsLarge() {
        assertFalse(accountHeaderUsesCompactLayout(380f, 1f))
        assertTrue(accountHeaderUsesCompactLayout(455f, 1.2f))
        assertFalse(accountHeaderUsesCompactLayout(456f, 1.2f))
        assertTrue(accountHeaderUsesCompactLayout(380f, 1.5f))
        assertFalse(accountHeaderUsesCompactLayout(380f, 0.85f))
    }

    @Test
    fun usesSingleColumnSummaryBelowCompactWidthBreakpoint() {
        assertTrue(accountSummaryUsesSingleColumn(360f))
        assertTrue(accountSummaryUsesSingleColumn(419f))
        assertFalse(accountSummaryUsesSingleColumn(420f))
        assertFalse(accountSummaryUsesSingleColumn(600f))
    }

    @Test
    fun stacksSummaryTilesWhenSystemFontScaleIsLarge() {
        assertTrue(accountSummaryUsesSingleColumn(500f, 1.2f))
        assertFalse(accountSummaryUsesSingleColumn(504f, 1.2f))
        assertTrue(accountSummaryUsesSingleColumn(600f, 1.5f))
        assertFalse(accountSummaryUsesSingleColumn(630f, 1.5f))
        assertFalse(accountSummaryUsesSingleColumn(420f, 0.85f))
    }
}
