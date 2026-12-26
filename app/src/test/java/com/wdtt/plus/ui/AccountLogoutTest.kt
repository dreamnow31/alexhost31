package com.wdtt.plus.ui

import java.io.IOException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertTrue
import org.junit.Test

class AccountLogoutTest {
    @Test
    fun successfulRemoteLogoutClearsLocalSession() = runBlocking {
        var cleared = false
        var requestedToken: String? = null

        val confirmed = performAccountLogout(
            token = "session-token",
            logout = { requestedToken = it },
            clearSession = { cleared = true; true },
        )

        assertTrue(confirmed == true)
        assertTrue(cleared)
        assertTrue(requestedToken == "session-token")
    }

    @Test
    fun failedRemoteLogoutStillClearsLocalSession() = runBlocking {
        var cleared = false

        val confirmed = performAccountLogout(
            token = "expired-or-offline-token",
            logout = { throw IOException("network unavailable") },
            clearSession = { cleared = true; true },
        )

        assertTrue(confirmed == false)
        assertTrue(cleared)
    }

    @Test
    fun cancellationClearsLocalSessionAndDashboardStateBeforePropagating() = runBlocking {
        var cleared = false
        var dashboardCleared = false
        val error = runCatching {
            performAccountLogout(
                token = "session-token",
                logout = { throw CancellationException("screen closed") },
                clearSession = { cleared = true; true },
                onLocalSessionCleared = { dashboardCleared = true },
            )
        }.exceptionOrNull()

        assertTrue(error is CancellationException)
        assertTrue(cleared)
        assertTrue(dashboardCleared)
    }

    @Test
    fun logoutWithoutTokenStillClearsLocalSession() = runBlocking {
        var cleared = false

        val confirmed = performAccountLogout(
            token = null,
            logout = { throw AssertionError("logout API must not be called without a token") },
            clearSession = { cleared = true; true },
        )

        assertTrue(confirmed == true)
        assertTrue(cleared)
    }
}
