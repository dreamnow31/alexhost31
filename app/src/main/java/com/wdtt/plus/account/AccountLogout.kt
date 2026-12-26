package com.wdtt.plus.account

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.withContext

/**
 * A failed remote logout must not keep a valid local token on this device.
 * Local cleanup also runs when the UI coroutine is cancelled during the request.
 */
internal suspend fun logoutAndClearLocalSession(
    remoteLogout: suspend () -> Unit,
    clearLocalSession: suspend () -> Unit,
) {
    try {
        remoteLogout()
    } catch (error: Exception) {
        if (error is CancellationException) throw error
        // The server may be unreachable; local logout must still complete.
    } finally {
        withContext(NonCancellable) {
            clearLocalSession()
        }
    }
}
