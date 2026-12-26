package com.wdtt.plus

import java.io.ByteArrayInputStream
import java.io.IOException
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test

class AdminConsoleApiTest {
    @Test
    fun adminApiResponseReaderPreservesValidUnicodeUtf8() {
        val expected = """{"message":"Проверка"}"""
        assertEquals(
            expected,
            readBoundedAdminApiResponse(ByteArrayInputStream(expected.toByteArray(Charsets.UTF_8))),
        )
    }

    @Test
    fun adminApiResponseReaderRejectsOversizedBodies() {
        val oversized = ByteArray(2 * 1024 * 1024 + 1)
        assertThrows(IOException::class.java) {
            readBoundedAdminApiResponse(ByteArrayInputStream(oversized))
        }
    }

    @Test
    fun adminApiResponseReaderRejectsMalformedUtf8() {
        val malformed = byteArrayOf(0xC3.toByte(), 0x28)
        assertThrows(IOException::class.java) {
            readBoundedAdminApiResponse(ByteArrayInputStream(malformed))
        }
    }

    @Test
    fun adminApiResponseReaderAcceptsEmptyBodies() {
        assertEquals("", readBoundedAdminApiResponse(ByteArrayInputStream(byteArrayOf())))
    }

    @Test
    fun adminTarvisOperationParserRejectsCoercedAndMalformedFields() {
        val valid = JSONObject()
            .put("operation_id", "123e4567-e89b-12d3-a456-426614174000")
            .put("target_region_id", "eu-central")
            .put("state", "staged")
            .put("client_count", 1)
        assertEquals(1, parseAdminTarvisImportOperation(valid).clientCount)

        val coerced = JSONObject(valid.toString()).put("client_count", "1")
        assertThrows(IllegalArgumentException::class.java) {
            parseAdminTarvisImportOperation(coerced)
        }
        val invalidId = JSONObject(valid.toString()).put("operation_id", "../other")
        assertThrows(IllegalArgumentException::class.java) {
            parseAdminTarvisImportOperation(invalidId)
        }
    }

    @Test
    fun adminTarvisStatusParserChecksClientCountTypesAndIndexes() {
        val client = JSONObject()
            .put("client_index", 0)
            .put("source_label", "Тест")
            .put("source_status", "active")
            .put("state", "staged")
            .put("failure_code", "")
        val valid = JSONObject()
            .put("operation_id", "123e4567-e89b-12d3-a456-426614174000")
            .put("target_region_id", "eu-central")
            .put("state", "staged")
            .put("client_count", 1)
            .put("clients", JSONArray().put(client))
        val parsed = parseAdminTarvisImportStatus(valid)
        assertEquals(1, parsed.clients.size)
        assertEquals(null, parsed.failureCode)
        assertEquals(null, parsed.clients.single().failureCode)

        val missingClient = JSONObject(valid.toString()).put("clients", JSONArray())
        assertThrows(IllegalArgumentException::class.java) {
            parseAdminTarvisImportStatus(missingClient)
        }
        val coercedIndex = JSONObject(client.toString()).put("client_index", "0")
        val invalidIndex = JSONObject(valid.toString()).put("clients", JSONArray().put(coercedIndex))
        assertThrows(IllegalArgumentException::class.java) {
            parseAdminTarvisImportStatus(invalidIndex)
        }
        val nonContiguousIndex = JSONObject(client.toString()).put("client_index", 1)
        val nonContiguous = JSONObject(valid.toString()).put("clients", JSONArray().put(nonContiguousIndex))
        assertThrows(IllegalArgumentException::class.java) {
            parseAdminTarvisImportStatus(nonContiguous)
        }
    }


    @Test
    fun adminImportRegionParserRejectsCoercedAndUnavailableRegions() {
        val validRegion = JSONObject()
            .put("id", "eu-central")
            .put("name", "Frankfurt")
            .put("country_code", "DE")
            .put("city", "Frankfurt")
            .put("status", "ready")
            .put("load_percent", 35)
            .put("maintenance", false)
        val parsed = parseAdminImportRegions(JSONObject().put("regions", JSONArray().put(validRegion)))
        assertEquals("eu-central", parsed.single().id)
        assertEquals(35, parsed.single().loadPercent ?: -1)

        val coercedLoad = JSONObject(validRegion.toString()).put("load_percent", "35")
        assertThrows(IllegalArgumentException::class.java) {
            parseAdminImportRegions(JSONObject().put("regions", JSONArray().put(coercedLoad)))
        }
        val maintenance = JSONObject(validRegion.toString()).put("maintenance", true)
        assertThrows(IllegalArgumentException::class.java) {
            parseAdminImportRegions(JSONObject().put("regions", JSONArray().put(maintenance)))
        }
        val duplicate = JSONArray().put(validRegion).put(validRegion)
        assertThrows(IllegalArgumentException::class.java) {
            parseAdminImportRegions(JSONObject().put("regions", duplicate))
        }
    }

}
