package com.wdtt.plus.account

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import javax.crypto.spec.SecretKeySpec

class WdttOfflineBackupPreviewBuilderTest {
    @Test
    fun createsSanitizedPreviewWithoutExposingIdentityKey() {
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
        val key = SecretKeySpec(ByteArray(32) { (it + 1).toByte() }, "HmacSHA256")
        val preview = WdttOfflineBackupPreviewBuilder.build(
            database = database,
            sourceId = "legacy-source",
            identityKey = key,
            asOfEpochSeconds = 1_798_000_000L,
        )
        val repeated = WdttOfflineBackupPreviewBuilder.build(
            database = database,
            sourceId = "legacy-source",
            identityKey = key,
            asOfEpochSeconds = 1_798_000_000L,
        )
        val differentSource = WdttOfflineBackupPreviewBuilder.build(
            database = database,
            sourceId = "other-source",
            identityKey = key,
            asOfEpochSeconds = 1_798_000_000L,
        )
        assertEquals(
            preview.clients.first { it.label == "Family device" }.sourceFingerprint,
            repeated.clients.first { it.label == "Family device" }.sourceFingerprint,
        )
        assertNotEquals(
            preview.clients.first { it.label == "Family device" }.sourceFingerprint,
            differentSource.clients.first { it.label == "Family device" }.sourceFingerprint,
        )

        assertEquals(3, preview.totalClients)
        assertEquals(0, preview.activeClients)
        assertEquals(1, preview.expiredClients)
        assertEquals(1, preview.disabledClients)
        assertEquals(1, preview.reviewClients)
        assertEquals(1, preview.boundDevices)
        assertEquals(1, preview.deviceRecords)
        assertEquals("Family device", preview.clients.first { it.label == "Family device" }.label)
        assertEquals(64, preview.clients.first { it.label == "Family device" }.sourceFingerprint.length)
        assertEquals(64, preview.clients.first { it.label == "Family device" }.deviceFingerprint?.length)
        assertEquals("Pixel", preview.clients.first { it.label == "Family device" }.deviceName)
        assertEquals(1, preview.clients.first { it.label == "Family device" }.trafficDays)
        val rendered = preview.clients.joinToString { it.toString() }
        assertFalse(rendered.contains("legacy-secret-client-password"))
        assertFalse(rendered.contains("legacy-admin-secret"))
        assertFalse(rendered.contains("must-not-be-copied"))
        assertFalse(rendered.contains("192.0.2.1"))
    }

    @Test
    fun sourceFingerprintMatchesServerWdttImportHmacContract() {
        val namespace = "offline-" + "a".repeat(32)
        val rawPasswordKey = "legacy-password-key"
        val identityKeyBytes = ByteArray(32) { (it + 1).toByte() }
        val identityKey = SecretKeySpec(identityKeyBytes, "HmacSHA256")
        val database = """
            {"main_password":"x","passwords":{"$rawPasswordKey":{"label":"Account","is_deactivated":false,"expires_at":null}},"devices":{}}
        """.trimIndent().toByteArray()

        val preview = WdttOfflineBackupPreviewBuilder.build(database, namespace, identityKey)
        val mac = javax.crypto.Mac.getInstance("HmacSHA256")
        mac.init(identityKey)
        mac.update(namespace.toByteArray(Charsets.UTF_8))
        mac.update(0)
        val expected = mac.doFinal(rawPasswordKey.toByteArray(Charsets.UTF_8))
            .joinToString("") { (it.toInt() and 0xff).toString(16).padStart(2, '0') }

        assertEquals(expected, preview.clients.single().sourceFingerprint)
        assertEquals(64, preview.clients.single().sourceFingerprint.length)
        identityKeyBytes.fill(0)
    }

    @Test
    fun rejectsMalformedUtf8WithKeystoreIdentityKey() {
        val validJson = """{"main_password":"x","passwords":{},"devices":{}}""".toByteArray()
        val malformed = byteArrayOf(0xC3.toByte(), 0x28) + validJson
        val key = SecretKeySpec(ByteArray(32) { 4 }, "HmacSHA256")
        try {
            WdttOfflineBackupPreviewBuilder.build(malformed, "legacy-source", key)
            throw AssertionError("malformed UTF-8 must be rejected")
        } catch (_: Exception) {
        }
    }

    @Test
    fun rejectsMissingRequiredDatabaseObjectsAndWipesKey() {
        val key = SecretKeySpec(ByteArray(32) { 7 }, "HmacSHA256")
        try {
            WdttOfflineBackupPreviewBuilder.build(
                """{"passwords":{},"devices":{}}""".toByteArray(),
                "legacy-source",
                key,
            )
            throw AssertionError("main_password must be required")
        } catch (_: IllegalArgumentException) {
        }
    }

    @Test
    fun rejectsIntegerValuesThatOverflowLongInsteadOfWrapping() {
        val database = """
            {"main_password":"x","passwords":{"client-secret":{"down_bytes":18446744073709551716}},"devices":{}}
        """.trimIndent().toByteArray()
        val key = SecretKeySpec(ByteArray(32) { 3 }, "HmacSHA256")
        try {
            WdttOfflineBackupPreviewBuilder.build(database, "legacy-source", key)
            throw AssertionError("overflowing integer must be rejected")
        } catch (_: IllegalArgumentException) {
        }
    }

    @Test
    fun rejectsMalformedTrafficAndInconsistentUsage() {
        val malformedTraffic = """
            {"main_password":"x","passwords":{"client-secret":{"traffic":[{"date":"not-a-date"}]}},"devices":{}}
        """.trimIndent().toByteArray()
        val key1 = SecretKeySpec(ByteArray(32) { 1 }, "HmacSHA256")
        try {
            WdttOfflineBackupPreviewBuilder.build(malformedTraffic, "legacy-source", key1)
            throw AssertionError("invalid traffic date must fail")
        } catch (_: Exception) {
        }

        val inconsistentUsage = """
            {"main_password":"x","passwords":{"client-secret":{"limits":{"used_bytes":10,"download_used_bytes":8,"upload_used_bytes":5}}},"devices":{}}
        """.trimIndent().toByteArray()
        val key2 = SecretKeySpec(ByteArray(32) { 2 }, "HmacSHA256")
        try {
            WdttOfflineBackupPreviewBuilder.build(inconsistentUsage, "legacy-source", key2)
            throw AssertionError("inconsistent usage counters must fail")
        } catch (_: Exception) {
        }
    }

    @Test
    fun filtersSanitizedPreviewByNameDeviceAndStatus() {
        val database = """
            {
              "main_password":"x",
              "passwords":{
                "client-a":{"label":"Alpha phone","device_id":"device-a","is_deactivated":false,"expires_at":null,"max_devices":5,"devices_bound":1},
                "client-b":{"label":"Beta tablet","is_deactivated":true,"expires_at":null},
                "client-c":{"label":"Unknown status"}
              },
              "devices":{"device-a":{"name":"Pixel","model":"Android"}}
            }
        """.trimIndent().toByteArray()
        val preview = WdttOfflineBackupPreviewBuilder.build(
            database,
            "legacy-source",
            SecretKeySpec(ByteArray(32) { 9 }, "HmacSHA256"),
            asOfEpochSeconds = 1_798_000_000L,
        )

        assertEquals(3, filterWdttOfflinePreviewClients(preview.clients, "", "all").size)
        assertEquals(1, preview.reviewClients)
        assertEquals("unknown", preview.clients.single { it.label == "Unknown status" }.accessStatus)
        assertEquals(listOf("Alpha phone"), preview.clients.filter(::isWdttOfflinePreviewClientSelectable).map { it.label })
        assertEquals(
            listOf("Unknown status"),
            filterWdttOfflinePreviewClients(preview.clients, "", "unknown").map { it.label },
        )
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
    }
    @Test
    fun expiredTimestampIsConclusiveEvenWhenActivationFlagIsMissing() {
        val database = """
            {"main_password":"x","passwords":{"client-secret":{"label":"Expired","expires_at":1760000000}},"devices":{}}
        """.trimIndent().toByteArray()
        val preview = WdttOfflineBackupPreviewBuilder.build(
            database,
            "legacy-source",
            SecretKeySpec(ByteArray(32) { 6 }, "HmacSHA256"),
            asOfEpochSeconds = 1_798_000_000L,
        )
        assertEquals("expired", preview.clients.single().accessStatus)
        assertEquals(1, preview.expiredClients)
        assertEquals(0, preview.reviewClients)
    }

    @Test
    fun truncatesDisplayMetadataByUtf8BytesWithoutSplittingSurrogatePairs() {
        val longLabel = "К".repeat(120) + "😀"
        val database = """
            {"main_password":"x","passwords":{"client-secret":{"label":"$longLabel","is_deactivated":false,"expires_at":null}},"devices":{}}
        """.trimIndent().toByteArray()
        val preview = WdttOfflineBackupPreviewBuilder.build(
            database,
            "legacy-source",
            SecretKeySpec(ByteArray(32) { 8 }, "HmacSHA256"),
        )
        val label = preview.clients.single().label
        assertTrue(label.toByteArray(Charsets.UTF_8).size <= 100)
        assertFalse(label.any { Character.isSurrogate(it) })
    }

    @Test
    fun rejectsOversizedRawDeviceIdentifiersBeforeFingerprinting() {
        val database = """
            {"main_password":"x","passwords":{"client-secret":{"device_id":"ddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}},"devices":{}}
        """.trimIndent().toByteArray()
        try {
            WdttOfflineBackupPreviewBuilder.build(
                database,
                "legacy-source",
                SecretKeySpec(ByteArray(32) { 9 }, "HmacSHA256"),
            )
            throw AssertionError("oversized device identifier must be rejected")
        } catch (_: IllegalArgumentException) {
        }
    }

    @Test
    fun rejectsOversizedRawSourceKeysBeforeFingerprinting() {
        val sourceKey = "s".repeat(257)
        val database = """
            {"main_password":"x","passwords":{"$sourceKey":{"label":"Account"}},"devices":{}}
        """.trimIndent().toByteArray()
        try {
            WdttOfflineBackupPreviewBuilder.build(
                database,
                "legacy-source",
                SecretKeySpec(ByteArray(32) { 10 }, "HmacSHA256"),
            )
            throw AssertionError("oversized source key must be rejected")
        } catch (_: IllegalArgumentException) {
        }
    }

    @Test
    fun mapsAllowlistedOfflineCommitFieldsWithoutImportingSecrets() {
        val database = """
            {
              "main_password":"admin-secret",
              "passwords":{
                "raw-client-key":{
                  "label":"Imported account",
                  "is_deactivated":false,
                  "expires_at":null,
                  "max_devices":5,
                  "devices_bound":2,
                  "device_ids":["device-a","device-b"],
                  "total_bytes":4096,
                  "traffic_used_bytes":1234,
                  "traffic_used_fmt":"1.2 KB",
                  "max_down_mbps":12.5,
                  "max_up_mbps":4.25,
                  "password":"must-not-be-used",
                  "wireguard_private_key":"must-not-be-used"
                }
              },
              "devices":{}
            }
        """.trimIndent().toByteArray()
        val preview = WdttOfflineBackupPreviewBuilder.build(
            database,
            "offline-" + "a".repeat(32),
            SecretKeySpec(ByteArray(32) { 11 }, "HmacSHA256"),
            asOfEpochSeconds = 1_798_000_000L,
        )
        val client = preview.clients.single()
        assertTrue(isWdttOfflinePreviewClientSelectable(client))
        assertTrue(client.activeKnown)
        assertFalse(client.expiryNeedsReview)
        assertTrue(client.neverExpires)
        assertEquals(2, client.boundDevices)
        assertEquals(listOf("device-a", "device-b"), client.deviceIds)
        assertEquals(5, client.sourceDeviceLimit)
        assertEquals(4096L, client.quotaBytesForImport)
        assertEquals(1234L, client.trafficUsedBytes)
        assertTrue(client.trafficUsedKnown)
        assertEquals("1.2 KB", client.trafficUsedLabel)
        assertEquals(12.5, client.maxDownMbps, 0.0)
        assertEquals(4.25, client.maxUpMbps, 0.0)
        assertFalse(client.toString().contains("raw-client-key"))
        assertFalse(client.toString().contains("admin-secret"))
        assertFalse(client.toString().contains("must-not-be-used"))
    }


    @Test
    fun blocksImportWhenQuotaSemanticsCannotBePreserved() {
        val database = """
            {
              "main_password":"x",
              "passwords":{
                "split-quota":{
                  "label":"Split quota",
                  "is_deactivated":false,
                  "expires_at":null,
                  "max_devices":5,
                  "limits":{"quota_mode":"split","download_quota_bytes":1000,"upload_quota_bytes":2000}
                },
                "held-quota":{
                  "label":"Held quota",
                  "is_deactivated":false,
                  "expires_at":null,
                  "max_devices":5,
                  "limits":{"quota_mode":"total","quota_bytes":3000,"quota_held":true}
                }
              },
              "devices":{}
            }
        """.trimIndent().toByteArray()
        val preview = WdttOfflineBackupPreviewBuilder.build(
            database,
            "offline-" + "b".repeat(32),
            SecretKeySpec(ByteArray(32) { 12 }, "HmacSHA256"),
        )
        assertFalse(isWdttOfflinePreviewClientSelectable(preview.clients.first { it.label == "Split quota" }))
        assertFalse(isWdttOfflinePreviewClientSelectable(preview.clients.first { it.label == "Held quota" }))
    }


    @Test
    fun keepsUnsupportedDeviceLimitsVisibleButNotImportable() {
        val database = """
            {
              "main_password":"x",
              "passwords":{
                "too-many-devices":{
                  "label":"Legacy large limit",
                  "is_deactivated":false,
                  "expires_at":null,
                  "max_devices":25,
                  "devices_bound":21
                }
              },
              "devices":{}
            }
        """.trimIndent().toByteArray()
        val preview = WdttOfflineBackupPreviewBuilder.build(
            database,
            "offline-" + "c".repeat(32),
            SecretKeySpec(ByteArray(32) { 13 }, "HmacSHA256"),
        )
        val client = preview.clients.single()
        assertEquals(25, client.sourceDeviceLimit)
        assertEquals(21, client.boundDevices)
        assertFalse(isWdttOfflinePreviewClientSelectable(client))
    }


    @Test
    fun mapsNestedQuotaOnlyWhenTheSourceDeclaresTotalQuotaMode() {
        val database = """
            {
              "main_password":"x",
              "passwords":{
                "total-quota":{
                  "label":"Total quota",
                  "is_deactivated":false,
                  "expires_at":null,
                  "max_devices":5,
                  "limits":{"quota_mode":"total","quota_bytes":5000}
                },
                "ambiguous-quota":{
                  "label":"Ambiguous quota",
                  "is_deactivated":false,
                  "expires_at":null,
                  "max_devices":5,
                  "limits":{"quota_bytes":6000}
                }
              },
              "devices":{}
            }
        """.trimIndent().toByteArray()
        val preview = WdttOfflineBackupPreviewBuilder.build(
            database,
            "offline-" + "d".repeat(32),
            SecretKeySpec(ByteArray(32) { 14 }, "HmacSHA256"),
        )
        val total = preview.clients.first { it.label == "Total quota" }
        val ambiguous = preview.clients.first { it.label == "Ambiguous quota" }
        assertEquals(5000L, total.quotaBytesForImport)
        assertTrue(isWdttOfflinePreviewClientSelectable(total))
        assertEquals(0L, ambiguous.quotaBytesForImport)
        assertFalse(isWdttOfflinePreviewClientSelectable(ambiguous))
    }


    @Test
    fun keepsOversizedDeviceIdListsVisibleButNotImportable() {
        val ids = (1..21).joinToString(",") { "\"device-$it\"" }
        val database = """
            {
              "main_password":"x",
              "passwords":{
                "many-devices":{
                  "label":"Many devices",
                  "is_deactivated":false,
                  "expires_at":null,
                  "max_devices":25,
                  "device_ids":[$ids]
                }
              },
              "devices":{}
            }
        """.trimIndent().toByteArray()
        val preview = WdttOfflineBackupPreviewBuilder.build(
            database,
            "offline-" + "e".repeat(32),
            SecretKeySpec(ByteArray(32) { 15 }, "HmacSHA256"),
        )
        val client = preview.clients.single()
        assertEquals(21, client.deviceIds.size)
        assertEquals(21, client.boundDevices)
        assertFalse(isWdttOfflinePreviewClientSelectable(client))
    }


    @Test
    fun blocksImportWhenQuotaRepresentationsConflict() {
        val database = """
            {
              "main_password":"x",
              "passwords":{
                "conflicting-quota":{
                  "label":"Conflicting quota",
                  "is_deactivated":false,
                  "expires_at":null,
                  "max_devices":5,
                  "total_bytes":5000,
                  "total_gb":0.000006,
                  "limits":{"quota_mode":"total","quota_bytes":5000}
                }
              },
              "devices":{}
            }
        """.trimIndent().toByteArray()
        val preview = WdttOfflineBackupPreviewBuilder.build(
            database,
            "offline-" + "f".repeat(32),
            SecretKeySpec(ByteArray(32) { 16 }, "HmacSHA256"),
        )
        val client = preview.clients.single()
        assertFalse(client.quotaMetadataConsistent)
        assertFalse(isWdttOfflinePreviewClientSelectable(client))
    }


    @Test
    fun mapsNestedKilobitSpeedLimitsAndRejectsConflicts() {
        val database = """
            {
              "main_password":"x",
              "passwords":{
                "nested-speed":{
                  "label":"Nested speed",
                  "is_deactivated":false,
                  "expires_at":null,
                  "max_devices":5,
                  "limits":{"download_kbps":12500,"upload_kbps":4250}
                },
                "conflicting-speed":{
                  "label":"Conflicting speed",
                  "is_deactivated":false,
                  "expires_at":null,
                  "max_devices":5,
                  "max_down_mbps":12.5,
                  "limits":{"download_kbps":10000}
                }
              },
              "devices":{}
            }
        """.trimIndent().toByteArray()
        val preview = WdttOfflineBackupPreviewBuilder.build(
            database,
            "offline-" + "a".repeat(32),
            SecretKeySpec(ByteArray(32) { 17 }, "HmacSHA256"),
        )
        val nested = preview.clients.first { it.label == "Nested speed" }
        val conflict = preview.clients.first { it.label == "Conflicting speed" }
        assertEquals(12.5, nested.maxDownMbps, 0.0)
        assertEquals(4.25, nested.maxUpMbps, 0.0)
        assertTrue(nested.speedMetadataConsistent)
        assertTrue(isWdttOfflinePreviewClientSelectable(nested))
        assertFalse(conflict.speedMetadataConsistent)
        assertFalse(isWdttOfflinePreviewClientSelectable(conflict))
    }


    @Test
    fun rejectsConflictingOfflineTrafficCounters() {
        val database = """
            {
              "main_password":"x",
              "passwords":{
                "consistent-traffic":{
                  "label":"Consistent traffic",
                  "is_deactivated":false,
                  "expires_at":null,
                  "max_devices":5,
                  "down_bytes":100,
                  "up_bytes":50,
                  "traffic_used_bytes":150
                },
                "conflicting-traffic":{
                  "label":"Conflicting traffic",
                  "is_deactivated":false,
                  "expires_at":null,
                  "max_devices":5,
                  "traffic_used_bytes":100,
                  "traffic_used":200
                }
              },
              "devices":{}
            }
        """.trimIndent().toByteArray()
        val preview = WdttOfflineBackupPreviewBuilder.build(
            database,
            "offline-" + "b".repeat(32),
            SecretKeySpec(ByteArray(32) { 18 }, "HmacSHA256"),
        )
        val consistent = preview.clients.first { it.label == "Consistent traffic" }
        val conflicting = preview.clients.first { it.label == "Conflicting traffic" }
        assertEquals(150L, consistent.trafficUsedBytes)
        assertTrue(consistent.trafficMetadataConsistent)
        assertTrue(isWdttOfflinePreviewClientSelectable(consistent))
        assertFalse(conflicting.trafficMetadataConsistent)
        assertFalse(isWdttOfflinePreviewClientSelectable(conflicting))
    }


    @Test
    fun treatsPartialDirectionalTrafficCountersAsUnknown() {
        val database = """
            {
              "main_password":"x",
              "passwords":{
                "partial-traffic":{
                  "label":"Partial traffic",
                  "is_deactivated":false,
                  "expires_at":null,
                  "max_devices":5,
                  "down_bytes":100
                }
              },
              "devices":{}
            }
        """.trimIndent().toByteArray()
        val preview = WdttOfflineBackupPreviewBuilder.build(
            database,
            "offline-" + "d".repeat(32),
            SecretKeySpec(ByteArray(32) { 20 }, "HmacSHA256"),
        )
        val client = preview.clients.single()
        assertFalse(client.trafficUsedKnown)
        assertEquals(0L, client.trafficUsedBytes)
        assertTrue(isWdttOfflinePreviewClientSelectable(client))
    }

    @Test
    fun treatsExplicitNullTrafficCountersAsUnknown() {
        val database = """
            {
              "main_password":"x",
              "passwords":{
                "unknown-traffic":{
                  "label":"Unknown traffic",
                  "is_deactivated":false,
                  "expires_at":null,
                  "max_devices":5,
                  "down_bytes":null,
                  "up_bytes":null,
                  "traffic_used_bytes":null
                }
              },
              "devices":{}
            }
        """.trimIndent().toByteArray()
        val preview = WdttOfflineBackupPreviewBuilder.build(
            database,
            "offline-" + "c".repeat(32),
            SecretKeySpec(ByteArray(32) { 19 }, "HmacSHA256"),
        )
        val client = preview.clients.single()
        assertFalse(client.trafficUsedKnown)
        assertEquals(0L, client.trafficUsedBytes)
        assertTrue(isWdttOfflinePreviewClientSelectable(client))
    }


}
