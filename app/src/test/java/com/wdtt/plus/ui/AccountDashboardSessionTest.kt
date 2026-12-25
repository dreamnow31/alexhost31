package com.wdtt.plus.ui

import com.wdtt.plus.account.canClearAccountSession
import com.wdtt.plus.account.canInvalidateAccountSession

import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AccountDashboardSessionTest {
    @Test
    fun staleRequestCannotFinishANewerSessionsBusyState() {
        assertFalse(shouldFinishAccountDashboardLoad("new-session", "old-session"))
    }

    @Test
    fun completedLogoutCanFinishItsOwnBusyStateAfterSessionClears() {
        assertTrue(shouldFinishAccountDashboardLoad(null, "old-session"))
    }

    @Test
    fun staleLogoutDoesNotClearANewerSession() = runBlocking {
        var activeToken = "old-session"
        var localSessionCleared = false

        val result = performAccountLogout(
            token = "old-session",
            logout = { activeToken = "new-session" },
            clearSession = { localSessionCleared = true; true },
            isCurrentSession = { activeToken == "old-session" },
        )

        assertNull(result)
        assertFalse(localSessionCleared)
        assertTrue(activeToken == "new-session")
    }

    @Test
    fun staleUnauthorizedResponseCannotInvalidateNewerSession() {
        val storedToken = "new-session"
        val requestToken = "old-session"

        assertFalse(canInvalidateAccountSession(storedToken, requestToken))
    }

    @Test
    fun tokenlessLogoutCannotClearASessionCreatedAfterItsInitialCheck() {
        assertTrue(canClearAccountSession(null, null))
        assertFalse(canClearAccountSession("new-session", null))
    }

    @Test
    fun logoutWithTokenCanClearOnlyTheSameOrAlreadyClearedSession() {
        assertTrue(canClearAccountSession("old-session", "old-session"))
        assertTrue(canClearAccountSession(null, "old-session"))
        assertFalse(canClearAccountSession("new-session", "old-session"))
    }

    @Test
    fun unauthorizedResponseCanFinishInvalidationAfterSessionWasAlreadyCleared() {
        assertTrue(canInvalidateAccountSession(null, "expired-session"))
    }

    @Test
    fun unauthorizedResponseInvalidatesOnlyTheMatchingSession() {
        val storedToken = "current-session"
        val requestToken = "current-session"

        assertTrue(canInvalidateAccountSession(storedToken, requestToken))
    }

    @Test
    fun logoutDoesNotClearANewSessionWrittenAfterTheInitialCurrentSessionCheck() = runBlocking {
        var storedToken: String? = "old-session"
        var localSessionCleared = false

        val result = performAccountLogout(
            token = "old-session",
            logout = { },
            clearSession = {
                // Simulate a new login winning the race after isCurrentSession()
                // but before the durable compare-and-clear acquires its lock.
                storedToken = "new-session"
                if (canInvalidateAccountSession(storedToken, "old-session")) {
                    storedToken = null
                    localSessionCleared = true
                    true
                } else {
                    false
                }
            },
            isCurrentSession = { storedToken == "old-session" },
        )

        assertNull(result)
        assertFalse(localSessionCleared)
        assertTrue(storedToken == "new-session")
    }

    @Test
    fun currentLogoutStillClearsTheLocalSession() = runBlocking {
        var activeToken: String? = "current-session"
        var localSessionCleared = false

        val result = performAccountLogout(
            token = "current-session",
            logout = { },
            clearSession = { localSessionCleared = true; activeToken = null; true },
            isCurrentSession = { activeToken == "current-session" },
        )

        assertTrue(result == true)
        assertTrue(localSessionCleared)
        assertNull(activeToken)
    }
}
