package com.wdtt.plus

import android.content.Context
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.net.HttpURLConnection
import java.net.URL
import java.nio.charset.StandardCharsets

internal data class StoredAccountSession(
    val username: String,
    val accessToken: String,
)

internal data class AccountSummary(
    val maxClientMbps: Double?,
    val planName: String?,
    val subscriptionStatus: String?,
    val remainingDays: Long?,
)

internal data class AccountLocation(
    val id: String,
    val name: String,
    val countryCode: String,
    val city: String,
    val status: String,
    val loadPercent: Int?,
    val maintenance: Boolean,
)

internal data class AccountLocationCatalog(
    val locations: List<AccountLocation>,
    val currentRegionId: String?,
    val heartbeatTtlSeconds: Int,
)

internal class AccountApiException(
    val statusCode: Int,
    message: String,
) : Exception(message)

internal class AccountApiClient(
    context: Context,
    private val settingsStore: SettingsStore = SettingsStore(context.applicationContext),
    private val baseUrl: String = BuildConfig.ALEXHOST31_ACCOUNT_API_URL,
) {
    init {
        val url = URL(baseUrl.trimEnd('/') + "/")
        require(url.protocol.equals("https", ignoreCase = true) && url.host.isNotBlank() && url.userInfo == null && url.query == null && url.ref == null) {
            "Account API must use HTTPS."
        }
    }

    suspend fun login(username: String, password: String): AccountSummary = withContext(Dispatchers.IO) {
        require(username.trim().isNotEmpty() && username.length <= 64) { "Введите имя аккаунта." }
        require(password.isNotEmpty() && password.toByteArray(StandardCharsets.UTF_8).size <= 72) { "Введите пароль аккаунта." }
        val response = request(
            path = "/api/v1/auth/login",
            method = "POST",
            body = JSONObject().put("username", username.trim()).put("password", password),
        )
        val token = response.optString("access_token").trim()
        require(token.isNotEmpty() && token.length <= 256) { "Сервер вернул некорректную сессию." }
        val summary = fetchSummary(token)
        settingsStore.saveAccountSession(username, token)
        summary
    }

    suspend fun refresh(): AccountSummary? = withContext(Dispatchers.IO) {
        val session = settingsStore.loadAccountSession() ?: return@withContext null
        try {
            fetchSummary(session.accessToken)
        } catch (error: AccountApiException) {
            if (error.statusCode == HttpURLConnection.HTTP_UNAUTHORIZED) {
                settingsStore.clearAccountSession()
            }
            throw error
        }
    }

    suspend fun logout() = withContext(Dispatchers.IO) {
        val session = settingsStore.loadAccountSession()
        try {
            if (session != null) {
                request(
                    path = "/api/v1/auth/logout",
                    method = "POST",
                    token = session.accessToken,
                    body = JSONObject(),
                )
            }
        } finally {
            settingsStore.clearAccountSession()
        }
    }

    suspend fun currentUsername(): String? = withContext(Dispatchers.IO) {
        settingsStore.loadAccountSession()?.username
    }

    suspend fun locations(): AccountLocationCatalog = withContext(Dispatchers.IO) {
        val session = settingsStore.loadAccountSession()
            ?: throw AccountApiException(HttpURLConnection.HTTP_UNAUTHORIZED, "Войдите в личный кабинет.")
        try {
            parseAccountLocationCatalog(request(
                path = "/api/v1/account/regions",
                method = "GET",
                token = session.accessToken,
            ))
        } catch (error: AccountApiException) {
            if (error.statusCode == HttpURLConnection.HTTP_UNAUTHORIZED) settingsStore.clearAccountSession()
            throw error
        }
    }

    private fun fetchSummary(token: String): AccountSummary {
        val json = request(
            path = "/api/v1/account/summary",
            method = "GET",
            token = token,
        )
        return parseAccountSummary(json)
    }

    private fun request(
        path: String,
        method: String,
        token: String? = null,
        body: JSONObject? = null,
    ): JSONObject {
        val connection = (URL(baseUrl.trimEnd('/') + path).openConnection() as HttpURLConnection).apply {
            requestMethod = method
            instanceFollowRedirects = false
            connectTimeout = 8_000
            readTimeout = 10_000
            useCaches = false
            setRequestProperty("Accept", "application/json")
            if (token != null) setRequestProperty("Authorization", "Bearer $token")
            if (body != null) {
                doOutput = true
                setRequestProperty("Content-Type", "application/json; charset=utf-8")
            }
        }
        try {
            if (body != null) {
                connection.outputStream.use { output ->
                    output.write(body.toString().toByteArray(StandardCharsets.UTF_8))
                }
            }
            val status = connection.responseCode
            val stream = if (status in 200..299) connection.inputStream else connection.errorStream
            val bytes = stream?.use { input ->
                val output = ByteArrayOutputStream()
                val buffer = ByteArray(8 * 1024)
                while (true) {
                    val count = input.read(buffer)
                    if (count < 0) break
                    if (output.size() + count > MAX_RESPONSE_BYTES) {
                        throw AccountApiException(502, "Ответ сервера слишком большой.")
                    }
                    output.write(buffer, 0, count)
                }
                output.toByteArray()
            } ?: ByteArray(0)
            val responseText = bytes.toString(StandardCharsets.UTF_8)
            if (status !in 200..299) {
                val message = runCatching { JSONObject(responseText).optString("message") }
                    .getOrNull().orEmpty()
                throw AccountApiException(status, message.ifBlank { "Не удалось связаться с личным кабинетом." })
            }
            if (responseText.isBlank()) return JSONObject()
            return runCatching { JSONObject(responseText) }
                .getOrElse { throw AccountApiException(502, "Сервер вернул некорректный ответ.") }
        } finally {
            connection.disconnect()
        }
    }

    private companion object {
        const val MAX_RESPONSE_BYTES = 64 * 1024
    }
}



internal fun parseAccountLocationCatalog(json: JSONObject): AccountLocationCatalog {
    val source = json.optJSONArray("regions")
        ?: throw AccountApiException(502, "Сервер вернул некорректный список локаций.")
    if (source.length() > 128) throw AccountApiException(502, "Список локаций слишком большой.")
    val locations = (0 until source.length()).map { index ->
        val item = source.optJSONObject(index)
            ?: throw AccountApiException(502, "Сервер вернул некорректную локацию.")
        val id = item.optString("id")
        val name = item.optString("display_name")
        val country = item.optString("country_code")
        val regionStatus = item.optString("status")
        val available = item.optBoolean("available")
        val load = if (item.isNull("load_percent")) null else item.optInt("load_percent", -1)
        if (!Regex("^[a-z0-9][a-z0-9-]{1,63}$").matches(id) ||
            name.isBlank() || name.length > 120 || !Regex("^[A-Z]{2}$").matches(country) ||
            regionStatus !in setOf("online", "offline") ||
            (load != null && load !in 0..100) ||
            (available && regionStatus != "online")) {
            throw AccountApiException(502, "Сервер вернул некорректные данные локации.")
        }
        AccountLocation(
            id = id,
            name = name,
            countryCode = country,
            city = "",
            status = when {
                available -> "available"
                regionStatus == "online" -> "busy"
                else -> "offline"
            },
            loadPercent = load,
            maintenance = false,
        )
    }
    val current = json.optJSONObject("current_region")
    val currentRegionId = current?.optString("region_id")
        ?.takeIf { it.isNotBlank() && it != "null" }
    val heartbeatTtl = json.optInt("heartbeat_ttl_seconds", 120)
    if (heartbeatTtl !in 30..600) {
        throw AccountApiException(502, "Сервер вернул некорректный интервал проверки локаций.")
    }
    return AccountLocationCatalog(locations, currentRegionId, heartbeatTtl)
}

internal fun isValidAccountSpeedLimit(value: Double): Boolean {
    if (!value.isFinite() || value < 0.0 || value > 10_000.0 || (value > 0.0 && value < 0.1)) return false
    val scaled = value * 1000.0
    return kotlin.math.abs(scaled - kotlin.math.round(scaled)) <= 1e-7
}

internal fun parseAccountSummary(json: JSONObject): AccountSummary {
    val speed = if (json.has("max_client_mbps") && !json.isNull("max_client_mbps")) {
        json.optDouble("max_client_mbps").takeIf(::isValidAccountSpeedLimit)
            ?: throw AccountApiException(502, "Сервер вернул некорректное ограничение скорости.")
    } else null
    val days = if (json.has("remaining_days") && !json.isNull("remaining_days")) {
        json.optLong("remaining_days").takeIf { it >= 0 }
    } else null
    return AccountSummary(
        maxClientMbps = speed,
        planName = json.optString("plan_name").takeIf { it.isNotBlank() && it != "null" },
        subscriptionStatus = json.optString("subscription_status").takeIf { it.isNotBlank() && it != "null" },
        remainingDays = days,
    )
}
