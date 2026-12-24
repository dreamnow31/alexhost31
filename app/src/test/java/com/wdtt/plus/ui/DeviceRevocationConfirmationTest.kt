package com.wdtt.plus.ui

import org.junit.Assert.assertTrue
import org.junit.Test

class DeviceRevocationConfirmationTest {
    @Test
    fun `confirmation identifies device and explains vpn access is revoked`() {
        val message = deviceRevocationConfirmationMessage("Pixel 9")

        assertTrue(message.contains("Pixel 9"))
        assertTrue(message.contains("VPN"))
        assertTrue(message.contains("потеряет доступ к аккаунту"))
    }

    @Test
    fun `confirmation clarifies account itself is not deleted`() {
        val message = deviceRevocationConfirmationMessage("Windows PC")

        assertTrue(message.contains("не удаляет сам аккаунт"))
    }
}
