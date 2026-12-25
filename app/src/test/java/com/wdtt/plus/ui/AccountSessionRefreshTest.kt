package com.wdtt.plus.ui

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AccountSessionRefreshTest {
    @Test
    fun refreshContinuesOnlyWhileTheSameSessionIsActive() {
        assertTrue(shouldContinueAccountRefresh("session-a", "session-a"))
        assertFalse(shouldContinueAccountRefresh(null, "session-a"))
        assertFalse(shouldContinueAccountRefresh("session-b", "session-a"))
        assertFalse(shouldContinueAccountRefresh("", "session-a"))
    }
}
