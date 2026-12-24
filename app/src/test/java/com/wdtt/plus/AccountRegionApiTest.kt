package com.wdtt.plus

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Test

class AccountRegionApiTest {
    @Test
    fun `account regions parse canonical backend response and current binding`() {
        val catalog = parseAccountLocationCatalog(JSONObject(
            """{"regions":[{"id":"de-frankfurt","display_name":"Frankfurt","country_code":"DE","status":"online","available":true,"load_percent":42,"active_clients":42,"capacity_clients":100}],"current_region":{"region_id":"de-frankfurt","display_name":"Frankfurt","country_code":"DE","remote_account_ref":"redacted","status":"active"},"heartbeat_ttl_seconds":120}"""
        ))

        assertEquals(1, catalog.locations.size)
        assertEquals("de-frankfurt", catalog.locations.single().id)
        assertEquals("Frankfurt", catalog.locations.single().name)
        assertEquals("DE", catalog.locations.single().countryCode)
        assertEquals("available", catalog.locations.single().status)
        assertEquals(42, catalog.locations.single().loadPercent)
        assertEquals("de-frankfurt", catalog.currentRegionId)
        assertEquals(120, catalog.heartbeatTtlSeconds)
    }

    @Test
    fun `online full regions are busy and offline regions unavailable`() {
        val catalog = parseAccountLocationCatalog(JSONObject(
            """{"regions":[{"id":"de-frankfurt","display_name":"Frankfurt","country_code":"DE","status":"online","available":false,"load_percent":100},{"id":"nl-amsterdam","display_name":"Amsterdam","country_code":"NL","status":"offline","available":false,"load_percent":0}],"current_region":null,"heartbeat_ttl_seconds":120}"""
        ))
        assertEquals("busy", catalog.locations[0].status)
        assertEquals("offline", catalog.locations[1].status)
        assertNull(catalog.currentRegionId)
    }

    @Test
    fun `unknown load and empty regions are supported`() {
        val catalog = parseAccountLocationCatalog(JSONObject(
            """{"regions":[{"id":"nl-amsterdam","display_name":"Amsterdam","country_code":"NL","status":"online","available":true,"load_percent":null}],"current_region":null,"heartbeat_ttl_seconds":120}"""
        ))
        assertNull(catalog.locations.single().loadPercent)
        assertEquals(0, parseAccountLocationCatalog(JSONObject(
            """{"regions":[],"current_region":null,"heartbeat_ttl_seconds":120}"""
        )).locations.size)
    }

    @Test
    fun `account regions reject malformed or inconsistent server data`() {
        val invalid = listOf(
            """{"regions":[{"id":"../admin","display_name":"Bad","country_code":"DE","status":"online","available":true,"load_percent":0}],"heartbeat_ttl_seconds":120}""",
            """{"regions":[{"id":"de-frankfurt","display_name":"Frankfurt","country_code":"DE","status":"online","available":true,"load_percent":101}],"heartbeat_ttl_seconds":120}""",
            """{"regions":[{"id":"de-frankfurt","display_name":"Frankfurt","country_code":"DE","status":"unknown","available":false,"load_percent":0}],"heartbeat_ttl_seconds":120}""",
            """{"regions":[{"id":"de-frankfurt","display_name":"Frankfurt","country_code":"Germany","status":"online","available":true,"load_percent":0}],"heartbeat_ttl_seconds":120}""",
            """{"regions":[{"id":"de-frankfurt","display_name":"Frankfurt","country_code":"DE","status":"offline","available":true,"load_percent":0}],"heartbeat_ttl_seconds":120}""",
            """{"regions":[],"heartbeat_ttl_seconds":5}"""
        )
        invalid.forEach { raw ->
            assertThrows(AccountApiException::class.java) {
                parseAccountLocationCatalog(JSONObject(raw))
            }
        }
    }

    @Test
    fun `account region list enforces response size limit`() {
        val regions = (0..128).joinToString(",") { index ->
            """{"id":"de-region-$index","display_name":"Region $index","country_code":"DE","status":"online","available":true,"load_percent":null}"""
        }
        assertThrows(AccountApiException::class.java) {
            parseAccountLocationCatalog(JSONObject("""{"regions":[$regions],"heartbeat_ttl_seconds":120}"""))
        }
    }
}
