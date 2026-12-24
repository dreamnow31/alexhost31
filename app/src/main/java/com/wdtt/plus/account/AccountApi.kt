package com.wdtt.plus.account

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import com.wdtt.plus.BuildConfig
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONObject
import java.io.IOException
import java.security.KeyStore
import java.util.concurrent.TimeUnit
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

internal data class AccountPlan(
    val id: String,
    val name: String,
    val category: String,
    val billingInterval: String,
    val monthlyPriceKopecks: Long,
    val priceOnRequest: Boolean,
    val includedDevices: Int,
    val maxDevices: Int,
    val extraDeviceMonthlyKopecks: Long,
    val maxMembers: Int,
    val version: Int,
)

internal data class AccountSummary(
    val balanceRub: Double?,
    val subscriptionStatus: String?,
    val remainingDays: Long?,
    val trafficUsedBytes: Long?,
    val trafficQuotaBytes: Long?,
    val pingMs: Long?,
    val deviceCount: Int?,
    val planName: String?,
)

internal data class AccountSubscription(
    val id: String,
    val planId: String,
    val planName: String,
    val status: String,
    val startsAt: String,
    val endsAt: String?,
    val autoRenew: Boolean,
    val priceKopecks: Long,
)

internal data class TariffPurchase(
    val id: String,
    val planId: String,
    val planName: String,
    val status: String,
    val priceKopecks: Long,
    val purchasedAt: String,
    val activatedAt: String?,
    val subscriptionId: String?,
)

internal data class AccountTariffs(
    val subscriptions: List<AccountSubscription>,
    val pendingActivation: List<TariffPurchase>,
    val purchaseHistory: List<TariffPurchase>,
)

internal class AccountApi {
    private val client = OkHttpClient.Builder()
        .connectTimeout(10, TimeUnit.SECONDS)
        .readTimeout(15, TimeUnit.SECONDS)
        .writeTimeout(15, TimeUnit.SECONDS)
        .build()
    private val jsonMediaType = "application/json; charset=utf-8".toMediaType()
    private val baseUrl = BuildConfig.ALEXHOST31_API_BASE_URL.trimEnd('/')

    suspend fun login(username: String, password: String): String = withContext(Dispatchers.IO) {
        val payload = JSONObject().put("username", username.trim()).put("password", password)
        val response = execute(
            Request.Builder().url("$baseUrl/api/v1/auth/login")
                .post(payload.toString().toRequestBody(jsonMediaType)).build()
        )
        response.optString("access_token").trim().ifEmpty {
            throw AccountApiException("Сервер не вернул токен доступа.")
        }
    }

    suspend fun summary(accessToken: String): AccountSummary = withContext(Dispatchers.IO) {
        val response = execute(
            Request.Builder().url("$baseUrl/api/v1/account/summary")
                .header("Authorization", "Bearer $accessToken").get().build()
        )
        parseAccountSummary(response)
    }

    suspend fun catalog(): List<AccountPlan> = withContext(Dispatchers.IO) {
        val response = execute(Request.Builder().url("$baseUrl/api/v1/plans").get().build())
        val items = response.optJSONArray("plans") ?: return@withContext emptyList()
        buildList {
            for (index in 0 until items.length()) {
                val item = items.optJSONObject(index) ?: continue
                val id = item.optString("id").takeIf { it.isNotBlank() } ?: continue
                val name = item.optString("name").takeIf { it.isNotBlank() } ?: continue
                add(AccountPlan(id, name, item.optString("category", "personal"),
                    item.optString("billing_interval", "month"), item.optLong("monthly_price_kopecks"),
                    item.optBoolean("price_on_request"), item.optInt("included_devices"),
                    item.optInt("max_devices"), item.optLong("extra_device_monthly_kopecks"),
                    item.optInt("max_members", 1), item.optInt("version", 1)))
            }
        }
    }

    suspend fun tariffs(accessToken: String): AccountTariffs = withContext(Dispatchers.IO) {
        val response = execute(
            Request.Builder().url("$baseUrl/api/v1/account/subscriptions")
                .header("Authorization", "Bearer $accessToken").get().build()
        )
        parseAccountTariffs(response)
    }

    suspend fun setSubscriptionAutoRenew(
        accessToken: String,
        subscriptionId: String,
        enabled: Boolean,
    ) = withContext(Dispatchers.IO) {
        require(subscriptionId.matches(Regex("[0-9a-fA-F-]{36}"))) { "Некорректный идентификатор подписки." }
        val payload = JSONObject().put("enabled", enabled)
        execute(
            Request.Builder().url("$baseUrl/api/v1/account/subscriptions/$subscriptionId/auto-renew")
                .header("Authorization", "Bearer $accessToken")
                .patch(payload.toString().toRequestBody(jsonMediaType)).build()
        )
        Unit
    }

    suspend fun purchaseTariff(
        accessToken: String,
        planId: String,
        idempotencyKey: String,
        activateNow: Boolean,
    ): TariffPurchase = withContext(Dispatchers.IO) {
        val payload = JSONObject().put("plan_id", planId)
            .put("idempotency_key", idempotencyKey)
            .put("activate_now", activateNow)
        parseTariffPurchase(execute(
            Request.Builder().url("$baseUrl/api/v1/account/tariff-purchases")
                .header("Authorization", "Bearer $accessToken")
                .post(payload.toString().toRequestBody(jsonMediaType)).build()
        ))
    }

    suspend fun activateTariffPurchase(accessToken: String, purchaseId: String): TariffPurchase =
        withContext(Dispatchers.IO) {
            require(purchaseId.matches(Regex("[0-9a-fA-F-]{36}"))) { "Некорректный идентификатор покупки." }
            parseTariffPurchase(execute(
                Request.Builder().url("$baseUrl/api/v1/account/tariff-purchases/$purchaseId/activate")
                    .header("Authorization", "Bearer $accessToken")
                    .post("{}".toRequestBody(jsonMediaType)).build()
            ))
        }

    suspend fun logout(accessToken: String) = withContext(Dispatchers.IO) {
        execute(
            Request.Builder().url("$baseUrl/api/v1/auth/logout")
                .header("Authorization", "Bearer $accessToken")
                .post("{}".toRequestBody(jsonMediaType)).build()
        )
        Unit
    }

    private fun execute(request: Request): JSONObject {
        try {
            client.newCall(request).execute().use { response ->
            val raw = response.body?.string().orEmpty()
            val payload = runCatching { JSONObject(raw) }.getOrNull()
            if (!response.isSuccessful) {
                val serverMessage = payload?.optString("message").orEmpty()
                val message = when (response.code) {
                    401 -> "Неверный логин или пароль либо истекла сессия."
                    404, 502, 503 -> "Личный кабинет AlexHost31 пока недоступен."
                    else -> serverMessage.takeIf { it.isNotBlank() }
                        ?: "Ошибка сервера (${response.code})."
                }
                throw AccountApiException(message)
            }
                return payload ?: throw AccountApiException("Сервер вернул некорректный ответ.")
            }
        } catch (error: AccountApiException) {
            throw error
        } catch (error: IOException) {
            throw AccountApiException("Не удалось связаться с сервером AlexHost31. Проверьте подключение и доступность API.")
        }
    }

    companion object {
        internal fun parseAccountTariffs(json: JSONObject): AccountTariffs {
            val subscriptions = buildList {
                val items = json.optJSONArray("subscriptions") ?: return@buildList
                for (index in 0 until items.length()) {
                    val item = items.optJSONObject(index) ?: continue
                    add(AccountSubscription(
                        id = item.optString("id"),
                        planId = item.optString("plan_id"),
                        planName = item.optString("plan_name"),
                        status = item.optString("status"),
                        startsAt = item.optString("starts_at"),
                        endsAt = item.optString("ends_at").takeIf { it.isNotBlank() && it != "null" },
                        autoRenew = item.optBoolean("auto_renew"),
                        priceKopecks = item.optLong("price_kopecks"),
                    ))
                }
            }
            val pending = buildList {
                val items = json.optJSONArray("pending_activation") ?: return@buildList
                for (index in 0 until items.length()) {
                    val item = items.optJSONObject(index) ?: continue
                    add(parseTariffPurchase(item))
                }
            }
            val history = buildList {
                val items = json.optJSONArray("purchase_history") ?: return@buildList
                for (index in 0 until items.length()) {
                    val item = items.optJSONObject(index) ?: continue
                    add(parseTariffPurchase(item))
                }
            }
            return AccountTariffs(subscriptions, pending, history)
        }

        internal fun parseTariffPurchase(json: JSONObject): TariffPurchase = TariffPurchase(
            id = json.optString("id"),
            planId = json.optString("plan_id"),
            planName = json.optString("plan_name"),
            status = json.optString("status"),
            priceKopecks = json.optLong("price_kopecks"),
            purchasedAt = json.optString("purchased_at"),
            activatedAt = json.optString("activated_at").takeIf { it.isNotBlank() && it != "null" },
            subscriptionId = json.optString("subscription_id").takeIf { it.isNotBlank() && it != "null" },
        )

        internal fun parseAccountSummary(json: JSONObject): AccountSummary = AccountSummary(
            balanceRub = json.optionalDouble("balance_rub"),
            subscriptionStatus = json.optString("subscription_status").takeIf { it.isNotBlank() },
            remainingDays = json.optionalLong("remaining_days"),
            trafficUsedBytes = json.optionalLong("traffic_used_bytes"),
            trafficQuotaBytes = json.optionalLong("traffic_quota_bytes"),
            pingMs = json.optionalLong("ping_ms"),
            deviceCount = json.optionalInt("device_count"),
            planName = json.optString("plan_name").takeIf { it.isNotBlank() },
        )

        private fun JSONObject.optionalLong(name: String): Long? =
            if (!has(name) || isNull(name)) null else optLong(name)
        private fun JSONObject.optionalInt(name: String): Int? =
            if (!has(name) || isNull(name)) null else optInt(name)
        private fun JSONObject.optionalDouble(name: String): Double? =
            if (!has(name) || isNull(name)) null else optDouble(name).takeIf { it.isFinite() }
    }
}

internal class AccountApiException(message: String) : IOException(message)

internal class AccountSessionStore(context: Context) {
    private val preferences = context.applicationContext
        .getSharedPreferences("alexhost31_account_session", Context.MODE_PRIVATE)

    fun readAccessToken(): String? = runCatching {
        val encoded = preferences.getString(TOKEN_KEY, null) ?: return null
        val bytes = Base64.decode(encoded, Base64.NO_WRAP)
        require(bytes.size > IV_LENGTH)
        val iv = bytes.copyOfRange(0, IV_LENGTH)
        val encrypted = bytes.copyOfRange(IV_LENGTH, bytes.size)
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.DECRYPT_MODE, secretKey(), GCMParameterSpec(TAG_BITS, iv))
        cipher.doFinal(encrypted).toString(Charsets.UTF_8).takeIf { it.isNotBlank() }
    }.getOrElse {
        clear()
        null
    }

    fun writeAccessToken(token: String) {
        require(token.isNotBlank())
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, secretKey())
        val encrypted = cipher.doFinal(token.toByteArray(Charsets.UTF_8))
        preferences.edit().putString(
            TOKEN_KEY,
            Base64.encodeToString(cipher.iv + encrypted, Base64.NO_WRAP)
        ).apply()
    }

    fun clear() { preferences.edit().remove(TOKEN_KEY).apply() }

    private fun secretKey(): SecretKey {
        val keyStore = KeyStore.getInstance(ANDROID_KEY_STORE).apply { load(null) }
        (keyStore.getKey(KEY_ALIAS, null) as? SecretKey)?.let { return it }
        val generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, ANDROID_KEY_STORE)
        generator.init(
            KeyGenParameterSpec.Builder(
                KEY_ALIAS,
                KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT
            ).setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setRandomizedEncryptionRequired(true).build()
        )
        return generator.generateKey()
    }

    private companion object {
        const val TOKEN_KEY = "encrypted_access_token"
        const val KEY_ALIAS = "alexhost31.account.session.v1"
        const val ANDROID_KEY_STORE = "AndroidKeyStore"
        const val TRANSFORMATION = "AES/GCM/NoPadding"
        const val IV_LENGTH = 12
        const val TAG_BITS = 128
    }
}
