package com.wdtt.plus

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Test

class AccountRegionApiTest {
    @Test
    fun `account location list parses load and maintenance state`() {
        val catalog = parseAccountLocationCatalog(JSONObject(
            """{"locations":[{"id":"de-fra-1","name":"Germany — Frankfurt","country_code":"DE","city":"Frankfurt","status":"available","load_percent":42,"maintenance":false}],"generated_at":"2026-12-24T12:00:00Z"}"""
        ))

        assertEquals(1, catalog.locations.size)
        assertEquals("de-fra-1", catalog.locations.single().id)
        assertEquals("Germany — Frankfurt", catalog.locations.single().name)
        assertEquals(42, catalog.locations.single().loadPercent)
        assertEquals(false, catalog.locations.single().maintenance)
        assertEquals("2026-12-24T12:00:00Z", catalog.generatedAt)
    }

    @Test
    fun `busy locations are accepted as a distinct status`() {
        val catalog = parseAccountLocationCatalog(JSONObject(
            """{"locations":[{"id":"de-fra-1","name":"Frankfurt","country_code":"DE","city":"Frankfurt","status":"busy","load_percent":95,"maintenance":false}]}"""
        ))
        assertEquals("busy", catalog.locations.single().status)
        assertEquals(95, catalog.locations.single().loadPercent)
    }

    @Test
    fun `account location list supports unknown load and empty catalog`() {
        val catalog = parseAccountLocationCatalog(JSONObject(
            """{"locations":[{"id":"nl-ams","name":"Netherlands — Amsterdam","country_code":"NL","city":"Amsterdam","status":"available","load_percent":null,"maintenance":false}]}"""
        ))
        assertNull(catalog.locations.single().loadPercent)
        assertNull(catalog.generatedAt)

        val empty = parseAccountLocationCatalog(JSONObject("""{"locations":[]}"""))
        assertEquals(0, empty.locations.size)
    }

    @Test
    fun `account location list rejects malformed or unsafe server data`() {
        val invalid = listOf(
            """{"locations":[{"id":"../admin","name":"Bad","country_code":"DE","city":"Frankfurt","status":"available","load_percent":0,"maintenance":false}]}""",
            """{"locations":[{"id":"de-fra-1","name":"Frankfurt","country_code":"DE","city":"Frankfurt","status":"available","load_percent":101,"maintenance":false}]}""",
            """{"locations":[{"id":"de-fra-1","name":"Frankfurt","country_code":"DE","city":"Frankfurt","status":"unknown","load_percent":0,"maintenance":false}]}""",
            """{"locations":[{"id":"de-fra-1","name":"Frankfurt","country_code":"Germany","city":"Frankfurt","status":"available","load_percent":0,"maintenance":false}]}"""
        )
        invalid.forEach { raw ->
            assertThrows(AccountApiException::class.java) {
                parseAccountLocationCatalog(JSONObject(raw))
            }
        }
    }

    @Test
    fun `account location list enforces response size limit`() {
        val locations = (0..128).joinToString(",") { index ->
            """{"id":"de-fra-$index","name":"Frankfurt $index","country_code":"DE","city":"Frankfurt","status":"available","load_percent":null,"maintenance":false}"""
        }
        assertThrows(AccountApiException::class.java) {
            parseAccountLocationCatalog(JSONObject("""{"locations":[$locations]}"""))
        }
    }
}
