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

    @Test
    fun dashboardLoadFinishesOnlyForItsSessionOrAfterLogout() {
        assertTrue(shouldFinishAccountDashboardLoad("session-a", "session-a"))
        assertTrue(shouldFinishAccountDashboardLoad(null, "session-a"))
        assertFalse(shouldFinishAccountDashboardLoad("session-b", "session-a"))
        assertFalse(shouldFinishAccountDashboardLoad("", "session-a"))
    }

    @Test
    fun passwordVisibilityIsResetWheneverTheAccountSessionEnds() {
        assertFalse(accountPasswordVisibleForSession(null, currentlyVisible = true))
        assertFalse(accountPasswordVisibleForSession("", currentlyVisible = true))
        assertTrue(accountPasswordVisibleForSession("session-a", currentlyVisible = true))
        assertFalse(accountPasswordVisibleForSession("session-a", currentlyVisible = false))
    }
}
