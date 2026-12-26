package com.wdtt.plus.account

import com.wdtt.plus.ui.canConfirmWdttRecovery
import com.wdtt.plus.ui.shouldRestoreWdttRecoveryAfterProcessDeath

import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import kotlinx.coroutines.runBlocking
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.SocketPolicy
import java.io.ByteArrayInputStream
import java.io.IOException

class WdttImportApiTest {
    @Test
    fun adminLoginDoesNotAutomaticallyRetryAnAmbiguousPost() {
        val server = MockWebServer()
        server.start()
        try {
            server.enqueue(MockResponse().setSocketPolicy(SocketPolicy.DISCONNECT_AFTER_REQUEST))
            server.enqueue(
                MockResponse()
                    .setResponseCode(200)
                    .setBody("""{"access_token":"unexpected-retry"}"""),
            )
            val api = WdttImportApi(
                baseUrlOverride = server.url("/").toString().trimEnd('/'),
            )
            assertThrows(IOException::class.java) {
                runBlocking { api.loginAdmin("admin@example.com", "password") }
            }
            assertEquals(1, server.requestCount)
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun adminLoginAcceptsOnlyARealBoundedAccessTokenString() {
        assertEquals("admin-token", WdttImportApi.parseAdminAccessToken(
            JSONObject().put("access_token", "admin-token"),
        ))

        val invalidResponses = listOf(
            JSONObject(),
            JSONObject().put("access_token", JSONObject.NULL),
            JSONObject().put("access_token", 12345),
            JSONObject().put("access_token", "   "),
            JSONObject().put("access_token", "t".repeat(16_385)),
        )
        invalidResponses.forEach { response ->
            try {
                WdttImportApi.parseAdminAccessToken(response)
                fail("Malformed admin access tokens must be rejected.")
            } catch (_: AccountApiException) {
                // Expected: credentials must never be accepted through JSON coercion.
            }
        }
    }

    @Test
    fun validatesPerRecordOverridesAgainstSelectedFingerprintsAndServerPolicies() {
        val key = "a".repeat(64)
        val valid = WdttImportUserOverride(
            sourceFingerprint = key,
            username = "alex.wdtt+1",
            planId = "family_1",
            expiresAt = "",
            targetDeviceLimit = 10,
            quotaBytes = 0L,
        )
        validateWdttImportUserOverrides(listOf(key), listOf(valid))
        validateWdttImportUserOverrides(listOf(key), emptyList())

        val invalid = listOf(
            valid.copy(sourceFingerprint = "invalid"),
            valid.copy(username = "AlexUser"),
            valid.copy(username = "ab"),
            valid.copy(planId = "Invalid Plan"),
            valid.copy(targetDeviceLimit = 0),
            valid.copy(targetDeviceLimit = 21),
            valid.copy(quotaBytes = -1L),
            valid.copy(expiresAt = "2027-99-99"),
        )
        invalid.forEach { override ->
            try {
                validateWdttImportUserOverrides(listOf(key), listOf(override))
                fail("Invalid per-record override must be rejected.")
            } catch (_: IllegalArgumentException) {
                // Expected: client validation mirrors the server's import contract.
            }
        }
        try {
            validateWdttImportUserOverrides(listOf(key), listOf(valid, valid))
            fail("Duplicate per-record overrides must be rejected.")
        } catch (_: IllegalArgumentException) {
            // Expected: each source fingerprint can have only one effective override.
        }
        try {
            validateWdttImportUserOverrides(
                listOf(key, "b".repeat(64)),
                listOf(valid, valid.copy(sourceFingerprint = "b".repeat(64))),
            )
            fail("Duplicate destination usernames must be rejected.")
        } catch (_: IllegalArgumentException) {
            // Expected: destination usernames must be unique within the import batch.
        }
    }

    @Test
    fun plansAcceptOnlyStrictTypedMetadataAndFilterUnavailableEntries() {
        val plans = WdttImportApi.parsePlans(JSONObject().put("plans", JSONArray()
            .put(JSONObject().put("id", "standard").put("name", "Standard")
                .put("max_devices", 10).put("is_active", true).put("archived_at", JSONObject.NULL))
            .put(JSONObject().put("id", "inactive").put("name", "Inactive")
                .put("max_devices", 10).put("is_active", false).put("archived_at", JSONObject.NULL))
            .put(JSONObject().put("id", "archived").put("name", "Archived")
                .put("max_devices", 10).put("is_active", true).put("archived_at", "2026-01-01T00:00:00Z"))
            .put(JSONObject().put("id", "small").put("name", "Small")
                .put("max_devices", 4).put("is_active", true).put("archived_at", JSONObject.NULL))))
        assertEquals(1, plans.size)
        assertEquals("standard", plans.single().id)
        assertEquals(10, plans.single().maxDevices)
    }

    @Test
    fun plansRejectStringCoercionFractionalNumbersAndInvalidOptionalTypes() {
        val valid = JSONObject().put("id", "standard").put("name", "Standard")
            .put("max_devices", 10).put("is_active", true).put("archived_at", JSONObject.NULL)
        val invalidPlans = listOf(
            JSONObject(valid.toString()).put("id", 12),
            JSONObject(valid.toString()).put("name", 12),
            JSONObject(valid.toString()).put("max_devices", "10"),
            JSONObject(valid.toString()).put("max_devices", 10.5),
            JSONObject(valid.toString()).put("is_active", "true"),
            JSONObject(valid.toString()).put("archived_at", 123),
        )
        invalidPlans.forEach { item ->
            try {
                WdttImportApi.parsePlans(JSONObject().put("plans", JSONArray().put(item)))
                fail("Malformed plan metadata must be rejected.")
            } catch (_: IOException) {
                // Expected: coerced plan limits must never influence import eligibility.
            }
        }
        try {
            WdttImportApi.parsePlans(JSONObject())
            fail("Missing plan list must be rejected.")
        } catch (_: IOException) {
            // Expected: a malformed plans response is not an empty plan catalog.
        }
    }

    @Test
    fun boundedResponseReaderRejectsOversizedEmptyAndMalformedUtf8Bodies() {
        val expected = """{"ok":true}"""
        assertEquals(
            expected,
            readBoundedWdttImportResponse(ByteArrayInputStream(expected.toByteArray(Charsets.UTF_8))),
        )
        try {
            readBoundedWdttImportResponse(ByteArrayInputStream(ByteArray(2 * 1024 * 1024 + 1)))
            fail("Oversized API response must be rejected.")
        } catch (_: IOException) {
            // Expected: preview payloads and one-time credentials are strictly bounded.
        }
        try {
            readBoundedWdttImportResponse(ByteArrayInputStream(byteArrayOf(0xC3.toByte(), 0x28)))
            fail("Malformed UTF-8 must be rejected.")
        } catch (_: IOException) {
            // Expected: malformed response bytes must not be silently replaced.
        }
        try {
            readBoundedWdttImportResponse(ByteArrayInputStream(ByteArray(0)))
            fail("Empty API response must be rejected.")
        } catch (_: IOException) {
            // Expected: an empty body is not a valid JSON response.
        }
    }

    @Test
    fun boundedResponseReaderHandlesStreamsThatOccasionallyReportZeroBytesRead() {
        val expected = """{"status":"ok"}"""
        val delegate = ByteArrayInputStream(expected.toByteArray(Charsets.UTF_8))
        val unusualStream = object : java.io.InputStream() {
            private var reportZero = true

            override fun read(): Int = delegate.read()

            override fun read(buffer: ByteArray, offset: Int, length: Int): Int {
                if (reportZero) {
                    reportZero = false
                    return 0
                }
                return delegate.read(buffer, offset, length)
            }
        }

        assertEquals(expected, readBoundedWdttImportResponse(unusualStream))
    }

    @Test
    fun parsesPreviewAndBoundsUntrustedFields() {
        val key = "a".repeat(64)
        val preview = WdttImportApi.parsePreview(JSONObject()
            .put("source_version", "1.5.76")
            .put("source_namespace", "https://panel.example/wdtt")
            .put("supports_user_overrides", true)
            .put("total", 3).put("importable", 1).put("duplicates", 1)
            .put("invalid", 0).put("skipped_main", 1)
            .put("users", JSONArray().put(JSONObject()
                .put("source_key", key).put("username", "wdtt_123")
                .put("display_name", "  Example account  ").put("active", true)
                .put("active_known", true).put("expires_at", "2027-01-01T00:00:00Z")
                .put("bound_devices", 7).put("billable_devices", 2)
                .put("extra_device_monthly_kopecks", 4000)
                .put("source_device_limit", 10).put("target_device_limit", 10)
                .put("quota_bytes", 1000).put("traffic_used_bytes", 200)
                .put("traffic_used_known", true).put("max_down_mbps", 50.0)
                .put("requires_password_reset", true).put("importable", true)
                .put("warnings", JSONArray().put("Review required")))))
        assertEquals(1, preview.importable)
        assertTrue(preview.supportsUserOverrides)
        assertEquals(1, preview.users.size)
        assertEquals(key, preview.users.single().sourceKey)
        assertEquals("Example account", preview.users.single().displayName)
        assertEquals(7, preview.users.single().boundDevices)
        assertTrue(preview.users.single().requiresPasswordReset)
        assertTrue(preview.users.single().importable)
    }

    @Test
    fun missingOverrideCapabilityDefaultsToDisabledForOlderServers() {
        val preview = WdttImportApi.parsePreview(JSONObject()
            .put("source_version", "1.5.76")
            .put("source_namespace", "https://panel.example/wdtt")
            .put("total", 0)
            .put("duplicates", 0)
            .put("invalid", 0)
            .put("skipped_main", 0)
            .put("users", JSONArray()))
        assertFalse(preview.supportsUserOverrides)
    }

    @Test
    fun malformedOverrideCapabilityIsRejected() {
        try {
            WdttImportApi.parsePreview(JSONObject()
                .put("source_version", "1.5.76")
                .put("source_namespace", "https://panel.example/wdtt")
                .put("total", 0)
                .put("duplicates", 0)
                .put("invalid", 0)
                .put("skipped_main", 0)
                .put("supports_user_overrides", "true")
                .put("users", JSONArray()))
            fail("A malformed override capability must not be coerced.")
        } catch (_: IOException) {
            // Expected: only an explicit JSON boolean enables per-record editing.
        }
    }

    @Test
    fun previewDetectsDuplicateUsernamesAndSourceKeysEvenIfServerDoesNotFlagThem() {
        val sameKey = "a".repeat(64)
        val preview = WdttImportApi.parsePreview(JSONObject()
            .put("source_version", "1.5.76")
            .put("source_namespace", "https://panel.example/wdtt")
            .put("total", 3)
            .put("users", JSONArray()
                .put(JSONObject().put("source_key", sameKey).put("username", "WDTT_A")
                    .put("active_known", true).put("target_device_limit", 5).put("importable", true))
                .put(JSONObject().put("source_key", "b".repeat(64)).put("username", "wdtt_a")
                    .put("active_known", true).put("target_device_limit", 5).put("importable", true))
                .put(JSONObject().put("source_key", sameKey).put("username", "wdtt_c")
                    .put("active_known", true).put("target_device_limit", 5).put("importable", true))))
        assertFalse(preview.supportsUserOverrides)
        assertTrue(preview.users.all { it.duplicate })
        assertTrue(preview.users.none { it.importable })
        assertEquals(0, preview.importable)
    }

    @Test
    fun previewRejectsStringCoercionForEligibilityFlags() {
        val key = "a".repeat(64)
        val invalidImportable = JSONObject().put("source_key", key)
            .put("username", "wdtt_a").put("active_known", true)
            .put("importable", "true")
        val invalidActiveKnown = JSONObject().put("source_key", key)
            .put("username", "wdtt_a").put("active_known", "true")
            .put("importable", true)

        listOf(invalidImportable, invalidActiveKnown).forEach { user ->
            try {
                WdttImportApi.parsePreview(JSONObject().put("users", JSONArray().put(user)))
                fail("String-coerced eligibility flags must be rejected.")
            } catch (_: IOException) {
                // Expected: malformed flags cannot make a WDTT account importable.
            }
        }
    }

    @Test
    fun previewRejectsCoercedLimitsCountersRatesAndWarningEntries() {
        val key = "a".repeat(64)
        val valid = JSONObject().put("source_key", key).put("username", "wdtt_a")
            .put("active_known", true).put("target_device_limit", 5).put("importable", true)
        val invalidUsers = listOf(
            JSONObject(valid.toString()).put("target_device_limit", "5"),
            JSONObject(valid.toString()).put("bound_devices", 1.5),
            JSONObject(valid.toString()).put("quota_bytes", "-1"),
            JSONObject(valid.toString()).put("max_down_mbps", "10"),
            JSONObject(valid.toString()).put("warnings", "not-an-array"),
            JSONObject(valid.toString()).put("warnings", JSONArray().put(123)),
        )
        invalidUsers.forEach { user ->
            try {
                WdttImportApi.parsePreview(JSONObject()
                    .put("source_version", "1.5.76")
                    .put("source_namespace", "https://panel.example/wdtt")
                    .put("total", 1)
                    .put("users", JSONArray().put(user)))
                fail("Coerced preview limits and counters must be rejected.")
            } catch (_: IOException) {
                // Expected: malformed preview metadata must not influence import eligibility.
            }
        }
    }

    @Test
    fun previewDoesNotMarkZeroDeviceLimitOrOverboundAccountsImportable() {
        val zeroLimit = JSONObject().put("source_key", "a".repeat(64)).put("username", "wdtt_a")
            .put("active_known", true).put("target_device_limit", 0).put("importable", true)
        val overbound = JSONObject().put("source_key", "b".repeat(64)).put("username", "wdtt_b")
            .put("active_known", true).put("target_device_limit", 5).put("bound_devices", 6)
            .put("importable", true)
        val preview = WdttImportApi.parsePreview(JSONObject()
            .put("source_version", "1.5.76")
            .put("source_namespace", "https://panel.example/wdtt")
            .put("total", 2)
            .put("users", JSONArray().put(zeroLimit).put(overbound)))
        assertTrue(preview.users.none { it.importable })
    }

    @Test
    fun acceptsCompleteCommitWithOneCredentialPerImportedAccount() {
        val result = WdttImportApi.parseCommitResult(JSONObject()
            .put("batch_id", "batch-1").put("imported", 1)
            .put("accounts", JSONArray().put(JSONObject()
                .put("username", "wdtt_a").put("setup_token", "s".repeat(48))
                .put("source_fingerprint", "a".repeat(64))
                .put("setup_token_expires_at", "2027-01-01T00:00:00Z")
                .put("requires_device_reenrollment", true))))
        assertEquals("batch-1", result.batchId)
        assertEquals(1, result.imported)
        assertEquals("wdtt_a", result.accounts.single().username)
    }

    @Test
    fun rejectsCommitResponsesLargerThanTheTwentyAccountRequestLimit() {
        val accounts = JSONArray()
        repeat(21) { index ->
            accounts.put(JSONObject()
                .put("username", "wdtt_$index")
                .put("setup_token", "s".repeat(48))
                .put("source_fingerprint", index.toString(16).padStart(64, 'a'))
                .put("setup_token_expires_at", "2027-01-01T00:00:00Z")
                .put("requires_device_reenrollment", true))
        }
        assertThrows(IOException::class.java) {
            WdttImportApi.parseCommitResult(JSONObject()
                .put("batch_id", "batch-oversized")
                .put("imported", 21)
                .put("accounts", accounts))
        }
        assertThrows(IOException::class.java) {
            WdttImportApi.parseCommitResult(JSONObject()
                .put("batch_id", "batch-empty")
                .put("imported", 0)
                .put("accounts", JSONArray()))
        }
    }

    @Test
    fun rejectsCoercedTypesInCommittedOneTimeCredentials() {
        val validAccount = JSONObject()
            .put("username", "wdtt_a")
            .put("setup_token", "s".repeat(48))
            .put("source_fingerprint", "a".repeat(64))
            .put("setup_token_expires_at", "2027-01-01T00:00:00Z")
            .put("requires_device_reenrollment", true)

        val invalidToken = JSONObject(validAccount.toString()).put("setup_token", 12345)
        val invalidExpiry = JSONObject(validAccount.toString()).put("setup_token_expires_at", 123)
        val invalidExpiryDate = JSONObject(validAccount.toString()).put("setup_token_expires_at", "tomorrow")
        val invalidFlag = JSONObject(validAccount.toString()).put("requires_device_reenrollment", "true")
        val invalidImported = JSONObject()
            .put("batch_id", "batch-1")
            .put("imported", "1")
            .put("accounts", JSONArray().put(validAccount))

        listOf(
            JSONObject().put("batch_id", "batch-1").put("imported", 1)
                .put("accounts", JSONArray().put(invalidToken)),
            JSONObject().put("batch_id", "batch-1").put("imported", 1)
                .put("accounts", JSONArray().put(invalidExpiry)),
            JSONObject().put("batch_id", "batch-1").put("imported", 1)
                .put("accounts", JSONArray().put(invalidExpiryDate)),
            JSONObject().put("batch_id", "batch-1").put("imported", 1)
                .put("accounts", JSONArray().put(invalidFlag)),
            invalidImported,
        ).forEach { payload ->
            try {
                WdttImportApi.parseCommitResult(payload)
                fail("Malformed credential fields must be rejected.")
            } catch (_: IOException) {
                // Expected: setup credentials are security-sensitive and must not be coerced.
            }
        }
    }

    @Test
    fun rejectsCommitWhenAnyOneTimeSetupTokenIsMalformed() {
        try {
            WdttImportApi.parseCommitResult(JSONObject()
                .put("batch_id", "batch-1").put("imported", 2)
                .put("accounts", JSONArray()
                    .put(JSONObject().put("username", "wdtt_a").put("setup_token", "short")
                        .put("source_fingerprint", "b".repeat(64)))
                    .put(JSONObject().put("username", "wdtt_b").put("setup_token", "s".repeat(48))
                        .put("source_fingerprint", "c".repeat(64))
                        .put("setup_token_expires_at", "2027-01-01T00:00:00Z")
                        .put("requires_device_reenrollment", true))))
            fail("A partial credential set must never be shown as a successful atomic import.")
        } catch (_: IOException) {
            // Expected: every committed account must have a valid one-time credential.
        }
    }

    @Test
    fun rejectsCommitResponseWhenAnyOneTimeCredentialIsMissing() {
        try {
            WdttImportApi.parseCommitResult(JSONObject()
                .put("batch_id", "batch-1").put("imported", 2)
                .put("accounts", JSONArray().put(JSONObject()
                    .put("username", "wdtt_a").put("setup_token", "s".repeat(48))
                    .put("source_fingerprint", "a".repeat(64))
                    .put("setup_token_expires_at", "2027-01-01T00:00:00Z"))))
            fail("Incomplete credentials must not be presented as a completed import.")
        } catch (_: IOException) {
            // Expected: backend commits are atomic and every imported account needs a token.
        }
    }

    @Test
    fun previewNeverMarksInactiveRecordsImportableEvenWhenServerFlagIsTrue() {
        val preview = WdttImportApi.parsePreview(JSONObject()
            .put("source_version", "1.5.76")
            .put("source_namespace", "https://panel.example/wdtt")
            .put("total", 1)
            .put("users", JSONArray().put(JSONObject()
                .put("source_key", "a".repeat(64))
                .put("username", "wdtt_inactive")
                .put("active", false)
                .put("active_known", true)
                .put("target_device_limit", 5)
                .put("importable", true))))
        assertFalse(preview.users.single().active)
        assertFalse(preview.users.single().importable)
        assertEquals(0, preview.importable)
    }

    @Test
    fun previewNeverMarksUnknownOrExpiredRecordsImportableByDefault() {
        val preview = WdttImportApi.parsePreview(JSONObject()
            .put("source_version", "1.5.76")
            .put("source_namespace", "https://panel.example/wdtt")
            .put("total", 4)
            .put("users", JSONArray()
                .put(JSONObject().put("source_key", "a".repeat(64)).put("username", "wdtt_a")
                    .put("active_known", false).put("target_device_limit", 5).put("importable", true))
                .put(JSONObject().put("source_key", "b".repeat(64)).put("username", "wdtt_b")
                    .put("active_known", true).put("target_device_limit", 5)
                    .put("expiry_needs_review", true).put("duplicate", true).put("importable", true))
                .put(JSONObject().put("source_key", "not-a-fingerprint").put("username", "wdtt_c")
                    .put("active_known", true).put("target_device_limit", 5).put("importable", true))
                .put(JSONObject().put("source_key", "d".repeat(64)).put("username", "   ")
                    .put("active_known", true).put("target_device_limit", 5).put("importable", true))))
        assertFalse(preview.users[0].importable)
        assertFalse(preview.users[1].importable)
        assertTrue(preview.users[1].duplicate)
        assertFalse(preview.users[2].importable)
        assertFalse(preview.users[3].importable)
        assertEquals(0, preview.importable)
    }
    @Test
    fun processRestartRequestsTokenRecoveryOnlyWhenOneTimeResultsWereLost() {
        assertTrue(shouldRestoreWdttRecoveryAfterProcessDeath(true, 0, listOf("a".repeat(64))))
        assertFalse(shouldRestoreWdttRecoveryAfterProcessDeath(false, 0, listOf("a".repeat(64))))
        assertFalse(shouldRestoreWdttRecoveryAfterProcessDeath(true, 1, listOf("a".repeat(64))))
        assertFalse(shouldRestoreWdttRecoveryAfterProcessDeath(true, 0, emptyList()))
    }

    @Test
    fun partialRecoveryCannotBeConfirmedUntilEverySourceKeyIsResolved() {
        assertFalse(canConfirmWdttRecovery(true, listOf("a".repeat(64))))
        assertTrue(canConfirmWdttRecovery(true, emptyList()))
        assertFalse(canConfirmWdttRecovery(false, emptyList()))
    }
    @Test
    fun savedWdttOverridesRoundTripWithoutPersistingSecrets() {
        val overrides = listOf(
            WdttImportUserOverride(
                sourceFingerprint = "a".repeat(64),
                username = "alex_wdtt_123",
                planId = "personal",
                expiresAt = "2027-01-01T23:59:59Z",
                targetDeviceLimit = 12,
                quotaBytes = 0L,
            ),
        )
        val encoded = encodeWdttImportUserOverrides(overrides)
        assertEquals(overrides, parseWdttImportUserOverrides(encoded))
        assertFalse(encoded.contains("password"))
        assertFalse(encoded.contains("setup_token"))
    }

    @Test
    fun savedWdttOverridesRejectMalformedAndOutOfRangeValues() {
        assertThrows(IllegalArgumentException::class.java) {
            parseWdttImportUserOverrides("not-json")
        }
        assertThrows(IllegalArgumentException::class.java) {
            parseWdttImportUserOverrides("""[{"source_fingerprint":"${"a".repeat(64)}","username":"alex","plan_id":"","expires_at":"","target_device_limit":0,"quota_bytes":0}]""")
        }
        assertThrows(IllegalArgumentException::class.java) {
            parseWdttImportUserOverrides("""[{"source_fingerprint":"${"a".repeat(64)}","username":"alex","plan_id":"","expires_at":"","target_device_limit":1.5,"quota_bytes":0}]""")
        }
    }

    @Test
    fun offlineCommitRejectsUnsafeRecordsBeforeMakingNetworkRequest() {
        val key = javax.crypto.spec.SecretKeySpec(ByteArray(32) { 5 }, "HmacSHA256")
        val namespace = "offline-" + "a".repeat(32)
        val valid = WdttOfflineImportRecord(
            sourceKey = "b".repeat(64),
            username = "wdtt_bbbbbbbbbbbbbbbbbbbb",
            displayName = "Family",
            active = true,
            activeKnown = true,
            expiryNeedsReview = false,
            boundDevices = 1,
            billableDevices = 0,
            extraDeviceMonthlyKopecks = 0,
            sourceDeviceLimit = 5,
            targetDeviceLimit = 5,
            quotaBytes = 0,
            trafficUsedBytes = 0,
            trafficUsedKnown = false,
            trafficUsedLabel = "",
            maxDownMbps = 0.0,
            maxUpMbps = 0.0,
            requiresPasswordReset = true,
            duplicate = false,
            importable = true,
            expiresAt = null,
            deviceIds = emptyList(),
        )
        val api = WdttImportApi(baseUrlOverride = "not-a-valid-url")
        assertThrows(IllegalArgumentException::class.java) {
            runBlocking {
                api.offlineCommit(
                    "admin-token", namespace, "standard", "idempotency-key-123456", key,
                    listOf(valid.copy(username = "not-bound-to-fingerprint")),
                )
            }
        }
        assertThrows(IllegalArgumentException::class.java) {
            runBlocking {
                api.offlineCommit(
                    "admin-token", namespace, "standard", "idempotency-key-123456", key,
                    listOf(valid.copy(activeKnown = false)),
                )
            }
        }
        assertThrows(IllegalArgumentException::class.java) {
            runBlocking {
                api.offlineCommit(
                    "admin-token", namespace, "standard", "idempotency-key-123456", key,
                    listOf(valid.copy(active = false)),
                )
            }
        }
        assertThrows(IllegalArgumentException::class.java) {
            runBlocking {
                api.offlineCommit(
                    "admin-token", namespace, "standard", "idempotency-key-123456", key,
                    listOf(valid.copy(maxDownMbps = Double.POSITIVE_INFINITY)),
                )
            }
        }
        assertThrows(IllegalArgumentException::class.java) {
            runBlocking {
                api.offlineCommit(
                    "admin-token", namespace, "standard", "idempotency-key-123456", key,
                    listOf(valid.copy(duplicate = true)),
                )
            }
        }
        assertThrows(IllegalArgumentException::class.java) {
            runBlocking {
                api.offlineCommit(
                    "admin-token", namespace, "standard", "idempotency-key-123456", key,
                    listOf(valid.copy(billableDevices = 1)),
                )
            }
        }
        assertThrows(IllegalArgumentException::class.java) {
            runBlocking {
                api.offlineCommit(
                    "admin-token", namespace, "standard", "idempotency-key-123456", key,
                    listOf(valid.copy(boundDevices = 0, deviceIds = listOf("device-1"))),
                )
            }
        }
    }

    @Test
    fun offlineCommitPostsSignedRecordsToTransactionalEndpoint() {
        val server = MockWebServer()
        val namespace = "offline-" + "a".repeat(32)
        val key = javax.crypto.spec.SecretKeySpec(ByteArray(32) { (it + 3).toByte() }, "HmacSHA256")
        val record = WdttOfflineImportRecord(
            sourceKey = "b".repeat(64),
            username = "wdtt_bbbbbbbbbbbbbbbbbbbb",
            displayName = "Family",
            active = true,
            activeKnown = true,
            expiryNeedsReview = false,
            boundDevices = 1,
            billableDevices = 0,
            extraDeviceMonthlyKopecks = 0,
            sourceDeviceLimit = 5,
            targetDeviceLimit = 5,
            quotaBytes = 0,
            trafficUsedBytes = 0,
            trafficUsedKnown = false,
            trafficUsedLabel = "",
            maxDownMbps = 0.0,
            maxUpMbps = 0.0,
            requiresPasswordReset = true,
            duplicate = false,
            importable = true,
            expiresAt = null,
            deviceIds = listOf("device-1"),
        )
        server.start()
        try {
            server.enqueue(
                MockResponse().setResponseCode(201).setBody(
                    JSONObject().put("batch_id", "offline-batch").put("imported", 1)
                        .put("accounts", JSONArray().put(JSONObject()
                            .put("username", record.username)
                            .put("setup_token", "s".repeat(48))
                            .put("source_fingerprint", record.sourceKey)
                            .put("setup_token_expires_at", "2027-01-01T00:00:00Z")
                            .put("requires_device_reenrollment", true))).toString(),
                ),
            )
            val api = WdttImportApi(baseUrlOverride = server.url("/").toString().trimEnd('/'))
            val result = runBlocking {
                api.offlineCommit("admin-token", namespace, "standard", "idempotency-key-123456", key, listOf(record))
            }
            assertEquals("offline-batch", result.batchId)
            val request = server.takeRequest()
            assertEquals("POST", request.method)
            assertEquals("/api/v1/admin/import/wdtt/offline/commit", request.path)
            assertEquals("Bearer admin-token", request.getHeader("Authorization"))
            val body = JSONObject(request.body.readUtf8())
            assertEquals(namespace, body.getString("source_namespace"))
            assertEquals("standard", body.getString("plan_id"))
            val submitted = body.getJSONArray("records").getJSONObject(0)
            assertEquals(record.sourceKey, submitted.getJSONObject("user").getString("source_key"))
            assertEquals(
                WdttOfflineImportSigner.sign(key, namespace, record),
                submitted.getString("signature"),
            )
            assertEquals("device-1", submitted.getJSONObject("user").getJSONArray("device_ids").getString(0))
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun offlineIdentityKeyUsesAuthenticatedNoRedirectPostWithExactNamespace() {
        val server = MockWebServer()
        val namespace = "offline-" + "e".repeat(32)
        val keyHex = "f".repeat(64)
        server.start()
        try {
            server.enqueue(
                MockResponse().setResponseCode(200).setBody(
                    JSONObject().put("source_namespace", namespace)
                        .put("identity_key", keyHex).toString(),
                ),
            )
            val api = WdttImportApi(baseUrlOverride = server.url("/").toString().trimEnd('/'))
            val key = runBlocking { api.offlineIdentityKey("admin-token", namespace) }
            val request = server.takeRequest()
            assertEquals("POST", request.method)
            assertEquals("/api/v1/admin/import/wdtt/offline/identity-key", request.path)
            assertEquals("Bearer admin-token", request.getHeader("Authorization"))
            assertEquals(namespace, JSONObject(request.body.readUtf8()).getString("source_namespace"))
            assertEquals(keyHex, key.encoded.joinToString("") {
                (it.toInt() and 0xff).toString(16).padStart(2, '0')
            })
            key.destroy()
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun offlineIdentityKeyRequiresMatchingNamespaceAndExactHexKey() {
        val namespace = "offline-" + "a".repeat(32)
        val keyHex = "0123456789abcdef".repeat(4)
        val key = WdttImportApi.parseOfflineIdentityKey(
            JSONObject().put("source_namespace", namespace).put("identity_key", keyHex),
            namespace,
        )
        assertEquals("HmacSHA256", key.algorithm)
        assertEquals(32, key.encoded.size)
        assertEquals(keyHex, key.encoded.joinToString("") {
            (it.toInt() and 0xff).toString(16).padStart(2, '0')
        })
        key.destroy()
    }

    @Test
    fun offlineIdentityKeyRejectsNamespaceMismatchMalformedHexAndCoercion() {
        val namespace = "offline-" + "b".repeat(32)
        val validKey = "c".repeat(64)
        val invalidResponses = listOf(
            JSONObject().put("source_namespace", "offline-" + "d".repeat(32))
                .put("identity_key", validKey),
            JSONObject().put("source_namespace", namespace).put("identity_key", "g".repeat(64)),
            JSONObject().put("source_namespace", namespace).put("identity_key", "c".repeat(63)),
            JSONObject().put("source_namespace", namespace).put("identity_key", 123),
            JSONObject().put("source_namespace", 123).put("identity_key", validKey),
            JSONObject().put("identity_key", validKey),
        )
        invalidResponses.forEach { response ->
            assertThrows(IOException::class.java) {
                WdttImportApi.parseOfflineIdentityKey(response, namespace)
            }
        }
        assertThrows(IllegalArgumentException::class.java) {
            WdttImportApi.parseOfflineIdentityKey(
                JSONObject().put("source_namespace", namespace).put("identity_key", validKey),
                "offline-invalid",
            )
        }
    }
}
