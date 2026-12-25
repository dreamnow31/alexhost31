package com.wdtt.plus.ui

import com.wdtt.plus.account.isExpectedAccountSession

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
            clearSession = { localSessionCleared = true },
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

        assertFalse(isExpectedAccountSession(storedToken, requestToken))
    }

    @Test
    fun unauthorizedResponseCanFinishInvalidationAfterSessionWasAlreadyCleared() {
        assertTrue(isExpectedAccountSession(null, "expired-session").not())
    }

    @Test
    fun unauthorizedResponseInvalidatesOnlyTheMatchingSession() {
        val storedToken = "current-session"
        val requestToken = "current-session"

        assertTrue(isExpectedAccountSession(storedToken, requestToken))
    }

    @Test
    fun currentLogoutStillClearsTheLocalSession() = runBlocking {
        var activeToken: String? = "current-session"
        var localSessionCleared = false

        val result = performAccountLogout(
            token = "current-session",
            logout = { },
            clearSession = { localSessionCleared = true; activeToken = null },
            isCurrentSession = { activeToken == "current-session" },
        )

        assertTrue(result == true)
        assertTrue(localSessionCleared)
        assertNull(activeToken)
    }
}
