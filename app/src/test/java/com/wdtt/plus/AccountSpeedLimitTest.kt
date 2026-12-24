package com.wdtt.plus

import com.wdtt.plus.ui.formatAccountSpeedLimit
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Test

class AccountSpeedLimitTest {
    @Test fun `account summary parses fractional Mbps without rounding`() {
        val summary = parseAccountSummary(JSONObject("""{"max_client_mbps":0.1,"plan_name":"Base"}"""))
        assertEquals(0.1, summary.maxClientMbps!!, 0.0000001)
        assertEquals("Base", summary.planName)
    }

    @Test fun `missing speed is unknown rather than a fabricated default`() {
        val summary = parseAccountSummary(JSONObject("""{"plan_name":"Base"}"""))
        assertNull(summary.maxClientMbps)
        assertEquals("Неизвестно", formatAccountSpeedLimit(summary.maxClientMbps))
    }

    @Test fun `invalid speed values are rejected`() {
        for (value in listOf("-0.1", "0.001", "0.099", "0.1001", "10000.001", "10001")) {
            assertThrows(AccountApiException::class.java) {
                parseAccountSummary(JSONObject("""{"max_client_mbps":$value}"""))
            }
        }
    }

    @Test fun `display preserves fractional values and unlimited state`() {
        assertEquals("0,1 Мбит/с", formatAccountSpeedLimit(0.1))
        assertEquals("100,5 Мбит/с", formatAccountSpeedLimit(100.5))
        assertEquals("без ограничений", formatAccountSpeedLimit(0.0))
        assertEquals("Неизвестно", formatAccountSpeedLimit(null))
    }
}
