package com.wdtt.plus

import org.junit.Assert.assertEquals
import org.junit.Test

class TunnelNotificationBrandingTest {
    @Test
    fun notificationTitleUsesAlexHost31AndSelectedProfile() {
        assertEquals("AlexHost31 · VPN1", tunnelNotificationTitle("VPN1"))
        assertEquals("AlexHost31 · Рабочий", tunnelNotificationTitle("Рабочий"))
    }
}
