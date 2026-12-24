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
