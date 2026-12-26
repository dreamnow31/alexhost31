package com.wdtt.plus

import org.junit.Assert.assertEquals
import org.junit.Test

class QuickToggleTileBrandingTest {
    @Test
    fun inactiveTileUsesCurrentAppBrand() {
        assertEquals(
            "AlexHost31",
            quickToggleTileLabel(
                waiting = false,
                running = false,
                profileIsDefault = true,
                profileLabel = "VPN1",
            ),
        )
    }

    @Test
    fun defaultProfileKeepsAppBrandAndProfileName() {
        assertEquals(
            "AlexHost31 VPN1",
            quickToggleTileLabel(
                waiting = false,
                running = true,
                profileIsDefault = true,
                profileLabel = "VPN1",
            ),
        )
    }

    @Test
    fun customProfileUsesItsDisplayName() {
        assertEquals(
            "Рабочий",
            quickToggleTileLabel(
                waiting = false,
                running = true,
                profileIsDefault = false,
                profileLabel = "Рабочий",
            ),
        )
    }

    @Test
    fun waitingStateTakesPriorityOverConnectionLabels() {
        assertEquals(
            "Ожидание",
            quickToggleTileLabel(
                waiting = true,
                running = false,
                profileIsDefault = true,
                profileLabel = "VPN1",
            ),
        )
    }
}
