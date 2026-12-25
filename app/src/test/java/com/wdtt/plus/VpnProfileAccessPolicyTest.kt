package com.wdtt.plus

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class VpnProfileAccessPolicyTest {
    @Test
    fun userCannotEditVpn1ButCanUseOtherProfiles() {
        assertFalse(canEditVpnProfile(0, "user"))
        assertTrue(canEditVpnProfile(1, "user"))
        assertTrue(canEditVpnProfile(2, "user"))
    }

    @Test
    fun administratorRetainsFullAccessIncludingVpn1() {
        assertTrue(canEditVpnProfile(0, "admin"))
        assertTrue(canEditVpnProfile(1, "admin"))
        assertTrue(canEditVpnProfile(2, "admin"))
    }
}
