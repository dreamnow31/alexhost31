package com.wdtt.plus

import android.content.Context
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class TunnelManualDisconnectPreferenceTest {
    @Test
    fun manualDisconnectPreferenceIsDurableAndExplicitReconnectClearsIt() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val preferences = context.getSharedPreferences("tunnel_automation_runtime", Context.MODE_PRIVATE)
        val previous = TunnelAutomationRuntime.isManualDisconnectSuppressed(context)
        try {
            assertTrue(TunnelAutomationRuntime.setManualDisconnectSuppressed(context, true))
            assertTrue(preferences.getBoolean("manual_disconnect_suppressed", false))
            assertTrue(TunnelAutomationRuntime.isManualDisconnectSuppressed(context))

            // Read again through the runtime after the synchronous disk commit.
            assertTrue(TunnelAutomationRuntime.setManualDisconnectSuppressed(context, false))
            assertFalse(preferences.getBoolean("manual_disconnect_suppressed", true))
            assertFalse(TunnelAutomationRuntime.isManualDisconnectSuppressed(context))
        } finally {
            TunnelAutomationRuntime.setManualDisconnectSuppressed(context, previous)
        }
    }
}
