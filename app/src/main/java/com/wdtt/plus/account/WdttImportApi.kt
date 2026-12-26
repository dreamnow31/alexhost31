package com.wdtt.plus.account

import com.wdtt.plus.BuildConfig
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONArray
import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.InputStream
import java.math.BigDecimal
import java.nio.ByteBuffer
import java.nio.charset.CodingErrorAction
import java.util.Locale
import java.time.OffsetDateTime
import java.util.concurrent.TimeUnit
import javax.crypto.SecretKey

internal data class WdttImportPlan(
    val id: String,
    val name: String,
    val maxDevices: Int,
    val isActive: Boolean,
    val archived: Boolean,
)

internal data class WdttImportPreview(
    val sourceVersion: String,
    val sourceNamespace: String,
    val total: Int,
    val importable: Int,
    val duplicates: Int,
    val invalid: Int,
    val skippedMain: Int,
    val users: List<WdttImportPreviewUser>,
    val supportsUserOverrides: Boolean = false,
)

internal data class WdttImportPreviewUser(
    val sourceKey: String,
    val username: String,
    val displayName: String,
    val active: Boolean,
    val activeKnown: Boolean,
    val expiresAt: String?,
    val expiryNeedsReview: Boolean,
    val boundDevices: Int,
    val billableDevices: Int,
    val extraDeviceMonthlyKopecks: Long,
    val sourceDeviceLimit: Int,
    val targetDeviceLimit: Int,
    val quotaBytes: Long,
    val trafficUsedBytes: Long,
    val trafficUsedKnown: Boolean,
    val maxDownMbps: Double,
    val maxUpMbps: Double,
    val requiresPasswordReset: Boolean,
    val duplicate: Boolean,
    val importable: Boolean,
    val warnings: List<String>,
)

internal data class WdttImportAccountResult(
    val username: String,
    val setupToken: String,
    val setupTokenExpiresAt: String,
    val sourceFingerprint: String,
    val requiresDeviceReenrollment: Boolean,
)

internal data class WdttImportCommitResult(
    val batchId: String,
    val imported: Int,
    val accounts: List<WdttImportAccountResult>,
)

internal data class WdttImportUserOverride(
    val sourceFingerprint: String,
    val username: String,
    val planId: String,
    val expiresAt: String,
    val targetDeviceLimit: Int,
    val quotaBytes: Long,
)

internal fun encodeWdttImportUserOverrides(overrides: List<WdttImportUserOverride>): String =
    JSONArray().apply {
        overrides.forEach { override ->
            put(JSONObject().apply {
                put("source_fingerprint", override.sourceFingerprint)
                put("username", override.username)
                put("plan_id", override.planId)
                put("expires_at", override.expiresAt)
                put("target_device_limit", override.targetDeviceLimit)
                put("quota_bytes", override.quotaBytes)
            })
        }
    }.toString()

internal fun parseWdttImportUserOverrides(serialized: String): List<WdttImportUserOverride> {
    val array = try { JSONArray(serialized) } catch (_: Exception) {
        throw IllegalArgumentException("Saved WDTT override recovery data is invalid.")
    }
    require(array.length() <= 20) { "Too many saved WDTT overrides." }
    return buildList {
        for (index in 0 until array.length()) {
            val item = array.optJSONObject(index)
                ?: throw IllegalArgumentException("Saved WDTT override entry is invalid.")
            val sourceFingerprint = item.opt("source_fingerprint") as? String
                ?: throw IllegalArgumentException("Saved WDTT fingerprint is invalid.")
            val username = item.opt("username") as? String
                ?: throw IllegalArgumentException("Saved WDTT username is invalid.")
            val planId = item.opt("plan_id") as? String
                ?: throw IllegalArgumentException("Saved WDTT plan is invalid.")
            val expiresAt = item.opt("expires_at") as? String
                ?: throw IllegalArgumentException("Saved WDTT expiry is invalid.")
            fun exactLong(key: String): Long {
                val value = item.opt(key) as? Number
                    ?: throw IllegalArgumentException("Saved WDTT $key is invalid.")
                if (value is Float || value is Double) {
                    throw IllegalArgumentException("Saved WDTT $key is invalid.")
                }
                return try { BigDecimal(value.toString()).longValueExact() } catch (_: Exception) {
                    throw IllegalArgumentException("Saved WDTT $key is invalid.")
                }
            }
            val targetDeviceLimit = exactLong("target_device_limit")
            val quotaBytes = exactLong("quota_bytes")
            require(targetDeviceLimit in 1L..20L && quotaBytes >= 0L)
            add(WdttImportUserOverride(
                sourceFingerprint = sourceFingerprint,
                username = username,
                planId = planId,
                expiresAt = expiresAt,
                targetDeviceLimit = targetDeviceLimit.toInt(),
                quotaBytes = quotaBytes,
            ))
        }
    }
}

internal fun validateWdttImportUserOverrides(
    selectedSourceKeys: List<String>,
    overrides: List<WdttImportUserOverride>,
) {
    if (overrides.isEmpty()) return
    require(overrides.size == selectedSourceKeys.size)
    require(overrides.map { it.sourceFingerprint }.distinct().size == overrides.size)
    require(overrides.map { it.username.lowercase(Locale.ROOT) }.distinct().size == overrides.size)
    require(overrides.all { override ->
        override.sourceFingerprint in selectedSourceKeys &&
            override.sourceFingerprint.matches(Regex("[0-9a-f]{64}")) &&
            override.username.matches(Regex("[a-z0-9][a-z0-9._@+-]{2,63}")) &&
            (override.planId.isBlank() || override.planId.matches(Regex("[a-z0-9][a-z0-9_-]{1,63}"))) &&
            override.expiresAt.length <= 64 &&
            (override.expiresAt.isBlank() || runCatching { OffsetDateTime.parse(override.expiresAt) }.isSuccess) &&
            override.targetDeviceLimit in 1..20 &&
            override.quotaBytes >= 0L
    })
}

private const val MAX_WDTT_IMPORT_RESPONSE_BYTES = 2 * 1024 * 1024

private class WipingWdttImportBuffer : ByteArrayOutputStream() {
    fun wipe() {
        buf.fill(0)
        reset()
    }
}

internal fun readBoundedWdttImportResponse(input: InputStream): String {
    val output = WipingWdttImportBuffer()
    val buffer = ByteArray(8192)
    try {
        var total = 0
        while (true) {
            val count = input.read(buffer)
            if (count < 0) break
            if (count == 0) {
                // Defend against non-conforming response streams that report no progress.
                val singleByte = input.read()
                if (singleByte < 0) break
                total++
                if (total > MAX_WDTT_IMPORT_RESPONSE_BYTES) {
                    throw IOException("WDTT import API response is too large.")
                }
                output.write(singleByte)
                continue
            }
            total += count
            if (total > MAX_WDTT_IMPORT_RESPONSE_BYTES) {
                throw IOException("WDTT import API response is too large.")
            }
            output.write(buffer, 0, count)
        }
        if (total == 0) throw IOException("WDTT import API returned an empty response.")
        val bytes = output.toByteArray()
        try {
            return try {
                Charsets.UTF_8.newDecoder()
                    .onMalformedInput(CodingErrorAction.REPORT)
                    .onUnmappableCharacter(CodingErrorAction.REPORT)
                    .decode(ByteBuffer.wrap(bytes))
                    .toString()
            } catch (failure: Exception) {
                throw IOException("WDTT import API returned invalid UTF-8.", failure)
            }
        } finally {
            bytes.fill(0)
        }
    } finally {
        buffer.fill(0)
        output.wipe()
    }
}

internal class WdttImportApi(
    baseUrlOverride: String? = null,
    private val client: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(8, TimeUnit.SECONDS)
        .readTimeout(12, TimeUnit.SECONDS)
        .writeTimeout(12, TimeUnit.SECONDS)
        .callTimeout(20, TimeUnit.SECONDS)
        // A commit can have succeeded even if its response was lost; recovery is explicit.
        .retryOnConnectionFailure(false)
        // Never forward admin credentials or source passwords through HTTP redirects.
        .followRedirects(false)
        .followSslRedirects(false)
        .build(),
) {
    private val baseUrl = (baseUrlOverride ?: BuildConfig.ALEXHOST31_API_BASE_URL).trimEnd('/')
    private val jsonMediaType = "application/json; charset=utf-8".toMediaType()

    suspend fun loginAdmin(email: String, password: String): String = withContext(Dispatchers.IO) {
        require(email.isNotBlank() && email.length <= 254)
        require(password.isNotEmpty() && password.length <= 1024)
        val payload = JSONObject().put("email", email.trim()).put("password", password)
        parseAdminAccessToken(execute(
            Request.Builder().url("$baseUrl/api/v1/admin/auth/login")
                .post(payload.toString().toRequestBody(jsonMediaType)).build()
        ))
    }

    suspend fun logoutAdmin(adminAccessToken: String) = withContext(Dispatchers.IO) {
        require(adminAccessToken.isNotBlank())
        execute(
            Request.Builder().url("$baseUrl/api/v1/admin/auth/logout")
                .header("Authorization", "Bearer $adminAccessToken")
                .post("{}".toRequestBody(jsonMediaType)).build()
        )
        Unit
    }

    suspend fun plans(adminAccessToken: String): List<WdttImportPlan> = withContext(Dispatchers.IO) {
        require(adminAccessToken.isNotBlank())
        val response = execute(
            Request.Builder().url("$baseUrl/api/v1/admin/plans")
                .header("Authorization", "Bearer $adminAccessToken").get().build()
        )
        parsePlans(response)
    }

    suspend fun offlineIdentityKey(
        adminAccessToken: String,
        sourceNamespace: String,
    ): WdttOfflineIdentityKey = withContext(Dispatchers.IO) {
        require(adminAccessToken.isNotBlank())
        require(sourceNamespace.matches(Regex("offline-[0-9a-f]{32}"))) {
            "Invalid offline WDTT source namespace."
        }
        val payload = JSONObject().put("source_namespace", sourceNamespace)
        parseOfflineIdentityKey(
            execute(
                Request.Builder().url("$baseUrl/api/v1/admin/import/wdtt/offline/identity-key")
                    .header("Authorization", "Bearer $adminAccessToken")
                    .post(payload.toString().toRequestBody(jsonMediaType)).build()
            ),
            sourceNamespace,
        )
    }

    suspend fun offlineCommit(
        adminAccessToken: String,
        sourceNamespace: String,
        planId: String,
        idempotencyKey: String,
        identityKey: SecretKey,
        records: List<WdttOfflineImportRecord>,
    ): WdttImportCommitResult = withContext(Dispatchers.IO) {
        require(adminAccessToken.isNotBlank())
        require(sourceNamespace.matches(Regex("offline-[0-9a-f]{32}")))
        require(planId.matches(Regex("[a-z0-9][a-z0-9_-]{1,63}")))
        require(idempotencyKey.matches(Regex("[A-Za-z0-9._:-]{16,128}")))
        require(records.isNotEmpty() && records.size <= 20)
        require(records.map { it.sourceKey }.distinct().size == records.size)
        records.forEach { record ->
            require(record.sourceKey.matches(Regex("[0-9a-f]{64}")))
            require(record.username == "wdtt_${record.sourceKey.take(20)}")
            require(record.importable && !record.duplicate && record.active && record.activeKnown && !record.expiryNeedsReview)
            require(record.requiresPasswordReset)
            require(record.displayName.toByteArray(Charsets.UTF_8).size <= 100)
            require(record.trafficUsedLabel.toByteArray(Charsets.UTF_8).size <= 64)
            require(record.sourceDeviceLimit in 1..20)
            require(record.targetDeviceLimit in 1..record.sourceDeviceLimit)
            require(record.boundDevices in record.deviceIds.size..record.targetDeviceLimit)
            require(record.billableDevices == maxOf(record.boundDevices - 5, 0))
            require(record.extraDeviceMonthlyKopecks == record.billableDevices * 2_000L)
            require(record.quotaBytes in 0..1_000_000_000_000_000L)
            require(record.trafficUsedBytes in 0..((1L shl 61) - 1))
            require(record.maxDownMbps.isFinite() && record.maxDownMbps in 0.0..10_000.0)
            require(record.maxUpMbps.isFinite() && record.maxUpMbps in 0.0..10_000.0)
            require(record.deviceIds.size <= 20 && record.deviceIds.distinct().size == record.deviceIds.size)
            require(record.deviceIds.all {
                it.isNotBlank() && it.toByteArray(Charsets.UTF_8).size <= 128
            })
        }
        val recordArray = JSONArray()
        records.forEach { record ->
            val user = JSONObject()
                .put("source_key", record.sourceKey)
                .put("username", record.username)
                .put("display_name", record.displayName)
                .put("active", record.active)
                .put("active_known", record.activeKnown)
                .put("expiry_needs_review", record.expiryNeedsReview)
                .put("bound_devices", record.boundDevices)
                .put("billable_devices", record.billableDevices)
                .put("extra_device_monthly_kopecks", record.extraDeviceMonthlyKopecks)
                .put("source_device_limit", record.sourceDeviceLimit)
                .put("target_device_limit", record.targetDeviceLimit)
                .put("quota_bytes", record.quotaBytes)
                .put("traffic_used_bytes", record.trafficUsedBytes)
                .put("traffic_used_known", record.trafficUsedKnown)
                .put("traffic_used_label", record.trafficUsedLabel)
                .put("max_down_mbps", record.maxDownMbps)
                .put("max_up_mbps", record.maxUpMbps)
                .put("requires_password_reset", record.requiresPasswordReset)
                .put("duplicate", record.duplicate)
                .put("importable", record.importable)
                .put("device_ids", JSONArray(record.deviceIds))
                .put("expires_at", record.expiresAt?.toString() ?: JSONObject.NULL)
            recordArray.put(
                JSONObject()
                    .put("user", user)
                    .put("signature", WdttOfflineImportSigner.sign(identityKey, sourceNamespace, record)),
            )
        }
        val payload = JSONObject()
            .put("source_namespace", sourceNamespace)
            .put("plan_id", planId)
            .put("idempotency_key", idempotencyKey)
            .put("records", recordArray)
        parseCommitResult(execute(
            Request.Builder().url("$baseUrl/api/v1/admin/import/wdtt/offline/commit")
                .header("Authorization", "Bearer $adminAccessToken")
                .post(payload.toString().toRequestBody(jsonMediaType)).build()
        ))
    }

    suspend fun preview(
        adminAccessToken: String,
        panelUrl: String,
        username: String,
        password: String,
    ): WdttImportPreview = withContext(Dispatchers.IO) {
        require(adminAccessToken.isNotBlank())
        require(panelUrl.startsWith("https://", ignoreCase = true) && panelUrl.length <= 2048)
        require(username.isNotBlank() && username.length <= 128)
        require(password.isNotEmpty() && password.length <= 1024)
        val payload = JSONObject()
            .put("panel_url", panelUrl.trim())
            .put("username", username.trim())
            .put("password", password)
        parsePreview(execute(
            Request.Builder().url("$baseUrl/api/v1/admin/import/wdtt/preview")
                .header("Authorization", "Bearer $adminAccessToken")
                .post(payload.toString().toRequestBody(jsonMediaType)).build()
        ))
    }

    suspend fun commit(
        adminAccessToken: String,
        panelUrl: String,
        username: String,
        password: String,
        planId: String,
        idempotencyKey: String,
        selectedSourceKeys: List<String>,
        userOverrides: List<WdttImportUserOverride> = emptyList(),
    ): WdttImportCommitResult = withContext(Dispatchers.IO) {
        require(adminAccessToken.isNotBlank())
        require(panelUrl.startsWith("https://", ignoreCase = true) && panelUrl.length <= 2048)
        require(username.isNotBlank() && username.length <= 128)
        require(password.isNotEmpty() && password.length <= 1024)
        require(planId.isNotBlank() && planId.length <= 64)
        require(idempotencyKey.matches(Regex("[A-Za-z0-9._:-]{16,128}")))
        require(selectedSourceKeys.isNotEmpty() && selectedSourceKeys.size <= 20)
        require(selectedSourceKeys.distinct().size == selectedSourceKeys.size)
        require(selectedSourceKeys.all { it.matches(Regex("[0-9a-f]{64}")) })
        validateWdttImportUserOverrides(selectedSourceKeys, userOverrides)
        val payload = JSONObject()
            .put("panel_url", panelUrl.trim())
            .put("username", username.trim())
            .put("password", password)
            .put("plan_id", planId)
            .put("idempotency_key", idempotencyKey)
            .put("selected_source_keys", JSONArray(selectedSourceKeys))
        if (userOverrides.isNotEmpty()) {
            val overridesJson = JSONArray()
            userOverrides.forEach { override ->
                val item = JSONObject()
                    .put("source_fingerprint", override.sourceFingerprint)
                    .put("username", override.username)
                    .put("expires_at", override.expiresAt)
                    .put("target_device_limit", override.targetDeviceLimit)
                    .put("quota_bytes", override.quotaBytes)
                if (override.planId.isNotBlank()) item.put("plan_id", override.planId)
                overridesJson.put(item)
            }
            payload.put("user_overrides", overridesJson)
        }
        parseCommitResult(execute(
            Request.Builder().url("$baseUrl/api/v1/admin/import/wdtt/commit")
                .header("Authorization", "Bearer $adminAccessToken")
                .post(payload.toString().toRequestBody(jsonMediaType)).build()
        ))
    }

    suspend fun reissueSetupToken(
        adminAccessToken: String,
        sourceNamespace: String,
        sourceFingerprint: String,
    ): WdttImportAccountResult = withContext(Dispatchers.IO) {
        require(adminAccessToken.isNotBlank())
        require(sourceNamespace.isNotBlank() && sourceNamespace.length <= 512)
        require(sourceFingerprint.matches(Regex("[0-9a-f]{64}")))
        val payload = JSONObject()
            .put("source_namespace", sourceNamespace)
            .put("source_fingerprint", sourceFingerprint)
        parseAccountResult(execute(
            Request.Builder().url("$baseUrl/api/v1/admin/import/wdtt/setup-token/reissue")
                .header("Authorization", "Bearer $adminAccessToken")
                .post(payload.toString().toRequestBody(jsonMediaType)).build()
        ))
    }

    private fun execute(request: Request): JSONObject {
        client.newCall(request).execute().use { response ->
            val body = response.body ?: throw IOException("WDTT import API returned an empty response.")
            if (body.contentLength() > MAX_WDTT_IMPORT_RESPONSE_BYTES) {
                throw IOException("WDTT import API response is too large.")
            }
            val raw = body.byteStream().use(::readBoundedWdttImportResponse)
            if (!response.isSuccessful) {
                val message = runCatching { JSONObject(raw).optString("error") }
                    .getOrNull()?.takeIf { it.isNotBlank() }
                    ?: "WDTT import API returned HTTP ${response.code}."
                throw AccountApiException(message, response.code)
            }
            if (raw.isBlank()) throw IOException("WDTT import API returned an empty response.")
            return try {
                JSONObject(raw)
            } catch (_: Exception) {
                throw IOException("WDTT import API returned an invalid response.")
            }
        }
    }

    companion object {

        internal fun parseOfflineIdentityKey(
            json: JSONObject,
            expectedSourceNamespace: String,
        ): WdttOfflineIdentityKey {
            require(expectedSourceNamespace.matches(Regex("offline-[0-9a-f]{32}"))) {
                "Invalid offline WDTT source namespace."
            }
            val sourceNamespace = json.opt("source_namespace") as? String
                ?: throw IOException("WDTT import API returned an invalid offline source namespace.")
            val identityKeyHex = json.opt("identity_key") as? String
                ?: throw IOException("WDTT import API returned an invalid offline identity key.")
            if (sourceNamespace != expectedSourceNamespace ||
                !identityKeyHex.matches(Regex("[0-9a-f]{64}"))
            ) {
                throw IOException("WDTT import API returned an invalid offline identity key.")
            }
            val keyBytes = ByteArray(32)
            try {
                for (index in keyBytes.indices) {
                    val offset = index * 2
                    keyBytes[index] = identityKeyHex.substring(offset, offset + 2).toInt(16).toByte()
                }
                return WdttOfflineIdentityKey(keyBytes)
            } finally {
                keyBytes.fill(0)
            }
        }

        internal fun parseAdminAccessToken(json: JSONObject): String {
            val token = json.opt("access_token") as? String
                ?: throw AccountApiException("Сервер не вернул корректный токен администратора.")
            if (token.isBlank() || token.length > 16_384) {
                throw AccountApiException("Сервер не вернул корректный токен администратора.")
            }
            return token
        }

        internal fun parsePlans(json: JSONObject): List<WdttImportPlan> {
            val items = json.optJSONArray("plans")
                ?: throw IOException("WDTT import API response is missing plans.")
            if (items.length() > 200) throw IOException("WDTT import API returned too many plans.")
            return buildList {
                for (index in 0 until items.length()) {
                    val item = items.optJSONObject(index)
                        ?: throw IOException("WDTT import API returned an invalid plan.")
                    val id = item.requiredString("id")
                    val name = item.requiredString("name")
                    val maxDevices = item.requiredInt("max_devices")
                    val isActive = item.requiredBoolean("is_active")
                    val archivedAt = item.optionalString("archived_at")
                    if (!id.matches(Regex("[a-z0-9][a-z0-9_-]{1,63}")) ||
                        name.isBlank() || name.length > 100 || maxDevices < 0
                    ) {
                        throw IOException("WDTT import API returned an invalid plan.")
                    }
                    add(WdttImportPlan(
                        id = id,
                        name = name,
                        maxDevices = maxDevices,
                        isActive = isActive,
                        archived = !archivedAt.isNullOrBlank(),
                    ))
                }
            }.filter { it.isActive && !it.archived && it.maxDevices >= 5 }
        }

        internal fun parsePreview(json: JSONObject): WdttImportPreview {
            val items = json.optJSONArray("users")
                ?: throw IOException("WDTT import API response is missing preview users.")
            if (items.length() > 5_000) throw IOException("WDTT import API returned too many preview users.")
            val parsedUsers = buildList {
                for (index in 0 until items.length()) {
                    val item = items.optJSONObject(index)
                        ?: throw IOException("WDTT import API returned an invalid preview user.")
                    val sourceKey = item.strictString("source_key").trim()
                    val username = item.strictString("username").trim().take(128)
                    val displayName = item.strictString("display_name", "").trim().take(100)
                    val active = item.strictBoolean("active")
                    val activeKnown = item.strictBoolean("active_known")
                    val expiryNeedsReview = item.strictBoolean("expiry_needs_review")
                    val duplicate = item.strictBoolean("duplicate")
                    val boundDevices = item.strictInt("bound_devices", 0)
                    val billableDevices = item.strictInt("billable_devices", 0)
                    val extraDeviceMonthlyKopecks = item.strictLong("extra_device_monthly_kopecks", 0L)
                    val sourceDeviceLimit = item.strictInt("source_device_limit", 0)
                    val targetDeviceLimit = item.strictInt("target_device_limit", 0)
                    val quotaBytes = item.strictLong("quota_bytes", 0L)
                    val trafficUsedBytes = item.strictLong("traffic_used_bytes", 0L)
                    val maxDownMbps = item.strictDouble("max_down_mbps", 0.0)
                    val maxUpMbps = item.strictDouble("max_up_mbps", 0.0)
                    if (boundDevices < 0 || billableDevices < 0 || extraDeviceMonthlyKopecks < 0L ||
                        sourceDeviceLimit < 0 || targetDeviceLimit < 0 || quotaBytes < 0L ||
                        trafficUsedBytes < 0L || maxDownMbps < 0.0 || maxUpMbps < 0.0
                    ) {
                        throw IOException("WDTT import API returned negative preview limits or counters.")
                    }
                    val importable = item.strictBoolean("importable") &&
                        sourceKey.matches(Regex("[0-9a-f]{64}")) &&
                        username.isNotBlank() &&
                        activeKnown &&
                        active &&
                        !expiryNeedsReview &&
                        !duplicate &&
                        targetDeviceLimit > 0 &&
                        boundDevices <= targetDeviceLimit
                    add(WdttImportPreviewUser(
                        sourceKey = sourceKey,
                        username = username,
                        displayName = displayName,
                        active = active,
                        activeKnown = activeKnown,
                        expiresAt = item.strictString("expires_at", "").trim()
                            .takeIf { it.isNotBlank() && it != "null" },
                        expiryNeedsReview = expiryNeedsReview,
                        boundDevices = boundDevices,
                        billableDevices = billableDevices,
                        extraDeviceMonthlyKopecks = extraDeviceMonthlyKopecks,
                        sourceDeviceLimit = sourceDeviceLimit,
                        targetDeviceLimit = targetDeviceLimit,
                        quotaBytes = quotaBytes,
                        trafficUsedBytes = trafficUsedBytes,
                        trafficUsedKnown = item.strictBoolean("traffic_used_known"),
                        maxDownMbps = maxDownMbps,
                        maxUpMbps = maxUpMbps,
                        requiresPasswordReset = item.strictBoolean("requires_password_reset"),
                        duplicate = duplicate,
                        importable = importable,
                        warnings = parseStrings(item.optionalArray("warnings"), 20, 240),
                    ))
                }
            }
            val duplicateSourceKeys = parsedUsers.groupingBy { it.sourceKey }.eachCount()
            val duplicateUsernames = parsedUsers.groupingBy { it.username.lowercase(Locale.ROOT) }.eachCount()
            val users = parsedUsers.map { user ->
                if ((duplicateSourceKeys[user.sourceKey] ?: 0) > 1 ||
                    (duplicateUsernames[user.username.lowercase(Locale.ROOT)] ?: 0) > 1
                ) {
                    user.copy(duplicate = true, importable = false)
                } else {
                    user
                }
            }
            val sourceVersion = json.strictString("source_version")
            val sourceNamespace = json.strictString("source_namespace")
            if (sourceVersion.isBlank() || sourceVersion.length > 32 ||
                sourceNamespace.isBlank() || sourceNamespace.length > 512
            ) {
                throw IOException("WDTT import API returned invalid source metadata.")
            }
            val total = json.strictInt("total", 0)
            val duplicates = json.strictInt("duplicates", 0)
            val invalid = json.strictInt("invalid", 0)
            val skippedMain = json.strictInt("skipped_main", 0)
            if (total < users.size || duplicates < 0 || invalid < 0 || skippedMain < 0) {
                throw IOException("WDTT import API returned invalid preview counts.")
            }
            return WdttImportPreview(
                sourceVersion = sourceVersion,
                sourceNamespace = sourceNamespace,
                total = total,
                importable = users.count { it.importable },
                duplicates = duplicates,
                invalid = invalid,
                skippedMain = skippedMain,
                users = users,
                supportsUserOverrides = if (json.has("supports_user_overrides")) json.strictBoolean("supports_user_overrides") else false,
            )
        }

        internal fun parseCommitResult(json: JSONObject): WdttImportCommitResult {
            val items = json.optJSONArray("accounts")
                ?: throw IOException("WDTT import response is missing account credentials.")
            if (items.length() !in 1..20) {
                throw IOException("WDTT import response contains an invalid number of account credentials.")
            }
            val accounts = buildList {
                for (index in 0 until items.length()) {
                    val item = items.optJSONObject(index)
                        ?: throw IOException("WDTT import response contains an invalid account credential.")
                    add(parseAccountResult(item))
                }
            }
            val imported = json.requiredInt("imported")
            val batchId = json.requiredString("batch_id")
            if (batchId.isBlank() || imported !in 1..20 || accounts.size != imported) {
                throw IOException("WDTT import response is incomplete; use audited setup-token recovery for the selected accounts.")
            }
            return WdttImportCommitResult(
                batchId = batchId,
                imported = imported,
                accounts = accounts,
            )
        }

        internal fun parseAccountResult(json: JSONObject): WdttImportAccountResult {
            val result = WdttImportAccountResult(
                username = json.requiredString("username"),
                setupToken = json.requiredString("setup_token"),
                setupTokenExpiresAt = json.requiredString("setup_token_expires_at"),
                sourceFingerprint = json.requiredString("source_fingerprint"),
                requiresDeviceReenrollment = json.requiredBoolean("requires_device_reenrollment"),
            )
            if (result.username.isBlank() || result.setupToken.length !in 32..128 ||
                !result.sourceFingerprint.matches(Regex("[0-9a-f]{64}")) ||
                result.setupTokenExpiresAt.length > 64 ||
                runCatching { OffsetDateTime.parse(result.setupTokenExpiresAt) }.isFailure) {
                throw IOException("WDTT import API returned an invalid one-time setup credential.")
            }
            return result
        }

        private fun JSONObject.optionalArray(key: String): JSONArray? {
            if (!has(key) || isNull(key)) return null
            return optJSONArray(key)
                ?: throw IOException("WDTT import API returned an invalid $key field.")
        }

        private fun JSONObject.strictBoolean(key: String): Boolean {
            if (!has(key) || isNull(key)) return false
            return opt(key) as? Boolean
                ?: throw IOException("WDTT import API returned an invalid $key field.")
        }

        private fun JSONObject.strictString(key: String, default: String? = null): String {
            if (!has(key) || isNull(key)) {
                return default ?: throw IOException("WDTT import API returned a missing $key field.")
            }
            return opt(key) as? String
                ?: throw IOException("WDTT import API returned an invalid $key field.")
        }

        private fun JSONObject.strictLong(key: String, default: Long): Long {
            if (!has(key) || isNull(key)) return default
            val value = opt(key) as? Number
                ?: throw IOException("WDTT import API returned an invalid $key field.")
            if (value is Float || value is Double || value is BigDecimal) {
                throw IOException("WDTT import API returned an invalid $key field.")
            }
            return try {
                BigDecimal(value.toString()).longValueExact()
            } catch (_: Exception) {
                throw IOException("WDTT import API returned an invalid $key field.")
            }
        }

        private fun JSONObject.strictInt(key: String, default: Int): Int {
            val value = strictLong(key, default.toLong())
            if (value !in Int.MIN_VALUE.toLong()..Int.MAX_VALUE.toLong()) {
                throw IOException("WDTT import API returned an invalid $key field.")
            }
            return value.toInt()
        }

        private fun JSONObject.strictDouble(key: String, default: Double): Double {
            if (!has(key) || isNull(key)) return default
            val value = opt(key) as? Number
                ?: throw IOException("WDTT import API returned an invalid $key field.")
            val parsed = value.toDouble()
            if (!parsed.isFinite()) throw IOException("WDTT import API returned an invalid $key field.")
            return parsed
        }

        private fun JSONObject.requiredString(key: String): String =
            opt(key) as? String ?: throw IOException("WDTT import API returned an invalid $key field.")

        private fun JSONObject.requiredBoolean(key: String): Boolean =
            opt(key) as? Boolean ?: throw IOException("WDTT import API returned an invalid $key field.")

        private fun JSONObject.optionalString(key: String): String? {
            if (!has(key) || isNull(key)) return null
            return opt(key) as? String
                ?: throw IOException("WDTT import API returned an invalid $key field.")
        }

        private fun JSONObject.requiredInt(key: String): Int {
            val value = opt(key) as? Number
                ?: throw IOException("WDTT import API returned an invalid $key field.")
            if (value is Float || value is Double) {
                throw IOException("WDTT import API returned an invalid $key field.")
            }
            return try {
                BigDecimal(value.toString()).intValueExact()
            } catch (_: Exception) {
                throw IOException("WDTT import API returned an invalid $key field.")
            }
        }

        private fun parseStrings(array: JSONArray?, maxItems: Int, maxLength: Int): List<String> =
            buildList {
                if (array == null) return@buildList
                for (index in 0 until minOf(array.length(), maxItems)) {
                    val value = array.opt(index) as? String
                        ?: throw IOException("WDTT import API returned an invalid warning entry.")
                    value.take(maxLength).takeIf { it.isNotBlank() }?.let(::add)
                }
            }
    }
}
