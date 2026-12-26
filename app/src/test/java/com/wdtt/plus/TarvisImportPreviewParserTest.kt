package com.wdtt.plus

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import java.security.MessageDigest
import java.util.Base64

class TarvisImportPreviewParserTest {
    private fun backup(database: String): String {
        val bytes = database.toByteArray(Charsets.UTF_8)
        fun sha256(value: ByteArray) = MessageDigest.getInstance("SHA-256").digest(value)
            .joinToString("") { "%02x".format(it) }
        val wgKeys = (0..3).joinToString("\n") { index ->
            Base64.getEncoder().encodeToString(ByteArray(32) { (it + index + 1).toByte() })
        }.toByteArray(Charsets.UTF_8)
        val policy = """{"enabled":true,"interval_hours":24}""".toByteArray(Charsets.UTF_8)
        return JSONObject()
            .put("format", "wdtt-server-backup")
            .put("version", 4)
            .put("created_at", "2026-12-25T00:00:00Z")
            .put("source_host", "legacy.example.test")
            .put("password_count", 2)
            .put("device_count", 0)
            .put("owner_profile_source", "server")
            .put("passwords_json_b64", Base64.getEncoder().encodeToString(bytes))
            .put("passwords_json_sha256", sha256(bytes))
            .put("wg_keys_dat_b64", Base64.getEncoder().encodeToString(wgKeys))
            .put("wg_keys_dat_sha256", sha256(wgKeys))
            .put("backup_policy_json_b64", Base64.getEncoder().encodeToString(policy))
            .put("backup_policy_json_sha256", sha256(policy))
            .toString()
    }

    private fun database() = JSONObject()
        .put("main_password", "never-export-this")
        .put("passwords", JSONObject()
            .put("legacy-vpn-key-secret-1", JSONObject()
                .put("label", "Основной клиент")
                .put("expires_at", 0)
                .put("down_bytes", 1200)
                .put("up_bytes", 3400)
                .put("limits", JSONObject().put("quota_bytes", 5_000_000_000L)
                    .put("download_kbps", 100).put("upload_kbps", 100).put("speed_limit_mbps", 50)))
            .put("legacy-vpn-key-secret-2", JSONObject()
                .put("label", "Отключённый")
                .put("expires_at", 1_798_000_000L)
                .put("is_deactivated", true)))
        .put("devices", JSONObject())
        .toString()

    @Test
    fun parsesAllowlistedClientFieldsAndPreservesNeverExpires() {
        val result = TarvisImportPreviewParser.parse(backup(database()), 1_800_000_000L)

        assertEquals("legacy.example.test", result.sourceHost)
        assertEquals(4, result.sourceFormatVersion)
        assertTrue(result.sourceDatabaseSha256.matches(Regex("^[0-9a-f]{64}$")))
        assertEquals(2, result.clients.size)
        assertEquals(1, result.activeCount)
        assertEquals(0, result.expiredCount)
        assertEquals(1, result.disabledCount)
        val permanent = result.clients.first { it.neverExpires }
        assertNull(permanent.expiresAtUnix)
        assertEquals(5_000_000_000L, permanent.quotaBytes)
        assertEquals(100L, permanent.downloadKbps)
        assertEquals(50, permanent.speedLimitMbps)
        assertTrue(permanent.sourceRecordSha256.matches(Regex("^[0-9a-f]{64}$")))
        assertNotEquals(result.clients[0].sourceRecordSha256, result.clients[1].sourceRecordSha256)
        assertNotEquals(result.clients[0].rowId, result.clients[1].rowId)
    }

    @Test
    fun sourceRecordFingerprintsAreStableAcrossPreviews() {
        val payload = backup(database())
        val first = TarvisImportPreviewParser.parse(payload, 1_800_000_000L)
        val second = TarvisImportPreviewParser.parse(payload, 1_800_000_000L)

        assertEquals(first.clients.map { it.sourceRecordSha256 }, second.clients.map { it.sourceRecordSha256 })
        assertNotEquals(first.clients.map { it.rowId }, second.clients.map { it.rowId })
    }

    @Test
    fun preservesSplitTrafficQuotaWithoutFlatteningIt() {
        val json = JSONObject(database())
        val limits = json.getJSONObject("passwords")
            .getJSONObject("legacy-vpn-key-secret-1")
            .getJSONObject("limits")
            .put("quota_mode", "split")
            .put("quota_bytes", 5_000L)
            .put("download_quota_bytes", 2_000L)
            .put("upload_quota_bytes", 3_000L)
        val result = TarvisImportPreviewParser.parse(backup(json.toString()), 1_800_000_000L)
        val client = result.clients.first { it.label == "Основной клиент" }

        assertEquals("split", client.quotaMode)
        assertNull(client.quotaBytes)
        assertEquals(2_000L, client.downloadQuotaBytes)
        assertEquals(3_000L, client.uploadQuotaBytes)
    }

    @Test
    fun expiredClientsAreMarkedExpiredUnlessDisabled() {
        val json = JSONObject(database())
        val passwords = json.getJSONObject("passwords")
        passwords.getJSONObject("legacy-vpn-key-secret-1").put("expires_at", 100)
        val result = TarvisImportPreviewParser.parse(backup(json.toString()), 200)

        assertEquals("expired", result.clients.first { it.label == "Основной клиент" }.accessStatus)
        assertEquals("disabled", result.clients.first { it.label == "Отключённый" }.accessStatus)
    }

    @Test
    fun rejectsTamperedDatabaseChecksum() {
        val payload = JSONObject(backup(database())).put("passwords_json_sha256", "0".repeat(64))
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(payload.toString(), 1_800_000_000L)
        }
    }

    @Test
    fun rejectsTamperedAuxiliaryFileChecksums() {
        val invalidWgKeys = JSONObject(backup(database()))
            .put("wg_keys_dat_sha256", "0".repeat(64))
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(invalidWgKeys.toString(), 1_800_000_000L)
        }

        val invalidPolicy = JSONObject(backup(database()))
            .put("backup_policy_json_sha256", "f".repeat(64))
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(invalidPolicy.toString(), 1_800_000_000L)
        }
    }

    @Test
    fun rejectsUnsupportedFormatAndInvalidCounters() {
        val unsupported = JSONObject(backup(database())).put("version", 99)
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(unsupported.toString(), 1_800_000_000L)
        }

        val invalidDb = JSONObject(database())
        invalidDb.getJSONObject("passwords")
            .getJSONObject("legacy-vpn-key-secret-1")
            .put("down_bytes", -1)
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(backup(invalidDb.toString()), 1_800_000_000L)
        }
    }

    @Test
    fun rejectsMalformedNumericAndBooleanClientFields() {
        val invalidCounter = JSONObject(database())
        invalidCounter.getJSONObject("passwords")
            .getJSONObject("legacy-vpn-key-secret-1")
            .put("down_bytes", "not-a-number")
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(backup(invalidCounter.toString()), 1_800_000_000L)
        }

        val invalidDecimalCounter = JSONObject(database())
        invalidDecimalCounter.getJSONObject("passwords")
            .getJSONObject("legacy-vpn-key-secret-1")
            .put("down_bytes", 12.5)
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(backup(invalidDecimalCounter.toString()), 1_800_000_000L)
        }

        val invalidExpiry = JSONObject(database())
        invalidExpiry.getJSONObject("passwords")
            .getJSONObject("legacy-vpn-key-secret-1")
            .put("expires_at", "never")
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(backup(invalidExpiry.toString()), 1_800_000_000L)
        }

        val invalidSpeed = JSONObject(database())
        invalidSpeed.getJSONObject("passwords")
            .getJSONObject("legacy-vpn-key-secret-1")
            .getJSONObject("limits")
            .put("speed_limit_mbps", "fast")
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(backup(invalidSpeed.toString()), 1_800_000_000L)
        }

        val excessiveSpeed = JSONObject(database())
        excessiveSpeed.getJSONObject("passwords")
            .getJSONObject("legacy-vpn-key-secret-1")
            .getJSONObject("limits")
            .put("speed_limit_mbps", 100_001)
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(backup(excessiveSpeed.toString()), 1_800_000_000L)
        }

        val invalidFlag = JSONObject(database())
        invalidFlag.getJSONObject("passwords")
            .getJSONObject("legacy-vpn-key-secret-2")
            .put("is_deactivated", "yes")
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(backup(invalidFlag.toString()), 1_800_000_000L)
        }
    }

    @Test
    fun rejectsEmptyClientDatabaseBecauseServerStagingRequiresAtLeastOneClient() {
        val emptyDatabase = JSONObject()
            .put("main_password", "never-export-this")
            .put("passwords", JSONObject())
            .put("devices", JSONObject())
        val payload = JSONObject(backup(emptyDatabase.toString()))
            .put("password_count", 0)

        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(payload.toString(), 1_800_000_000L)
        }
    }

    @Test
    fun rejectsStringCoercionInTarvisManifest() {
        val stringVersion = JSONObject(backup(database())).put("version", "4")
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(stringVersion.toString(), 1_800_000_000L)
        }

        val stringCount = JSONObject(backup(database())).put("password_count", "2")
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(stringCount.toString(), 1_800_000_000L)
        }
    }

    @Test
    fun rejectsManifestCountMismatchAndMissingRequiredDatabaseFields() {
        val wrongCount = JSONObject(backup(database())).put("password_count", 1)
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(wrongCount.toString(), 1_800_000_000L)
        }

        val missingDevices = JSONObject(database()).apply { remove("devices") }
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(backup(missingDevices.toString()), 1_800_000_000L)
        }
    }

    @Test
    fun manifestCountsDeviceRecordsRatherThanBoundDevices() {
        val json = JSONObject(database())
        json.getJSONObject("devices").put("orphan-device", JSONObject().put("name", "Old device"))
        val payload = JSONObject(backup(json.toString())).put("device_count", 1)

        val result = TarvisImportPreviewParser.parse(payload.toString(), 1_800_000_000L)
        assertEquals(2, result.clients.size)
    }

    @Test
    fun rejectsOversizedAndMalformedClientHistory() {
        val invalidDate = JSONObject(database())
        invalidDate.getJSONObject("passwords").getJSONObject("legacy-vpn-key-secret-1")
            .put("traffic", org.json.JSONArray().put(JSONObject().put("date", "yesterday")
                .put("down_bytes", 1).put("up_bytes", 1)))
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(backup(invalidDate.toString()), 1_800_000_000L)
        }

        val oversizedHistory = JSONObject(database())
        val history = org.json.JSONArray()
        repeat(51) { history.put(JSONObject()) }
        oversizedHistory.getJSONObject("passwords").getJSONObject("legacy-vpn-key-secret-1")
            .put("bind_history", history)
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(backup(oversizedHistory.toString()), 1_800_000_000L)
        }
    }

    @Test
    fun rejectsCoercedTrafficHistoryValues() {
        val invalidCounter = JSONObject(database())
        invalidCounter.getJSONObject("passwords").getJSONObject("legacy-vpn-key-secret-1")
            .put("traffic", org.json.JSONArray().put(JSONObject()
                .put("date", "2026-12-25")
                .put("down_bytes", "12")
                .put("up_bytes", 4)))
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(backup(invalidCounter.toString()), 1_800_000_000L)
        }

        val invalidDate = JSONObject(database())
        invalidDate.getJSONObject("passwords").getJSONObject("legacy-vpn-key-secret-1")
            .put("traffic", org.json.JSONArray().put(JSONObject()
                .put("date", 20261225)
                .put("down_bytes", 12)
                .put("up_bytes", 4)))
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(backup(invalidDate.toString()), 1_800_000_000L)
        }
    }

    @Test
    fun rejectsInvalidBackupTimestampAndSourceHost() {
        val invalidTimestamp = JSONObject(backup(database())).put("created_at", "yesterday")
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(invalidTimestamp.toString(), 1_800_000_000L)
        }

        val invalidHost = JSONObject(backup(database())).put("source_host", "https://example.test/path")
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(invalidHost.toString(), 1_800_000_000L)
        }
    }

    @Test
    fun rejectsWrongJsonTypesForEncodedFilesAndOptionalClientMetadata() {
        val invalidDatabaseEncoding = JSONObject(backup(database()))
            .put("passwords_json_b64", 123)
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(invalidDatabaseEncoding.toString(), 1_800_000_000L)
        }

        val invalidDatabaseHash = JSONObject(backup(database()))
            .put("passwords_json_sha256", JSONObject().put("value", "hash"))
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(invalidDatabaseHash.toString(), 1_800_000_000L)
        }

        val invalidAuxiliaryFile = JSONObject(backup(database()))
            .put("outbound_profile_env_b64", JSONObject())
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(invalidAuxiliaryFile.toString(), 1_800_000_000L)
        }

        val invalidHistory = JSONObject(database())
        invalidHistory.getJSONObject("passwords")
            .getJSONObject("legacy-vpn-key-secret-1")
            .put("traffic", JSONObject())
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(backup(invalidHistory.toString()), 1_800_000_000L)
        }

        val invalidLimits = JSONObject(database())
        invalidLimits.getJSONObject("passwords")
            .getJSONObject("legacy-vpn-key-secret-1")
            .put("limits", "unlimited")
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(backup(invalidLimits.toString()), 1_800_000_000L)
        }

        val invalidLabel = JSONObject(database())
        invalidLabel.getJSONObject("passwords")
            .getJSONObject("legacy-vpn-key-secret-1")
            .put("label", 42)
        assertThrows(IllegalArgumentException::class.java) {
            TarvisImportPreviewParser.parse(backup(invalidLabel.toString()), 1_800_000_000L)
        }
    }

    @Test
    fun previewDoesNotExposeLegacyKeysOrMainPassword() {
        val result = TarvisImportPreviewParser.parse(backup(database()), 1_800_000_000L)
        val rendered = result.toString()

        assertFalse(rendered.contains("legacy-vpn-key-secret"))
        assertFalse(rendered.contains("never-export-this"))
        assertNull(result.clients.first { it.neverExpires }.expiresAtUnix)
    }
}
