package com.wdtt.plus

import android.content.Context
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class TunnelAutomationRuntimeInstrumentedTest {
    @Test
    fun explicitManualReconnectClearsDurableDisconnectSuppression() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val wasSuppressed = TunnelAutomationRuntime.isManualDisconnectSuppressed(context)
        try {
            MainActivity.suppressPreferredVpnAutoStartForProcess(context)
            assertTrue(TunnelAutomationRuntime.isManualDisconnectSuppressed(context))

            assertTrue(MainActivity.allowPreferredVpnAutoStartAfterManualConnect(context))
            assertFalse(TunnelAutomationRuntime.isManualDisconnectSuppressed(context))
        } finally {
            if (wasSuppressed) {
                MainActivity.suppressPreferredVpnAutoStartForProcess(context)
            } else {
                MainActivity.allowPreferredVpnAutoStartAfterManualConnect(context)
            }
        }
    }
}
