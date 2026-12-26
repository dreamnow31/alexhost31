package com.wdtt.plus.account

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import javax.crypto.spec.SecretKeySpec

class WdttOfflinePreviewTest {
    @Test
    fun createsStablePseudonymousPreviewWithoutExposingLegacyCredentials() {
        val database = """
            {
              "main_password":"do-not-copy-admin-secret",
              "passwords":{
                "old-client-secret":{
                  "label":"Family device",
                  "expires_at":2000000000,
                  "is_deactivated":false,
                  "device_id":"old-device-id",
                  "down_bytes":1200,
                  "up_bytes":3400,
                  "limits":{"quota_mode":"total","quota_bytes":100000,"used_bytes":4600},
                  "traffic":[{"date":"2026-12-25","down_bytes":100,"up_bytes":200}]
                },
                "expired-secret":{
                  "label":"Expired user",
                  "expires_at":100,
                  "is_deactivated":false,
                  "device_id":"",
                  "down_bytes":0,
                  "up_bytes":0
                },
                "disabled-secret":{
                  "label":"Disabled user",
                  "expires_at":0,
                  "is_deactivated":true,
                  "device_id":"",
                  "down_bytes":0,
                  "up_bytes":0
                }
              },
              "devices":{"old-device-id":{"name":"Phone","model":"Model X"}}
            }
        """.trimIndent().toByteArray()
        val key = SecretKeySpec(ByteArray(32) { (it + 1).toByte() }, "HmacSHA256")
        val first = WdttOfflinePreview.build(database, "region-a", key, 1_900_000_000L)
        val again = WdttOfflinePreview.build(database, "region-a", key, 1_900_000_000L)
        val otherSource = WdttOfflinePreview.build(database, "region-b", key, 1_900_000_000L)

        assertEquals(3, first.totalClients)
        assertEquals(1, first.activeClients)
        assertEquals(1, first.expiredClients)
        assertEquals(1, first.disabledClients)
        assertEquals(1, first.boundDevices)
        assertEquals(first.clients.map { it.fingerprint }, again.clients.map { it.fingerprint })
        val family = first.clients.first { it.label == "Family device" }
        val familyAgain = again.clients.first { it.label == "Family device" }
        val familyOtherSource = otherSource.clients.first { it.label == "Family device" }
        assertEquals(family.fingerprint, familyAgain.fingerprint)
        assertNotEquals(family.fingerprint, familyOtherSource.fingerprint)
        assertEquals("Phone", family.deviceName)
        assertTrue(first.clients.none { it.fingerprint.contains("old-client-secret") })
        val rendered = first.toString()
        assertTrue(!rendered.contains("do-not-copy-admin-secret"))
        assertTrue(!rendered.contains("old-client-secret"))
        assertTrue(!rendered.contains("old-device-id"))
    }

    @Test
    fun rejectsMalformedSchemaAndOutOfRangeCounters() {
        val key = SecretKeySpec(ByteArray(32) { 7 }, "HmacSHA256")
        val malformed = """{"main_password":"x","passwords":{"a":{"down_bytes":-1}},"devices":{}}""".toByteArray()
        org.junit.Assert.assertThrows(IllegalArgumentException::class.java) {
            WdttOfflinePreview.build(malformed, "region-a", key, 1_900_000_000L)
        }
    }

    @Test
    fun rejectsInvalidSourceIdsAndOversizedDatabases() {
        val key = SecretKeySpec(ByteArray(32) { 3 }, "HmacSHA256")
        val minimal = """{"main_password":"x","passwords":{},"devices":{}}""".toByteArray()
        org.junit.Assert.assertThrows(IllegalArgumentException::class.java) {
            WdttOfflinePreview.build(minimal, "../region", key, 1_900_000_000L)
        }
        org.junit.Assert.assertThrows(IllegalArgumentException::class.java) {
            WdttOfflinePreview.build(ByteArray(5_000_001), "region-a", key, 1_900_000_000L)
        }
    }
}
