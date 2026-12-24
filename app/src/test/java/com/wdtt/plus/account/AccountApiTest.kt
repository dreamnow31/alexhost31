package com.wdtt.plus.account

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class AccountApiTest {
    @Test
    fun parsesAccountSummaryWithoutInventingUnavailableValues() {
        val summary = AccountApi.parseAccountSummary(JSONObject().put("balance_rub", 125.5))

        assertEquals(125.5, summary.balanceRub!!, 0.001)
        assertNull(summary.subscriptionStatus)
        assertNull(summary.remainingDays)
        assertNull(summary.trafficUsedBytes)
        assertNull(summary.trafficQuotaBytes)
        assertNull(summary.pingMs)
        assertNull(summary.deviceCount)
        assertNull(summary.planName)
    }

    @Test
    fun parsesAllDashboardFieldsFromServerResponse() {
        val summary = AccountApi.parseAccountSummary(
            JSONObject()
                .put("balance_rub", 300.0)
                .put("subscription_status", "active")
                .put("remaining_days", 12)
                .put("traffic_used_bytes", 1_000_000_000L)
                .put("traffic_quota_bytes", 5_000_000_000L)
                .put("ping_ms", 34)
                .put("device_count", 7)
                .put("plan_name", "Основной")
        )

        assertEquals(300.0, summary.balanceRub!!, 0.001)
        assertEquals("active", summary.subscriptionStatus)
        assertEquals(12L, summary.remainingDays)
        assertEquals(1_000_000_000L, summary.trafficUsedBytes)
        assertEquals(5_000_000_000L, summary.trafficQuotaBytes)
        assertEquals(34L, summary.pingMs)
        assertEquals(7, summary.deviceCount)
        assertEquals("Основной", summary.planName)
    }
}
