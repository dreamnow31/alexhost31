package com.wdtt.plus.account

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyPermanentlyInvalidatedException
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
import java.security.UnrecoverableKeyException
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

internal data class AccountDevice(
    val id: String,
    val displayName: String,
    val platform: String,
    val createdAt: String,
    val lastSeenAt: String?,
    val billingStatus: String,
    val billingPeriodEndsAt: String?,
)

internal data class AccountDevices(
    val devices: List<AccountDevice>,
    val includedDevices: Int,
    val maxDevices: Int,
    val extraDeviceMonthlyKopecks: Long,
)

internal data class AccountPaymentIntent(
    val id: String,
    val label: String,
    val amountKopecks: Long,
    val currency: String,
    val checkoutUrl: String,
    val receiver: String,
    val formType: String,
    val paymentTypes: List<String>,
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

internal data class AccountLocations(
    val locations: List<AccountLocation>,
    val generatedAt: String?,
)

internal data class AccountBillingHistoryItem(
    val id: String,
    val kind: String,
    val status: String,
    val amountKopecks: Long,
    val currency: String,
    val description: String,
    val referenceType: String?,
    val referenceId: String?,
    val provider: String?,
    val createdAt: String,
)

internal data class AccountBillingHistory(
    val items: List<AccountBillingHistoryItem>,
)


internal class AccountApi(baseUrlOverride: String? = null) {
    private val client = OkHttpClient.Builder()
        .connectTimeout(10, TimeUnit.SECONDS)
        .readTimeout(15, TimeUnit.SECONDS)
        .writeTimeout(15, TimeUnit.SECONDS)
        .build()
    private val jsonMediaType = "application/json; charset=utf-8".toMediaType()
    private val baseUrl = (baseUrlOverride ?: BuildConfig.ALEXHOST31_API_BASE_URL).trimEnd('/')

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
        val response = execute(Request.Builder().url("$baseUrl/api/v1/account/plans").get().build())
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
        require(purchaseIdRegex.matches(subscriptionId)) { "Некорректный идентификатор подписки." }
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
            require(isValidPurchaseId(purchaseId)) { "Некорректный идентификатор покупки." }
            parseTariffPurchase(execute(
                Request.Builder().url("$baseUrl/api/v1/account/tariff-purchases/$purchaseId/activate")
                    .header("Authorization", "Bearer $accessToken")
                    .post("{}".toRequestBody(jsonMediaType)).build()
            ))
        }

    suspend fun cancelTariffPurchase(accessToken: String, purchaseId: String): TariffPurchase =
        withContext(Dispatchers.IO) {
            require(isValidPurchaseId(purchaseId)) { "Некорректный идентификатор покупки." }
            parseTariffPurchase(execute(
                Request.Builder().url("$baseUrl/api/v1/account/tariff-purchases/$purchaseId/cancel")
                    .header("Authorization", "Bearer $accessToken")
                    .post("{}".toRequestBody(jsonMediaType)).build()
            ))
        }

    suspend fun devices(accessToken: String): AccountDevices = withContext(Dispatchers.IO) {
        val response = execute(
            Request.Builder().url("$baseUrl/api/v1/account/devices")
                .header("Authorization", "Bearer $accessToken").get().build()
        )
        parseAccountDevices(response)
    }

    /**
     * Loads the account-scoped, public location catalog. This is informational only:
     * it does not allocate a server or replace the active VPN profile.
     */
    suspend fun locations(accessToken: String): AccountLocations = withContext(Dispatchers.IO) {
        val response = execute(
            Request.Builder().url("$baseUrl/api/v1/account/locations")
                .header("Authorization", "Bearer $accessToken").get().build()
        )
        val items = response.optJSONArray("locations")
        val locations = buildList {
            if (items != null) {
                for (index in 0 until items.length()) {
                    val item = items.optJSONObject(index) ?: continue
                    val id = item.optString("id").takeIf { it.isNotBlank() } ?: continue
                    val name = item.optString("name").takeIf { it.isNotBlank() } ?: continue
                    val status = item.optString("status")
                    if (status !in setOf("available", "busy", "maintenance", "offline")) continue
                    val rawLoad = if (item.isNull("load_percent")) null else item.optInt("load_percent", -1)
                    add(
                        AccountLocation(
                            id = id,
                            name = name,
                            countryCode = item.optString("country_code"),
                            city = item.optString("city"),
                            status = status,
                            loadPercent = rawLoad?.takeIf { it in 0..100 },
                            maintenance = item.optBoolean("maintenance"),
                        )
                    )
                }
            }
        }
        AccountLocations(
            locations = locations,
            generatedAt = response.optString("generated_at").takeIf { it.isNotBlank() },
        )
    }

    suspend fun billingHistory(accessToken: String): AccountBillingHistory = withContext(Dispatchers.IO) {
        val response = execute(
            Request.Builder().url("$baseUrl/api/v1/account/billing-history")
                .header("Authorization", "Bearer $accessToken").get().build()
        )
        parseAccountBillingHistory(response)
    }

    suspend fun registerDevice(
        accessToken: String,
        deviceKey: String,
        displayName: String,
        platform: String = "android",
    ): AccountDevice = withContext(Dispatchers.IO) {
        require(deviceKey.length in 16..128) { "Некорректный ключ устройства." }
        require(displayName.isNotBlank() && displayName.length <= 64) { "Укажите название устройства." }
        require(platform in setOf("android", "windows", "ios", "other")) { "Неподдерживаемая платформа." }
        val payload = JSONObject().put("device_key", deviceKey)
            .put("display_name", displayName).put("platform", platform)
        val response = execute(
            Request.Builder().url("$baseUrl/api/v1/account/devices")
                .header("Authorization", "Bearer $accessToken")
                .post(payload.toString().toRequestBody(jsonMediaType)).build()
        )
        parseAccountDevice(response)
    }

    suspend fun revokeDevice(accessToken: String, deviceId: String) = withContext(Dispatchers.IO) {
        require(purchaseIdRegex.matches(deviceId)) { "Некорректный идентификатор устройства." }
        execute(
            Request.Builder().url("$baseUrl/api/v1/account/devices/$deviceId")
                .header("Authorization", "Bearer $accessToken").delete().build()
        )
        Unit
    }

    suspend fun createYooMoneyPayment(
        accessToken: String,
        amountKopecks: Long,
        idempotencyKey: String,
    ): AccountPaymentIntent = withContext(Dispatchers.IO) {
        require(amountKopecks in 100..100_000_000) { "Сумма пополнения должна быть от 1 до 1 000 000 ₽." }
        require(idempotencyKey.length in 8..128) { "Некорректный ключ платежа." }
        val payload = JSONObject().put("amount_kopecks", amountKopecks)
            .put("idempotency_key", idempotencyKey)
        parseAccountPaymentIntent(execute(
            Request.Builder().url("$baseUrl/api/v1/payments/yoomoney")
                .header("Authorization", "Bearer $accessToken")
                .post(payload.toString().toRequestBody(jsonMediaType)).build()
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
                val errorCode = (payload?.opt("code") as? String)?.takeIf { it.isNotBlank() }
                val message = when (response.code) {
                    401 -> "Неверный логин или пароль либо истекла сессия."
                    402 -> "Для выполнения операции недостаточно средств. Пополните баланс или проверьте стоимость услуги."
                    403 -> "Операция запрещена для этого аккаунта."
                    404, 502, 503 -> "Личный кабинет AlexHost31 пока недоступен."
                    409 -> "Данные аккаунта изменились. Обновите кабинет и повторите попытку."
                    429 -> "Слишком много запросов. Повторите попытку немного позже."
                    else -> serverMessage.takeIf { it.isNotBlank() }
                        ?: "Ошибка сервера (${response.code})."
                }
                throw AccountApiException(message, response.code, errorCode)
            }
                // Successful commands such as DELETE may legitimately return HTTP 204 with no body.
                return payload ?: JSONObject()
            }
        } catch (error: AccountApiException) {
            throw error
        } catch (error: IOException) {
            throw AccountApiException("Не удалось связаться с сервером AlexHost31. Проверьте подключение и доступность API.")
        }
    }

    companion object {
        private val purchaseIdRegex = Regex("[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}")

        internal fun isValidPurchaseId(value: String): Boolean = purchaseIdRegex.matches(value)

        internal fun withCancelledPurchase(
            current: AccountTariffs,
            cancelled: TariffPurchase,
        ): AccountTariffs = current.copy(
            pendingActivation = current.pendingActivation.filterNot { it.id == cancelled.id },
            purchaseHistory = current.purchaseHistory
                .filterNot { it.id == cancelled.id } + cancelled,
        )


        internal fun parseAccountDevices(json: JSONObject): AccountDevices = AccountDevices(
            devices = buildList {
                val items = json.optJSONArray("devices") ?: return@buildList
                for (index in 0 until items.length()) {
                    val item = items.optJSONObject(index) ?: continue
                    add(parseAccountDevice(item))
                }
            },
            includedDevices = json.optInt("included_devices", 5),
            maxDevices = json.optInt("max_devices", 50),
            extraDeviceMonthlyKopecks = json.optLong("extra_device_monthly_kopecks", 2000),
        )

        internal fun parseAccountBillingHistory(json: JSONObject): AccountBillingHistory =
            AccountBillingHistory(
                items = buildList {
                    val items = json.optJSONArray("items") ?: return@buildList
                    for (index in 0 until items.length()) {
                        val item = items.optJSONObject(index) ?: continue
                        val id = item.optString("id").takeIf { it.isNotBlank() } ?: continue
                        val kind = item.optString("kind").takeIf { it.isNotBlank() } ?: continue
                        add(
                            AccountBillingHistoryItem(
                                id = id,
                                kind = kind,
                                status = item.optString("status"),
                                amountKopecks = item.optLong("amount_kopecks"),
                                currency = item.optString("currency", "RUB"),
                                description = item.optString("description"),
                                referenceType = item.optString("reference_type").takeIf { it.isNotBlank() && it != "null" },
                                referenceId = item.optString("reference_id").takeIf { it.isNotBlank() && it != "null" },
                                provider = item.optString("provider").takeIf { it.isNotBlank() && it != "null" },
                                createdAt = item.optString("created_at"),
                            )
                        )
                    }
                }
            )

        internal fun parseAccountDevice(json: JSONObject): AccountDevice = AccountDevice(
            id = json.optString("id"),
            displayName = json.optString("display_name"),
            platform = json.optString("platform"),
            createdAt = json.optString("created_at"),
            lastSeenAt = json.optString("last_seen_at").takeIf { it.isNotBlank() && it != "null" },
            billingStatus = json.optString("billing_status"),
            billingPeriodEndsAt = json.optString("billing_period_ends_at").takeIf { it.isNotBlank() && it != "null" },
        )

        internal fun parseAccountPaymentIntent(json: JSONObject): AccountPaymentIntent = AccountPaymentIntent(
            id = json.optString("id"),
            label = json.optString("label"),
            amountKopecks = json.optLong("amount_kopecks"),
            currency = json.optString("currency"),
            checkoutUrl = json.optString("checkout_url"),
            receiver = json.optString("receiver"),
            formType = json.optString("form_type"),
            paymentTypes = buildList {
                val items = json.optJSONArray("payment_types") ?: return@buildList
                for (index in 0 until items.length()) add(items.optString(index))
            },
        )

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

internal class AccountApiException(
    message: String,
    val httpStatusCode: Int? = null,
    val errorCode: String? = null,
) : IOException(message)

internal class AccountSessionStore(context: Context) {
    private val preferences = context.applicationContext
        .getSharedPreferences("alexhost31_account_session", Context.MODE_PRIVATE)

    fun readAccessToken(): String? = readEncrypted(TOKEN_KEY) {
        it.isNotBlank() && it.none { character ->
            Character.isISOControl(character) || Character.isWhitespace(character)
        }
    }

    fun writeAccessToken(token: String) {
        require(token.isNotBlank())
        require(token.none { character ->
            Character.isISOControl(character) || Character.isWhitespace(character)
        })
        val tokenBytes = token.toByteArray(Charsets.UTF_8)
        try {
            require(tokenBytes.size in 1..MAX_TOKEN_BYTES)
        } finally {
            tokenBytes.fill(0)
        }
        writeEncrypted(TOKEN_KEY, token)
    }

    fun readDeviceId(): String? = readEncrypted(DEVICE_ID_KEY, DEVICE_ID_PATTERN::matches)

    fun writeDeviceId(deviceId: String) {
        require(DEVICE_ID_PATTERN.matches(deviceId))
        writeEncrypted(DEVICE_ID_KEY, deviceId)
    }

    fun clearDeviceId() {
        check(preferences.edit().remove(DEVICE_ID_KEY).commit()) {
            "Не удалось сохранить состояние отключённого устройства."
        }
    }

    fun clear() {
        check(preferences.edit().remove(TOKEN_KEY).remove(DEVICE_ID_KEY).commit()) {
            "Не удалось очистить сохранённую сессию аккаунта."
        }
    }

    private fun readEncrypted(key: String, isValid: (String) -> Boolean): String? {
        val encoded = preferences.getString(key, null) ?: return null
        var stored: ByteArray? = null
        var iv: ByteArray? = null
        var encrypted: ByteArray? = null
        var plaintext: ByteArray? = null
        try {
            require(encoded.length <= MAX_ENCODED_SESSION_BYTES)
            stored = Base64.decode(encoded, Base64.NO_WRAP)
            require(stored.size > IV_LENGTH)
            iv = stored.copyOfRange(0, IV_LENGTH)
            encrypted = stored.copyOfRange(IV_LENGTH, stored.size)
            val cipher = Cipher.getInstance(TRANSFORMATION)
            cipher.init(Cipher.DECRYPT_MODE, secretKey(), GCMParameterSpec(TAG_BITS, iv))
            plaintext = cipher.doFinal(encrypted)
            if (key == TOKEN_KEY) require(plaintext.size in 1..MAX_TOKEN_BYTES)
            val value = Charsets.UTF_8.newDecoder()
                .onMalformedInput(java.nio.charset.CodingErrorAction.REPORT)
                .onUnmappableCharacter(java.nio.charset.CodingErrorAction.REPORT)
                .decode(java.nio.ByteBuffer.wrap(plaintext))
                .toString()
            require(value.isNotBlank() && isValid(value))
            return value
        } catch (error: Exception) {
            resetAfterReadFailure(error)
            return null
        } finally {
            stored?.fill(0)
            iv?.fill(0)
            encrypted?.fill(0)
            plaintext?.fill(0)
        }
    }

    private fun hasInvalidatedKeyCause(error: Throwable): Boolean {
        var cause: Throwable? = error
        val visited = mutableSetOf<Throwable>()
        while (cause != null && visited.add(cause)) {
            if (cause is KeyPermanentlyInvalidatedException || cause is UnrecoverableKeyException) {
                return true
            }
            cause = cause.cause
        }
        return false
    }

    internal fun resetAfterReadFailure(error: Throwable) {
        try {
            if (hasInvalidatedKeyCause(error)) {
                KeyStore.getInstance(ANDROID_KEY_STORE).apply { load(null) }.deleteEntry(KEY_ALIAS)
            }
        } finally {
            // Remove the token and device binding even if key deletion fails.
            clear()
        }
    }

    private fun writeEncrypted(key: String, value: String) {
        try {
            writeEncryptedOnce(key, value)
        } catch (error: Exception) {
            if (!hasInvalidatedKeyCause(error)) throw error
            // A fresh login can be the first operation after the key is invalidated,
            // so recover here too instead of requiring a successful read first.
            resetAfterReadFailure(error)
            writeEncryptedOnce(key, value)
        }
    }

    private fun writeEncryptedOnce(key: String, value: String) {
        val plaintext = value.toByteArray(Charsets.UTF_8)
        var encrypted: ByteArray? = null
        var iv: ByteArray? = null
        var stored: ByteArray? = null
        try {
            val cipher = Cipher.getInstance(TRANSFORMATION)
            cipher.init(Cipher.ENCRYPT_MODE, secretKey())
            encrypted = cipher.doFinal(plaintext)
            iv = cipher.iv
            stored = ByteArray(iv.size + encrypted.size).also {
                System.arraycopy(iv, 0, it, 0, iv.size)
                System.arraycopy(encrypted, 0, it, iv.size, encrypted.size)
            }
            check(
                preferences.edit().putString(
                    key,
                    Base64.encodeToString(stored, Base64.NO_WRAP)
                ).commit()
            ) {
                "Не удалось надёжно сохранить сессию аккаунта."
            }
        } finally {
            plaintext.fill(0)
            encrypted?.fill(0)
            iv?.fill(0)
            stored?.fill(0)
        }
    }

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
        const val DEVICE_ID_KEY = "encrypted_registered_device_id"
        const val KEY_ALIAS = "alexhost31.account.session.v1"
        const val ANDROID_KEY_STORE = "AndroidKeyStore"
        const val TRANSFORMATION = "AES/GCM/NoPadding"
        const val IV_LENGTH = 12
        const val TAG_BITS = 128
        const val MAX_TOKEN_BYTES = 8_192
        const val MAX_ENCODED_SESSION_BYTES = 16_384
        val DEVICE_ID_PATTERN = Regex("[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}")
    }
}
