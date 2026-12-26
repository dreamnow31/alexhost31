package com.wdtt.plus.account

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class WdttOfflineBackupPreviewBuilderTest {
    @Test
    fun createsSanitizedPreviewAndWipesIdentityKey() {
        val database = """
            {
              "main_password":"legacy-admin-secret",
              "passwords":{
                "legacy-secret-client-password":{
                  "label":"  Family device  ",
                  "expires_at":0,
                  "device_id":"legacy-device-id",
                  "down_bytes":120,
                  "up_bytes":30,
                  "limits":{"quota_mode":"total","quota_bytes":4096,"used_bytes":150,"download_used_bytes":120,"upload_used_bytes":30,"download_kbps":1000,"upload_kbps":500},
                  "traffic":[{"date":"2026-12-25","down_bytes":100,"up_bytes":20}]
                },
                "expired-secret":{
                  "label":"Expired",
                  "expires_at":1760000000,
                  "is_deactivated":false
                },
                "disabled-secret":{
                  "label":"Disabled",
                  "expires_at":null,
                  "device_id":null,
                  "limits":null,
                  "is_deactivated":true
                }
              },
              "devices":{
                "legacy-device-id":{"name":"Pixel","model":"Android"}
              },
              "bot_token":"must-not-be-copied",
              "server_ip":"192.0.2.1",
              "wireguard_private_key":"must-not-be-copied"
            }
        """.trimIndent().toByteArray()
        val key = ByteArray(32) { (it + 1).toByte() }
        val preview = WdttOfflineBackupPreviewBuilder.build(
            database = database,
            sourceId = "legacy-source",
            identityKey = key,
            asOfEpochSeconds = 1_798_000_000L,
        )

        assertEquals(3, preview.totalClients)
        assertEquals(1, preview.activeClients)
        assertEquals(1, preview.expiredClients)
        assertEquals(1, preview.disabledClients)
        assertEquals(1, preview.boundDevices)
        assertEquals(1, preview.deviceRecords)
        assertEquals("Family device", preview.clients.first { it.label == "Family device" }.label)
        assertEquals(64, preview.clients.first { it.label == "Family device" }.sourceFingerprint.length)
        assertEquals(64, preview.clients.first { it.label == "Family device" }.deviceFingerprint?.length)
        assertEquals("Pixel", preview.clients.first { it.label == "Family device" }.deviceName)
        assertEquals(1, preview.clients.first { it.label == "Family device" }.trafficDays)
        assertTrue(key.all { it == 0.toByte() })
        val rendered = preview.clients.joinToString { it.toString() }
        assertFalse(rendered.contains("legacy-secret-client-password"))
        assertFalse(rendered.contains("legacy-admin-secret"))
        assertFalse(rendered.contains("must-not-be-copied"))
        assertFalse(rendered.contains("192.0.2.1"))
    }

    @Test
    fun rejectsMalformedUtf8AndWipesIdentityKey() {
        val validJson = """{"main_password":"x","passwords":{},"devices":{}}""".toByteArray()
        val malformed = byteArrayOf(0xC3.toByte(), 0x28) + validJson
        val key = ByteArray(32) { 4 }
        try {
            WdttOfflineBackupPreviewBuilder.build(malformed, "legacy-source", key)
            throw AssertionError("malformed UTF-8 must be rejected")
        } catch (_: Exception) {
            assertTrue(key.all { it == 0.toByte() })
        }
    }

    @Test
    fun rejectsMissingRequiredDatabaseObjectsAndWipesKey() {
        val key = ByteArray(32) { 7 }
        try {
            WdttOfflineBackupPreviewBuilder.build(
                """{"passwords":{},"devices":{}}""".toByteArray(),
                "legacy-source",
                key,
            )
            throw AssertionError("main_password must be required")
        } catch (_: IllegalArgumentException) {
            assertTrue(key.all { it == 0.toByte() })
        }
    }

    @Test
    fun rejectsIntegerValuesThatOverflowLongInsteadOfWrapping() {
        val database = """
            {"main_password":"x","passwords":{"client-secret":{"down_bytes":18446744073709551716}},"devices":{}}
        """.trimIndent().toByteArray()
        val key = ByteArray(32) { 3 }
        try {
            WdttOfflineBackupPreviewBuilder.build(database, "legacy-source", key)
            throw AssertionError("overflowing integer must be rejected")
        } catch (_: IllegalArgumentException) {
            assertTrue(key.all { it == 0.toByte() })
        }
    }

    @Test
    fun rejectsMalformedTrafficAndInconsistentUsage() {
        val malformedTraffic = """
            {"main_password":"x","passwords":{"client-secret":{"traffic":[{"date":"not-a-date"}]}},"devices":{}}
        """.trimIndent().toByteArray()
        val key1 = ByteArray(32) { 1 }
        try {
            WdttOfflineBackupPreviewBuilder.build(malformedTraffic, "legacy-source", key1)
            throw AssertionError("invalid traffic date must fail")
        } catch (_: Exception) {
            assertTrue(key1.all { it == 0.toByte() })
        }

        val inconsistentUsage = """
            {"main_password":"x","passwords":{"client-secret":{"limits":{"used_bytes":10,"download_used_bytes":8,"upload_used_bytes":5}}},"devices":{}}
        """.trimIndent().toByteArray()
        val key2 = ByteArray(32) { 2 }
        try {
            WdttOfflineBackupPreviewBuilder.build(inconsistentUsage, "legacy-source", key2)
            throw AssertionError("inconsistent usage counters must fail")
        } catch (_: Exception) {
            assertTrue(key2.all { it == 0.toByte() })
        }
    }

    @Test
    fun searchesRussianLabelsWithoutCaseSensitivity() {
        val database = """
            {"main_password":"x","passwords":{"client-a":{"label":"Семейный телефон"}},"devices":{}}
        """.trimIndent().toByteArray()
        val preview = WdttOfflineBackupPreviewBuilder.build(
            database,
            "legacy-source",
            ByteArray(32) { 5 },
            asOfEpochSeconds = 1_798_000_000L,
        )

        assertEquals(
            listOf("Семейный телефон"),
            filterWdttOfflinePreviewClients(preview.clients, "СЕМЕЙНЫЙ", "all").map { it.label },
        )
    }

    @Test
    fun filtersSanitizedPreviewByNameDeviceAndStatus() {
        val database = """
            {
              "main_password":"x",
              "passwords":{
                "client-a":{"label":"Alpha phone","device_id":"device-a"},
                "client-b":{"label":"Beta tablet","is_deactivated":true}
              },
              "devices":{"device-a":{"name":"Pixel","model":"Android"}}
            }
        """.trimIndent().toByteArray()
        val preview = WdttOfflineBackupPreviewBuilder.build(
            database,
            "legacy-source",
            ByteArray(32) { 9 },
            asOfEpochSeconds = 1_798_000_000L,
        )

        assertEquals(2, filterWdttOfflinePreviewClients(preview.clients, "", "all").size)
        assertEquals(
            listOf("Alpha phone"),
            filterWdttOfflinePreviewClients(preview.clients, "pixel", "all").map { it.label },
        )
        assertEquals(
            listOf("Beta tablet"),
            filterWdttOfflinePreviewClients(preview.clients, "BETA", "disabled").map { it.label },
        )
        assertTrue(filterWdttOfflinePreviewClients(preview.clients, "Beta", "active").isEmpty())
        assertEquals(
            listOf("Beta tablet"),
            filterWdttOfflinePreviewClients(preview.clients, "", "disabled").map { it.label },
        )
        assertEquals(
            2,
            filterWdttOfflinePreviewClients(preview.clients, "  ", "unknown").size,
        )
        assertEquals(
            listOf("Alpha phone"),
            filterWdttOfflinePreviewClients(preview.clients, "  ALPHA  ", " ACTIVE ").map { it.label },
        )
    }
}
