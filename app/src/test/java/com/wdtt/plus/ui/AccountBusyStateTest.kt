package com.wdtt.plus.ui

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AccountBusyStateTest {
    @Test
    fun busyStateResetsAfterSuccessfulAction() = runBlocking {
        var busy = false
        val result = withAccountBusyState({ busy = it }) {
            assertTrue(busy)
            "loaded"
        }
        assertEquals("loaded", result)
        assertFalse(busy)
    }

    @Test
    fun busyStateResetsWhenActionIsCancelled() = runBlocking {
        var busy = false
        val failure = runCatching {
            withAccountBusyState({ busy = it }) {
                assertTrue(busy)
                throw CancellationException("screen left")
            }
        }.exceptionOrNull()
        assertTrue(failure is CancellationException)
        assertFalse(busy)
    }
}
