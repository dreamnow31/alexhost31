package com.wdtt.plus.account

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class AccountLogoutTest {
    @Test
    fun clearsLocalSessionWhenRemoteLogoutFails() = runBlocking {
        var cleared = false
        logoutAndClearLocalSession(
            remoteLogout = { throw IllegalStateException("network unavailable") },
            clearLocalSession = { cleared = true },
        )
        assertTrue(cleared)
    }

    @Test
    fun clearsLocalSessionBeforePropagatingCancellation() {
        var cleared = false
        var cancelled = false
        try {
            runBlocking {
                logoutAndClearLocalSession(
                    remoteLogout = { throw CancellationException("screen disposed") },
                    clearLocalSession = { cleared = true },
                )
            }
        } catch (_: CancellationException) {
            cancelled = true
        }
        assertTrue("local session must be cleared", cleared)
        assertTrue("cancellation must still propagate", cancelled)
    }

    @Test
    fun reportsLocalCleanupFailureInsteadOfPretendingLogoutSucceeded() {
        val message = try {
            runBlocking {
                logoutAndClearLocalSession(
                    remoteLogout = {},
                    clearLocalSession = { throw IllegalStateException("storage unavailable") },
                )
            }
            throw AssertionError("Expected local cleanup failure")
        } catch (expected: IllegalStateException) {
            expected.message
        }
        assertEquals("storage unavailable", message)
    }
}
