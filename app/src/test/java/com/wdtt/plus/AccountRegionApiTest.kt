package com.wdtt.plus

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Test

class AccountRegionApiTest {
    @Test
    fun `region catalog parses availability load and current location`() {
        val catalog = parseAccountRegionCatalog(JSONObject(
            """{"regions":[{"id":"de-frankfurt","display_name":"Frankfurt","country_code":"DE","status":"online","available":true,"load_percent":21,"active_clients":10,"capacity_clients":100}],"current_region":{"region_id":"de-frankfurt","display_name":"Frankfurt","country_code":"DE","status":"active"},"heartbeat_ttl_seconds":120}"""
        ))

        assertEquals(1, catalog.regions.size)
        assertEquals("de-frankfurt", catalog.regions.single().id)
        assertEquals(21, catalog.regions.single().loadPercent)
        assertEquals(true, catalog.regions.single().available)
        assertEquals("de-frankfurt", catalog.currentRegion?.regionId)
        assertEquals(120L, catalog.heartbeatTtlSeconds)
    }

    @Test
    fun `region catalog supports account without active location`() {
        val catalog = parseAccountRegionCatalog(JSONObject(
            """{"regions":[],"current_region":null,"heartbeat_ttl_seconds":120}"""
        ))
        assertEquals(0, catalog.regions.size)
        assertNull(catalog.currentRegion)
    }

    @Test
    fun `region catalog rejects malformed or unsafe server data`() {
        val invalid = listOf(
            """{"regions":[{"id":"../admin","display_name":"Bad","country_code":"DE","status":"online","available":true,"load_percent":0,"active_clients":0,"capacity_clients":0}],"current_region":null,"heartbeat_ttl_seconds":120}""",
            """{"regions":[{"id":"de-frankfurt","display_name":"Frankfurt","country_code":"DE","status":"online","available":true,"load_percent":101,"active_clients":0,"capacity_clients":0}],"current_region":null,"heartbeat_ttl_seconds":120}""",
            """{"regions":[{"id":"de-frankfurt","display_name":"Frankfurt","country_code":"DE","status":"unknown","available":true,"load_percent":0,"active_clients":0,"capacity_clients":0}],"current_region":null,"heartbeat_ttl_seconds":120}""",
            """{"regions":[],"current_region":null,"heartbeat_ttl_seconds":0}"""
        )
        invalid.forEach { raw ->
            assertThrows(AccountApiException::class.java) {
                parseAccountRegionCatalog(JSONObject(raw))
            }
        }
    }

    @Test
    fun `region move parser accepts queued and completed operations`() {
        val queued = parseAccountRegionMove(JSONObject(
            """{"queued":true,"operation":{"operation_id":"move-123","source_region_id":"de-frankfurt","target_region_id":"nl-amsterdam","status":"requested","expires_at":"2027-01-01T00:00:00Z"}}"""
        ))
        assertEquals("requested", queued.status)
        assertEquals("nl-amsterdam", queued.targetRegionId)

        val completed = parseAccountRegionMove(JSONObject(
            """{"operation":{"operation_id":"move-123","source_region_id":"de-frankfurt","target_region_id":"nl-amsterdam","status":"completed"}}"""
        ))
        assertEquals("completed", completed.status)
    }

    @Test
    fun `region move parser rejects unknown status and invalid target`() {
        for (raw in listOf(
            """{"operation":{"operation_id":"move-123","target_region_id":"nl-amsterdam","status":"unknown"}}""",
            """{"operation":{"operation_id":"move-123","target_region_id":"../bad","status":"requested"}}"""
        )) {
            assertThrows(AccountApiException::class.java) {
                parseAccountRegionMove(JSONObject(raw))
            }
        }
    }
}
