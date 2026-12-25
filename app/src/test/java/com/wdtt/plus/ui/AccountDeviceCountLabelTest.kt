package com.wdtt.plus.ui

import org.junit.Assert.assertEquals
import org.junit.Test

class AccountDeviceCountLabelTest {
    @Test
    fun doesNotInventCountsOrAdminLimitsBeforeTheyLoad() {
        assertEquals("— / —", accountDeviceCountLabel(null, null, null))
        assertEquals("2 / —", accountDeviceCountLabel(null, 2, null))
    }

    @Test
    fun prefersServerCountAndDisplaysConfiguredAdminLimit() {
        assertEquals("0 / 100", accountDeviceCountLabel(0, 3, 100))
        assertEquals("3 / 100", accountDeviceCountLabel(null, 3, 100))
    }
}
