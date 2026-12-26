package com.wdtt.plus

import android.content.Context
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.InputStream
import java.nio.ByteBuffer
import java.nio.charset.CharacterCodingException
import java.nio.charset.CodingErrorAction
import org.json.JSONArray
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URLEncoder
import java.nio.charset.StandardCharsets
import java.time.Instant
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

private const val MAX_ADMIN_API_RESPONSE_BYTES = 2 * 1024 * 1024

private class WipingAdminApiBuffer : ByteArrayOutputStream() {
    fun wipe() {
        buf.fill(0)
        reset()
    }
}

internal fun readBoundedAdminApiResponse(input: InputStream): String {
    val output = WipingAdminApiBuffer()
    val buffer = ByteArray(8 * 1024)
    try {
        var total = 0
        while (true) {
            val read = input.read(buffer)
            if (read < 0) break
            if (read == 0) continue
            if (read > MAX_ADMIN_API_RESPONSE_BYTES - total) {
                throw IOException("Ответ Account API слишком большой.")
            }
            total += read
            output.write(buffer, 0, read)
        }
        val bytes = output.toByteArray()
        try {
            return Charsets.UTF_8.newDecoder()
                .onMalformedInput(CodingErrorAction.REPORT)
                .onUnmappableCharacter(CodingErrorAction.REPORT)
                .decode(ByteBuffer.wrap(bytes))
                .toString()
        } catch (_: CharacterCodingException) {
            throw IOException("Ответ Account API содержит некорректный UTF-8.")
        } finally {
            bytes.fill(0)
        }
    } finally {
        buffer.fill(0)
        output.wipe()
    }
}

data class AdminConsoleAccount(
    val id: String,
    val username: String,
    val role: String,
    val active: Boolean,
    val balanceKopecks: Long,
    val subscriptionId: String?,
    val subscriptionStatus: String?,
    val subscriptionEndsAt: String?,
    val autoRenew: Boolean,
    val planId: String?,
    val planName: String?,
    val trafficUsedBytes: Long,
    val trafficQuotaBytes: Long?,
    val maxClientMbps: Int?,
    val activeDevices: Int,
    val maxActiveDevices: Int,
)

data class AdminConsolePlan(
    val id: String,
    val name: String,
    val monthlyPriceKopecks: Long,
    val trafficQuotaBytes: Long?,
    val maxClientMbps: Int?,
    val isActive: Boolean,
    val includedDevices: Int,
    val maxDevices: Int,
    val extraDeviceMonthlyKopecks: Long,
)

data class AdminConsoleAddon(
    val id: String,
    val name: String,
    val description: String,
    val priceKopecks: Long,
    val billingPeriodDays: Int,
    val config: String,
    val isActive: Boolean,
)

data class AdminConsoleSubscription(
    val id: String,
    val planId: String,
    val planName: String,
    val status: String,
    val startsAt: String,
    val endsAt: String?,
    val autoRenew: Boolean,
    val priceKopecks: Long,
)

data class AdminConsoleAccountAddon(
    val id: String,
    val addonId: String,
    val name: String,
    val status: String,
    val startsAt: String,
    val endsAt: String?,
    val priceKopecks: Long,
)


data class AdminConsoleRegion(
    val id: String,
    val name: String,
    val countryCode: String,
    val city: String,
    val status: String,
    val loadPercent: Int?,
    val maintenance: Boolean,
)

data class AdminTarvisImportOperation(
    val operationId: String,
    val targetRegionId: String,
    val state: String,
    val clientCount: Int,
)

data class AdminTarvisImportClientStatus(
    val clientIndex: Int,
    val sourceLabel: String,
    val sourceStatus: String,
    val state: String,
    val failureCode: String?,
)

data class AdminTarvisImportStatus(
    val operationId: String,
    val targetRegionId: String,
    val state: String,
    val clientCount: Int,
    val failureCode: String?,
    val clients: List<AdminTarvisImportClientStatus>,
)

private val adminTarvisOperationIdPattern =
    Regex("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")
private val adminTarvisStates = setOf(
    "received", "validated", "staged", "provisioning", "verifying",
    "completed", "compensation_required", "rolled_back", "failed",
)

private fun JSONObject.requiredAdminString(key: String, maxLength: Int, allowBlank: Boolean = false): String {
    val value = opt(key) as? String
        ?: throw IllegalArgumentException("Ответ Account API содержит некорректное поле $key.")
    require(value.length <= maxLength && (allowBlank || value.isNotBlank()) && value.none { it.isISOControl() }) {
        "Ответ Account API содержит некорректное поле $key."
    }
    return value
}

private fun JSONObject.optionalAdminString(key: String, maxLength: Int): String? {
    if (!has(key) || isNull(key)) return null
    return requiredAdminString(key, maxLength, allowBlank = true).takeIf { it.isNotBlank() }
}

private fun JSONObject.requiredAdminInt(key: String, min: Int, max: Int): Int {
    val number = opt(key) as? Number
        ?: throw IllegalArgumentException("Ответ Account API содержит некорректное поле $key.")
    val value = when (number) {
        is Int -> number.toLong()
        is Long -> number
        else -> throw IllegalArgumentException("Ответ Account API содержит некорректное поле $key.")
    }
    require(value in min.toLong()..max.toLong()) {
        "Ответ Account API содержит некорректное поле $key."
    }
    return value.toInt()
}

internal fun parseAdminImportRegions(response: JSONObject): List<AdminConsoleRegion> {
    val regions = response.opt("regions") as? JSONArray
        ?: throw IllegalArgumentException("Account API вернул некорректный список локаций.")
    require(regions.length() <= 100) { "Account API вернул слишком много локаций." }
    val seenIds = mutableSetOf<String>()
    return buildList {
        for (index in 0 until regions.length()) {
            val item = regions.opt(index) as? JSONObject
                ?: throw IllegalArgumentException("Account API вернул некорректную локацию.")
            val id = item.requiredAdminString("id", 64)
            require(id.matches(Regex("^[A-Za-z0-9._-]{1,64}$")) && seenIds.add(id)) {
                "Account API вернул некорректный идентификатор локации."
            }
            val countryCode = item.requiredAdminString("country_code", 2)
            require(countryCode.matches(Regex("^[A-Za-z]{2}$"))) {
                "Account API вернул некорректный код страны локации."
            }
            val status = item.requiredAdminString("status", 32)
            require(status != "offline") { "Account API вернул недоступную локацию." }
            val maintenance = item.opt("maintenance") as? Boolean
                ?: throw IllegalArgumentException("Account API вернул некорректный статус обслуживания локации.")
            require(!maintenance) { "Account API вернул локацию на обслуживании." }
            val loadPercent = if (!item.has("load_percent") || item.isNull("load_percent")) {
                null
            } else {
                item.requiredAdminInt("load_percent", 0, 100)
            }
            add(AdminConsoleRegion(
                id = id,
                name = item.requiredAdminString("name", 80),
                countryCode = countryCode,
                city = item.requiredAdminString("city", 80, allowBlank = true),
                status = status,
                loadPercent = loadPercent,
                maintenance = maintenance,
            ))
        }
    }
}

internal fun parseAdminTarvisImportOperation(response: JSONObject): AdminTarvisImportOperation {
    val operationId = response.requiredAdminString("operation_id", 36)
    require(adminTarvisOperationIdPattern.matches(operationId)) {
        "Ответ Account API содержит некорректный идентификатор операции."
    }
    val state = response.requiredAdminString("state", 32)
    require(state in adminTarvisStates) { "Ответ Account API содержит неизвестное состояние операции." }
    return AdminTarvisImportOperation(
        operationId = operationId,
        targetRegionId = response.requiredAdminString("target_region_id", 64),
        state = state,
        clientCount = response.requiredAdminInt("client_count", 1, 500),
    )
}

internal fun parseAdminTarvisImportStatus(response: JSONObject): AdminTarvisImportStatus {
    val operationId = response.requiredAdminString("operation_id", 36)
    require(adminTarvisOperationIdPattern.matches(operationId)) {
        "Ответ Account API содержит некорректный идентификатор операции."
    }
    val state = response.requiredAdminString("state", 32)
    require(state in adminTarvisStates) { "Ответ Account API содержит неизвестное состояние операции." }
    val clientCount = response.requiredAdminInt("client_count", 1, 500)
    val clients = response.opt("clients") as? JSONArray
        ?: throw IllegalArgumentException("Ответ Account API не содержит список клиентов операции.")
    require(clients.length() == clientCount) {
        "Ответ Account API содержит неполный список клиентов операции."
    }
    val seenIndexes = mutableSetOf<Int>()
    val parsedClients = buildList {
        for (index in 0 until clients.length()) {
            val item = clients.opt(index) as? JSONObject
                ?: throw IllegalArgumentException("Ответ Account API содержит некорректную запись клиента.")
            val clientIndex = item.requiredAdminInt("client_index", 0, 499)
            require(seenIndexes.add(clientIndex)) {
                "Ответ Account API содержит повторяющиеся записи клиентов."
            }
            val sourceStatus = item.requiredAdminString("source_status", 16)
            require(sourceStatus in setOf("active", "expired", "disabled")) {
                "Ответ Account API содержит неизвестный исходный статус клиента."
            }
            val clientState = item.requiredAdminString("state", 32)
            require(clientState in adminTarvisStates) {
                "Ответ Account API содержит неизвестное состояние клиента."
            }
            val failureCode = item.optionalAdminString("failure_code", 64)
            require(failureCode == null || failureCode.matches(Regex("^[a-z0-9_-]{1,64}$"))) {
                "Ответ Account API содержит некорректный код ошибки клиента."
            }
            add(AdminTarvisImportClientStatus(
                clientIndex = clientIndex,
                sourceLabel = item.requiredAdminString("source_label", 80, allowBlank = true),
                sourceStatus = sourceStatus,
                state = clientState,
                failureCode = failureCode,
            ))
        }
    }
    require(seenIndexes == (0 until clientCount).toSet()) {
        "Ответ Account API содержит неполную нумерацию клиентов."
    }
    val failureCode = response.optionalAdminString("failure_code", 64)
    require(failureCode == null || failureCode.matches(Regex("^[a-z0-9_-]{1,64}$"))) {
        "Ответ Account API содержит некорректный код ошибки операции."
    }
    return AdminTarvisImportStatus(
        operationId = operationId,
        targetRegionId = response.requiredAdminString("target_region_id", 64),
        state = state,
        clientCount = clientCount,
        failureCode = failureCode,
        clients = parsedClients,
    )
}

class AdminConsoleApi(context: Context) {
    private val appContext = context.applicationContext
    private val baseUrl = BuildConfig.ALEXHOST31_ACCOUNT_API_URL.trimEnd('/')
    @Volatile private var accessToken: String = ""

    init {
        require(baseUrl.startsWith("https://", ignoreCase = true)) {
            "Центральный Account API должен использовать HTTPS."
        }
    }

    suspend fun login(username: String, password: String) = withContext(Dispatchers.IO) {
        val response = request("POST", "/api/v1/auth/login", body = JSONObject()
            .put("username", username.trim())
            .put("password", password))
        val token = response.opt("access_token") as? String
            ?: throw IllegalArgumentException("Сервер вернул некорректный токен входа.")
        require(token.length in 1..8_192 && token.isNotBlank() && token.none { it.isISOControl() }) {
            "Сервер вернул некорректный токен входа."
        }
        accessToken = token
        try {
            request("GET", "/api/v1/admin/me")
        } catch (error: Exception) {
            accessToken = ""
            throw error
        }
    }

    fun logout() {
        accessToken = ""
    }

    suspend fun listAccounts(query: String = "") = withContext(Dispatchers.IO) {
        val suffix = if (query.isBlank()) "" else "?q=" + URLEncoder.encode(query.trim(), "UTF-8")
        val response = request("GET", "/api/v1/admin/accounts$suffix")
        val array = response.optJSONArray("accounts") ?: JSONArray()
        buildList { for (i in 0 until array.length()) add(parseAccount(array.getJSONObject(i))) }
    }

    suspend fun createAccount(username: String, password: String) = withContext(Dispatchers.IO) {
        parseAccount(request("POST", "/api/v1/admin/accounts", body = JSONObject()
            .put("username", username.trim()).put("password", password)))
    }

    suspend fun updateAccount(
        accountId: String,
        username: String? = null,
        active: Boolean? = null,
        trafficQuotaBytes: Long? = null,
        maxClientMbps: Int? = null,
        maxActiveDevices: Int? = null,
        clearTrafficQuota: Boolean = false,
        clearSpeedLimit: Boolean = false,
    ) = withContext(Dispatchers.IO) {
        val body = JSONObject()
        username?.let { body.put("username", it.trim()) }
        active?.let { body.put("active", it) }
        trafficQuotaBytes?.let { body.put("traffic_quota_bytes", it) }
        maxClientMbps?.let { body.put("max_client_mbps", it) }
        maxActiveDevices?.let { body.put("max_active_devices", it) }
        body.put("clear_traffic_quota", clearTrafficQuota)
        body.put("clear_speed_limit", clearSpeedLimit)
        parseAccount(request("PATCH", "/api/v1/admin/accounts/$accountId", body = body))
    }

    suspend fun deactivateAccount(accountId: String) = withContext(Dispatchers.IO) {
        request("DELETE", "/api/v1/admin/accounts/$accountId")
    }

    suspend fun resetPassword(accountId: String, password: String, revokeSessions: Boolean) = withContext(Dispatchers.IO) {
        request("PUT", "/api/v1/admin/accounts/$accountId/password", body = JSONObject()
            .put("password", password).put("revoke_sessions", revokeSessions))
    }

    suspend fun listPlans() = withContext(Dispatchers.IO) {
        val array = request("GET", "/api/v1/admin/plans").optJSONArray("plans") ?: JSONArray()
        buildList { for (i in 0 until array.length()) add(parsePlan(array.getJSONObject(i))) }
    }

    suspend fun createPlan(plan: AdminConsolePlan) = withContext(Dispatchers.IO) {
        parsePlan(request("POST", "/api/v1/admin/plans", body = planJson(plan)))
    }

    suspend fun updatePlan(plan: AdminConsolePlan) = withContext(Dispatchers.IO) {
        parsePlan(request("PATCH", "/api/v1/admin/plans/${plan.id}", body = planJson(plan)))
    }

    suspend fun deactivatePlan(planId: String) = withContext(Dispatchers.IO) {
        request("DELETE", "/api/v1/admin/plans/$planId")
    }

    suspend fun assignPlan(accountId: String, planId: String, durationDays: Int, autoRenew: Boolean, quotaBytes: Long? = null) =
        withContext(Dispatchers.IO) {
            val body = JSONObject().put("plan_id", planId).put("duration_days", durationDays).put("auto_renew", autoRenew)
            quotaBytes?.let { body.put("traffic_quota_bytes", it) }
            parseSubscription(request("POST", "/api/v1/admin/accounts/$accountId/subscriptions", body = body))
        }

    suspend fun updateSubscription(subscriptionId: String, status: String, endsAt: String?, autoRenew: Boolean, quotaBytes: Long?) =
        withContext(Dispatchers.IO) {
            val body = JSONObject().put("status", status).put("auto_renew", autoRenew)
            if (endsAt.isNullOrBlank()) body.put("ends_at", JSONObject.NULL) else body.put("ends_at", endsAt)
            if (quotaBytes == null) body.put("traffic_quota_bytes", JSONObject.NULL) else body.put("traffic_quota_bytes", quotaBytes)
            parseSubscription(request("PATCH", "/api/v1/admin/subscriptions/$subscriptionId", body = body))
        }

    suspend fun listAddons() = withContext(Dispatchers.IO) {
        val array = request("GET", "/api/v1/admin/addons").optJSONArray("addons") ?: JSONArray()
        buildList { for (i in 0 until array.length()) add(parseAddon(array.getJSONObject(i))) }
    }

    suspend fun createAddon(addon: AdminConsoleAddon) = withContext(Dispatchers.IO) {
        parseAddon(request("POST", "/api/v1/admin/addons", body = addonJson(addon)))
    }

    suspend fun updateAddon(addon: AdminConsoleAddon) = withContext(Dispatchers.IO) {
        parseAddon(request("PATCH", "/api/v1/admin/addons/${addon.id}", body = addonJson(addon)))
    }

    suspend fun deactivateAddon(addonId: String) = withContext(Dispatchers.IO) {
        request("DELETE", "/api/v1/admin/addons/$addonId")
    }

    suspend fun listAccountAddons(accountId: String) = withContext(Dispatchers.IO) {
        val array = request("GET", "/api/v1/admin/accounts/$accountId/addons").optJSONArray("addons") ?: JSONArray()
        buildList { for (i in 0 until array.length()) {
            val item = array.getJSONObject(i)
            add(AdminConsoleAccountAddon(
                id=item.getString("id"), addonId=item.getString("addon_id"), name=item.getString("name"),
                status=item.getString("status"), startsAt=item.getString("starts_at"),
                endsAt=item.optString("ends_at").takeIf { it.isNotBlank() && it!="null" },
                priceKopecks=item.optLong("price_kopecks")
            ))
        } }
    }

    suspend fun assignAddon(accountId: String, addonId: String, idempotencyKey: String, chargeBalance: Boolean) =
        withContext(Dispatchers.IO) {
            request("POST", "/api/v1/admin/accounts/$accountId/addons/$addonId",
                body = JSONObject().put("idempotency_key", idempotencyKey).put("charge_balance", chargeBalance))
        }

    suspend fun revokeAddon(accountId: String, addonInstanceId: String) = withContext(Dispatchers.IO) {
        request("DELETE", "/api/v1/admin/accounts/$accountId/addons/assignments/$addonInstanceId")
    }


    suspend fun listTarvisImportRegions() = withContext(Dispatchers.IO) {
        parseAdminImportRegions(request("GET", "/api/v1/admin/tarvis-import-regions"))
    }

    suspend fun stageTarvisImport(
        targetRegionId: String,
        preview: TarvisImportPreview,
        idempotencyKey: String,
        selectedClients: List<TarvisImportPreviewClient> = preview.clients,
    ) = withContext(Dispatchers.IO) {
        require(targetRegionId.isNotBlank() && idempotencyKey.isNotBlank())
        require(selectedClients.isNotEmpty() && selectedClients.size <= preview.clients.size) {
            "Выберите хотя бы одного клиента для подготовки импорта."
        }
        val previewClientsById = preview.clients.associateBy { it.rowId }
        require(selectedClients.map { it.rowId }.distinct().size == selectedClients.size &&
            selectedClients.all { previewClientsById[it.rowId] == it }) {
            "Выбранные записи не принадлежат текущему предпросмотру TARVIS."
        }
        val clients = JSONArray()
        selectedClients.forEach { client ->
            require(client.sourceRecordSha256.matches(Regex("^[0-9a-f]{64}$"))) {
                "Некорректный отпечаток записи TARVIS."
            }
            val totalTraffic = Math.addExact(client.downBytes, client.upBytes)
            val item = JSONObject()
                .put("source_record_sha256", client.sourceRecordSha256)
                .put("source_label", client.label)
                .put("source_status", client.accessStatus)
                .put("source_expires_at", client.expiresAtUnix?.let { Instant.ofEpochSecond(it).toString() } ?: JSONObject.NULL)
                .put("traffic_bytes", totalTraffic)
                .put("download_traffic_bytes", client.downBytes)
                .put("upload_traffic_bytes", client.upBytes)
                .put("quota_mode", client.quotaMode)
                .put("quota_bytes", if (client.quotaMode == "total") client.quotaBytes ?: JSONObject.NULL else JSONObject.NULL)
                .put("download_quota_bytes", if (client.quotaMode == "split") client.downloadQuotaBytes ?: JSONObject.NULL else JSONObject.NULL)
                .put("upload_quota_bytes", if (client.quotaMode == "split") client.uploadQuotaBytes ?: JSONObject.NULL else JSONObject.NULL)
                .put("speed_limit_mbps", client.speedLimitMbps ?: JSONObject.NULL)
                .put("download_speed_kbps", client.downloadKbps)
                .put("upload_speed_kbps", client.uploadKbps)
            clients.put(item)
        }
        val response = request("POST", "/api/v1/admin/tarvis-imports", body = JSONObject()
            .put("target_region_id", targetRegionId)
            .put("idempotency_key", idempotencyKey)
            .put("source_format_version", preview.sourceFormatVersion)
            .put("clients", clients))
        parseAdminTarvisImportOperation(response).also { operation ->
            require(operation.targetRegionId == targetRegionId) {
                "Account API вернул операцию для другой локации."
            }
        }
    }

    suspend fun getTarvisImportStatus(operationId: String) = withContext(Dispatchers.IO) {
        require(adminTarvisOperationIdPattern.matches(operationId)) {
            "Некорректный идентификатор операции TARVIS."
        }
        val response = request("GET", "/api/v1/admin/tarvis-imports/$operationId")
        parseAdminTarvisImportStatus(response).also { status ->
            require(status.operationId == operationId) {
                "Account API вернул статус другой операции."
            }
        }
    }

    private fun request(method: String, path: String, body: JSONObject? = null): JSONObject {
        val connection = openDefaultHttpConnection(appContext, baseUrl + path)
        try {
            connection.instanceFollowRedirects = false
            connection.useCaches = false
            connection.requestMethod = method
            connection.connectTimeout = 12_000
            connection.readTimeout = 20_000
            connection.setRequestProperty("Accept", "application/json")
            connection.setRequestProperty("Cache-Control", "no-store")
            if (accessToken.isNotBlank()) connection.setRequestProperty("Authorization", "Bearer $accessToken")
            if (body != null) {
                connection.doOutput = true
                connection.setRequestProperty("Content-Type", "application/json; charset=utf-8")
                val requestBytes = body.toString().toByteArray(StandardCharsets.UTF_8)
                try {
                    connection.outputStream.use { it.write(requestBytes) }
                } finally {
                    requestBytes.fill(0)
                }
            }
            val code = connection.responseCode
            val contentLength = connection.contentLength
            if (contentLength > MAX_ADMIN_API_RESPONSE_BYTES) {
                throw IOException("Ответ Account API слишком большой.")
            }
            val stream = if (code in 200..299) connection.inputStream else connection.errorStream
            val text = stream?.use(::readBoundedAdminApiResponse).orEmpty()
            if (code !in 200..299) {
                val message = runCatching {
                    val payload = JSONObject(text)
                    payload.optString("message").ifBlank { payload.optString("error") }
                }.getOrNull()?.takeIf { it.isNotBlank() } ?: "Ошибка Account API ($code)."
                throw IllegalStateException(message)
            }
            return if (text.isBlank()) JSONObject() else JSONObject(text)
        } finally {
            connection.disconnect()
        }
    }

    private fun planJson(plan: AdminConsolePlan) = JSONObject()
        .put("id", plan.id).put("name", plan.name)
        .put("monthly_price_kopecks", plan.monthlyPriceKopecks)
        .put("traffic_quota_bytes", plan.trafficQuotaBytes ?: JSONObject.NULL)
        .put("max_client_mbps", plan.maxClientMbps ?: JSONObject.NULL)
        .put("is_active", plan.isActive)

    private fun addonJson(addon: AdminConsoleAddon) = JSONObject()
        .put("id", addon.id).put("name", addon.name).put("description", addon.description)
        .put("price_kopecks", addon.priceKopecks).put("billing_period_days", addon.billingPeriodDays)
        .put("config", JSONObject(addon.config)).put("is_active", addon.isActive)

    private fun parseAccount(o: JSONObject) = AdminConsoleAccount(
        id = o.getString("id"), username = o.getString("username"), role = o.optString("role","client"),
        active = o.optBoolean("active"), balanceKopecks = o.optLong("balance_kopecks"),
        subscriptionId = o.optString("subscription_id").takeIf { it.isNotBlank() && it!="null" },
        subscriptionStatus = o.optString("subscription_status").takeIf { it.isNotBlank() && it!="null" },
        subscriptionEndsAt = o.optString("subscription_ends_at").takeIf { it.isNotBlank() && it!="null" },
        autoRenew = o.optBoolean("auto_renew"),
        planId = o.optString("plan_id").takeIf { it.isNotBlank() && it!="null" },
        planName = o.optString("plan_name").takeIf { it.isNotBlank() && it!="null" },
        trafficUsedBytes = o.optLong("traffic_used_bytes"),
        trafficQuotaBytes = o.takeLong("traffic_quota_bytes"), maxClientMbps = o.takeInt("max_client_mbps"),
        activeDevices = o.optInt("active_devices"), maxActiveDevices = o.optInt("max_active_devices",50),
    )

    private fun parsePlan(o: JSONObject) = AdminConsolePlan(
        id=o.getString("id"),name=o.getString("name"),monthlyPriceKopecks=o.optLong("monthly_price_kopecks"),
        trafficQuotaBytes=o.takeLong("traffic_quota_bytes"),maxClientMbps=o.takeInt("max_client_mbps"),
        isActive=o.optBoolean("is_active"),includedDevices=o.optInt("included_devices",5),
        maxDevices=o.optInt("max_devices",50),extraDeviceMonthlyKopecks=o.optLong("extra_device_monthly_kopecks",2000)
    )

    private fun parseAddon(o: JSONObject) = AdminConsoleAddon(
        id=o.getString("id"),name=o.getString("name"),description=o.optString("description"),
        priceKopecks=o.optLong("price_kopecks"),billingPeriodDays=o.optInt("billing_period_days"),
        config=o.optJSONObject("config")?.toString() ?: "{}",isActive=o.optBoolean("is_active")
    )

    private fun parseSubscription(o: JSONObject) = AdminConsoleSubscription(
        id=o.getString("id"),planId=o.getString("plan_id"),planName=o.getString("plan_name"),
        status=o.getString("status"),startsAt=o.getString("starts_at"),
        endsAt=o.optString("ends_at").takeIf { it.isNotBlank() && it!="null" },
        autoRenew=o.optBoolean("auto_renew"),priceKopecks=o.optLong("price_kopecks")
    )

    private fun JSONObject.takeLong(name: String): Long? =
        if (!has(name) || isNull(name)) null else optLong(name)

    private fun JSONObject.takeInt(name: String): Int? =
        if (!has(name) || isNull(name)) null else optInt(name)
}
