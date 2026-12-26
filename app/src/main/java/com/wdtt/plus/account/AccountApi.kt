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
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.InputStream
import java.nio.ByteBuffer
import java.nio.charset.CharacterCodingException
import java.nio.charset.CodingErrorAction
import java.nio.charset.StandardCharsets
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


private const val MAX_ACCOUNT_API_RESPONSE_BYTES = 4 * 1024 * 1024

private class WipingAccountApiBuffer : ByteArrayOutputStream() {
    fun wipe() {
        buf.fill(0)
        reset()
    }
}

internal fun readBoundedAccountApiResponse(input: InputStream): String {
    val output = WipingAccountApiBuffer()
    val buffer = ByteArray(8192)
    try {
        var total = 0
        while (true) {
            val count = input.read(buffer)
            if (count < 0) break
            if (count == 0) {
                // Some non-conforming response streams can report zero without EOF.
                // Force progress with a single-byte read rather than spinning forever.
                val singleByte = input.read()
                if (singleByte < 0) break
                total++
                if (total > MAX_ACCOUNT_API_RESPONSE_BYTES) {
                    throw IOException("Ответ личного кабинета слишком большой.")
                }
                output.write(singleByte)
                continue
            }
            total += count
            if (total > MAX_ACCOUNT_API_RESPONSE_BYTES) {
                throw IOException("Ответ личного кабинета слишком большой.")
            }
            output.write(buffer, 0, count)
        }
        if (total == 0) return ""
        val bytes = output.toByteArray()
        try {
            return try {
                Charsets.UTF_8.newDecoder()
                    .onMalformedInput(CodingErrorAction.REPORT)
                    .onUnmappableCharacter(CodingErrorAction.REPORT)
                    .decode(ByteBuffer.wrap(bytes))
                    .toString()
            } catch (failure: Exception) {
                throw IOException("Ответ личного кабинета содержит некорректный UTF-8.", failure)
            }
        } finally {
            bytes.fill(0)
        }
    } finally {
        buffer.fill(0)
        output.wipe()
    }
}

internal class AccountApi(baseUrlOverride: String? = null) {
    private val client = OkHttpClient.Builder()
        .connectTimeout(10, TimeUnit.SECONDS)
        .readTimeout(15, TimeUnit.SECONDS)
        .writeTimeout(15, TimeUnit.SECONDS)
        // Account credentials must never be forwarded through an HTTP redirect.
        .followRedirects(false)
        .followSslRedirects(false)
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
        parseAccountPlanCatalog(response)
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
        require(subscriptionId.matches(Regex("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$"))) { "Некорректный идентификатор подписки." }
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
        parseAccountLocations(response)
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
        require(deviceId.matches(Regex("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$"))) { "Некорректный идентификатор устройства." }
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
            val raw = response.body?.byteStream()?.use(::readBoundedAccountApiResponse).orEmpty()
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


        internal fun parseAccountLocations(json: JSONObject): AccountLocations {
            val items = json.opt("locations") as? org.json.JSONArray
                ?: throw IOException("Ответ локаций не содержит корректный список.")
            if (items.length() > 500) throw IOException("Сервер вернул слишком много локаций.")
            val locations = buildList {
                for (index in 0 until items.length()) {
                    val item = items.optJSONObject(index) ?: continue
                    val id = (item.opt("id") as? String)
                        ?.takeIf { it.isNotBlank() && it.length <= 128 && it.matches(Regex("[A-Za-z0-9._-]{1,128}")) } ?: continue
                    val name = (item.opt("name") as? String)
                        ?.takeIf { it.isNotBlank() && it.length <= 120 } ?: continue
                    val status = item.opt("status") as? String ?: continue
                    if (status !in setOf("available", "busy", "maintenance", "offline")) continue
                    val loadPercent = when (val value = item.opt("load_percent")) {
                        is Int -> value.takeIf { it in 0..100 }
                        is Long -> value.takeIf { it in 0L..100L }?.toInt()
                        else -> null
                    }
                    val countryCode = (item.opt("country_code") as? String)
                        ?.takeIf { it.length <= 3 }.orEmpty()
                    val city = (item.opt("city") as? String)
                        ?.takeIf { it.length <= 120 }.orEmpty()
                    add(
                        AccountLocation(
                            id = id,
                            name = name,
                            countryCode = countryCode,
                            city = city,
                            status = status,
                            loadPercent = loadPercent,
                            maintenance = item.opt("maintenance") as? Boolean ?: false,
                        )
                    )
                }
            }
            val generatedAt = (json.opt("generated_at") as? String)
                ?.takeIf { it.isNotBlank() && it.length <= 64 }
            return AccountLocations(locations = locations, generatedAt = generatedAt)
        }

        internal fun parseAccountPlanCatalog(json: JSONObject): List<AccountPlan> {
            val items = json.opt("plans") as? org.json.JSONArray
                ?: throw IOException("Ответ тарифов не содержит корректный список.")
            if (items.length() > 500) throw IOException("Сервер вернул слишком много тарифов.")
            return buildList {
                for (index in 0 until items.length()) {
                    val item = items.optJSONObject(index) ?: continue
                    val id = (item.opt("id") as? String)
                        ?.takeIf { it.isNotBlank() && it.length <= 128 &&
                            it.matches(Regex("[A-Za-z0-9._-]{1,128}")) }
                        ?: continue
                    val monthlyPrice = item.accountRequiredLong("monthly_price_kopecks")
                    val includedDevices = item.accountRequiredInt("included_devices")
                    val maxDevices = item.accountRequiredInt("max_devices")
                    val extraDevicePrice = item.accountRequiredLong("extra_device_monthly_kopecks")
                    val maxMembers = item.accountRequiredInt("max_members")
                    val version = item.accountRequiredInt("version")
                    if (monthlyPrice < 0L || extraDevicePrice < 0L ||
                        includedDevices !in 0..100 || maxDevices !in 1..100 ||
                        includedDevices > maxDevices || maxMembers !in 1..100 || version < 1
                    ) {
                        throw IOException("Сервер вернул некорректные ограничения или стоимость тарифа.")
                    }
                    add(
                        AccountPlan(
                            id = id,
                            name = item.accountRequiredString("name", 120),
                            category = item.accountRequiredString("category", 32),
                            billingInterval = item.accountRequiredString("billing_interval", 32),
                            monthlyPriceKopecks = monthlyPrice,
                            priceOnRequest = item.accountOptionalBoolean("price_on_request") ?: false,
                            includedDevices = includedDevices,
                            maxDevices = maxDevices,
                            extraDeviceMonthlyKopecks = extraDevicePrice,
                            maxMembers = maxMembers,
                            version = version,
                        )
                    )
                }
            }
        }

        internal fun parseAccountDevices(json: JSONObject): AccountDevices {
            val items = json.opt("devices") as? org.json.JSONArray
                ?: throw IOException("Ответ устройств не содержит корректный список.")
            if (items.length() > 500) throw IOException("Сервер вернул слишком много устройств.")
            val includedDevices = json.accountRequiredInt("included_devices")
            val maxDevices = json.accountRequiredInt("max_devices")
            val extraDeviceMonthlyKopecks = json.accountRequiredLong("extra_device_monthly_kopecks")
            if (includedDevices !in 0..100 || maxDevices !in 1..100 ||
                includedDevices > maxDevices || extraDeviceMonthlyKopecks < 0L
            ) {
                throw IOException("Сервер вернул некорректные лимиты устройств.")
            }
            val devices = buildList {
                for (index in 0 until items.length()) {
                    val item = items.optJSONObject(index)
                        ?: throw IOException("Сервер вернул некорректное устройство.")
                    add(parseAccountDevice(item))
                }
            }
            return AccountDevices(devices, includedDevices, maxDevices, extraDeviceMonthlyKopecks)
        }

        internal fun parseAccountBillingHistory(json: JSONObject): AccountBillingHistory {
            val items = json.opt("items") as? org.json.JSONArray
                ?: throw IOException("Ответ истории операций не содержит корректный список.")
            if (items.length() > 2_000) throw IOException("Сервер вернул слишком много операций.")
            val history = buildList {
                for (index in 0 until items.length()) {
                    val item = items.optJSONObject(index) ?: continue
                    val id = (item.opt("id") as? String)
                        ?.takeIf { it.isNotBlank() && it.length <= 128 } ?: continue
                    val kind = (item.opt("kind") as? String)
                        ?.takeIf { it.isNotBlank() && it.length <= 32 } ?: continue
                    val amount = when (val value = item.opt("amount_kopecks")) {
                        is Int -> value.toLong()
                        is Long -> value
                        else -> continue
                    }
                    val status = (item.opt("status") as? String)
                        ?.takeIf { it.length <= 32 }.orEmpty()
                    val currency = (item.opt("currency") as? String)
                        ?.takeIf { it.length == 3 } ?: "RUB"
                    val description = (item.opt("description") as? String)
                        ?.takeIf { it.length <= 256 }.orEmpty()
                    val createdAt = (item.opt("created_at") as? String)
                        ?.takeIf { it.length <= 64 }.orEmpty()
                    add(
                        AccountBillingHistoryItem(
                            id = id,
                            kind = kind,
                            status = status,
                            amountKopecks = amount,
                            currency = currency,
                            description = description,
                            referenceType = (item.opt("reference_type") as? String)
                                ?.takeIf { it.isNotBlank() && it.length <= 64 },
                            referenceId = (item.opt("reference_id") as? String)
                                ?.takeIf { it.isNotBlank() && it.length <= 128 },
                            provider = (item.opt("provider") as? String)
                                ?.takeIf { it.isNotBlank() && it.length <= 64 },
                            createdAt = createdAt,
                        )
                    )
                }
            }
            return AccountBillingHistory(items = history)
        }

        internal fun parseAccountDevice(json: JSONObject): AccountDevice {
            val id = json.accountRequiredString("id", 36)
            if (!id.matches(Regex("[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}"))) {
                throw IOException("Сервер вернул некорректный идентификатор устройства.")
            }
            val platform = json.accountRequiredString("platform", 16)
            return AccountDevice(
                id = id,
                displayName = json.accountRequiredString("display_name", 64),
                platform = platform,
                createdAt = json.accountRequiredString("created_at", 64),
                lastSeenAt = json.accountOptionalString("last_seen_at", 64).takeIf { it.isNotBlank() },
                billingStatus = json.accountRequiredString("billing_status", 32),
                billingPeriodEndsAt = json.accountOptionalString("billing_period_ends_at", 64).takeIf { it.isNotBlank() },
            )
        }

        internal fun parseAccountPaymentIntent(json: JSONObject): AccountPaymentIntent {
            val amount = json.accountRequiredLong("amount_kopecks")
            val currency = json.accountRequiredString("currency", 3)
            val paymentItems = json.opt("payment_types") as? org.json.JSONArray
                ?: throw IOException("Сервер не вернул способы оплаты.")
            if (amount <= 0L || currency != "RUB" ||
                paymentItems.length() !in 1..10
            ) {
                throw IOException("Сервер вернул некорректные параметры платежа.")
            }
            val paymentTypes = buildList {
                for (index in 0 until paymentItems.length()) {
                    val type = paymentItems.opt(index) as? String
                        ?: throw IOException("Сервер вернул некорректный способ оплаты.")
                    if (!type.matches(Regex("[A-Z0-9]{1,8}"))) {
                        throw IOException("Сервер вернул некорректный способ оплаты.")
                    }
                    add(type)
                }
            }
            return AccountPaymentIntent(
                id = json.accountRequiredString("id", 128),
                label = json.accountRequiredString("label", 256),
                amountKopecks = amount,
                currency = currency,
                checkoutUrl = json.accountRequiredString("checkout_url", 2048),
                receiver = json.accountRequiredString("receiver", 128),
                formType = json.accountRequiredString("form_type", 32),
                paymentTypes = paymentTypes,
            )
        }

        internal fun parseAccountTariffs(json: JSONObject): AccountTariffs {
            val subscriptionsJson = json.opt("subscriptions") as? org.json.JSONArray
                ?: throw IOException("Ответ подписок не содержит корректный список.")
            val pendingJson = json.opt("pending_activation") as? org.json.JSONArray
                ?: throw IOException("Ответ покупок не содержит корректный список.")
            val historyJson = json.opt("purchase_history") as? org.json.JSONArray
                ?: throw IOException("Ответ истории покупок не содержит корректный список.")
            if (subscriptionsJson.length() > 500 || pendingJson.length() > 500 || historyJson.length() > 2_000) {
                throw IOException("Сервер вернул слишком много записей аккаунта.")
            }
            val subscriptions = buildList {
                for (index in 0 until subscriptionsJson.length()) {
                    val item = subscriptionsJson.optJSONObject(index)
                        ?: throw IOException("Сервер вернул некорректную подписку.")
                    add(parseAccountSubscription(item))
                }
            }
            val pending = buildList {
                for (index in 0 until pendingJson.length()) {
                    val item = pendingJson.optJSONObject(index)
                        ?: throw IOException("Сервер вернул некорректную покупку.")
                    add(parseTariffPurchase(item))
                }
            }
            val history = buildList {
                for (index in 0 until historyJson.length()) {
                    val item = historyJson.optJSONObject(index)
                        ?: throw IOException("Сервер вернул некорректную запись истории.")
                    add(parseTariffPurchase(item))
                }
            }
            return AccountTariffs(subscriptions, pending, history)
        }

        private fun parseAccountSubscription(json: JSONObject): AccountSubscription {
            val id = json.accountRequiredString("id", 36)
            if (!id.matches(Regex("[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}"))) {
                throw IOException("Сервер вернул некорректный идентификатор подписки.")
            }
            val planId = json.accountRequiredString("plan_id", 128)
            if (!planId.matches(Regex("[A-Za-z0-9._-]{1,128}"))) {
                throw IOException("Сервер вернул некорректный тариф.")
            }
            val price = json.accountRequiredLong("price_kopecks")
            if (price < 0L) throw IOException("Сервер вернул некорректную стоимость подписки.")
            return AccountSubscription(
                id = id,
                planId = planId,
                planName = json.accountRequiredString("plan_name", 120),
                status = json.accountRequiredString("status", 32),
                startsAt = json.accountRequiredString("starts_at", 64),
                endsAt = json.accountOptionalString("ends_at", 64).takeIf { it.isNotBlank() },
                autoRenew = json.accountOptionalBoolean("auto_renew")
                    ?: throw IOException("Сервер не вернул состояние автопродления."),
                priceKopecks = price,
            )
        }
        internal fun parseTariffPurchase(json: JSONObject): TariffPurchase {
            val id = json.accountRequiredString("id", 36)
            if (!id.matches(Regex("[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}"))) {
                throw IOException("Сервер вернул некорректный идентификатор покупки.")
            }
            val planId = json.accountRequiredString("plan_id", 128)
            if (!planId.matches(Regex("[A-Za-z0-9._-]{1,128}"))) {
                throw IOException("Сервер вернул некорректный тариф покупки.")
            }
            val price = json.accountRequiredLong("price_kopecks")
            if (price < 0L) throw IOException("Сервер вернул некорректную стоимость покупки.")
            val subscriptionId = json.accountOptionalString("subscription_id", 36).takeIf { it.isNotBlank() }
            if (subscriptionId != null && !subscriptionId.matches(Regex("[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}"))) {
                throw IOException("Сервер вернул некорректную подписку покупки.")
            }
            return TariffPurchase(
                id = id,
                planId = planId,
                planName = json.accountRequiredString("plan_name", 120),
                status = json.accountRequiredString("status", 32),
                priceKopecks = price,
                purchasedAt = json.accountRequiredString("purchased_at", 64),
                activatedAt = json.accountOptionalString("activated_at", 64).takeIf { it.isNotBlank() },
                subscriptionId = subscriptionId,
            )
        }

        internal fun parseAccountSummary(json: JSONObject): AccountSummary {
            val remainingDays = json.accountOptionalLong("remaining_days")
            val trafficUsedBytes = json.accountOptionalLong("traffic_used_bytes")
            val trafficQuotaBytes = json.accountOptionalLong("traffic_quota_bytes")
            val pingMs = json.accountOptionalLong("ping_ms")
            val deviceCount = json.accountOptionalInt("device_count")
            if (trafficUsedBytes != null && trafficUsedBytes < 0L ||
                trafficQuotaBytes != null && trafficQuotaBytes < 0L ||
                pingMs != null && pingMs < 0L ||
                deviceCount != null && deviceCount < 0
            ) {
                throw IOException("Сервер вернул некорректные показатели аккаунта.")
            }
            return AccountSummary(
                balanceRub = json.accountOptionalDouble("balance_rub"),
                subscriptionStatus = json.accountOptionalString("subscription_status", 32).takeIf { it.isNotBlank() },
                remainingDays = remainingDays,
                trafficUsedBytes = trafficUsedBytes,
                trafficQuotaBytes = trafficQuotaBytes,
                pingMs = pingMs,
                deviceCount = deviceCount,
                planName = json.accountOptionalString("plan_name", 120).takeIf { it.isNotBlank() },
            )
        }
    }
}

private fun JSONObject.accountRequiredString(name: String, maxLength: Int): String {
    val value = opt(name) as? String
        ?: throw IOException("Сервер вернул некорректное поле $name.")
    if (value.isBlank() || value.length > maxLength) {
        throw IOException("Сервер вернул некорректное поле $name.")
    }
    return value
}

private fun JSONObject.accountOptionalString(name: String, maxLength: Int): String {
    if (!has(name) || isNull(name)) return ""
    val value = opt(name) as? String
        ?: throw IOException("Сервер вернул некорректное поле $name.")
    if (value.length > maxLength) throw IOException("Сервер вернул слишком длинное поле $name.")
    return value
}

private fun JSONObject.accountOptionalLong(name: String): Long? {
    if (!has(name) || isNull(name)) return null
    return when (val value = opt(name)) {
        is Int -> value.toLong()
        is Long -> value
        else -> throw IOException("Сервер вернул некорректное поле $name.")
    }
}

private fun JSONObject.accountOptionalDouble(name: String): Double? {
    if (!has(name) || isNull(name)) return null
    val value = (opt(name) as? Number)?.toDouble()
        ?: throw IOException("Сервер вернул некорректное поле $name.")
    if (!value.isFinite()) throw IOException("Сервер вернул некорректное поле $name.")
    return value
}

private fun JSONObject.accountRequiredInt(name: String): Int =
    accountOptionalInt(name) ?: throw IOException("Сервер не вернул поле $name.")

private fun JSONObject.accountRequiredLong(name: String): Long {
    if (!has(name) || isNull(name)) throw IOException("Сервер не вернул поле $name.")
    return when (val value = opt(name)) {
        is Int -> value.toLong()
        is Long -> value
        else -> throw IOException("Сервер вернул некорректное поле $name.")
    }
}

private fun JSONObject.accountOptionalBoolean(name: String): Boolean? {
    if (!has(name) || isNull(name)) return null
    return opt(name) as? Boolean
        ?: throw IOException("Сервер вернул некорректное поле $name.")
}

private fun JSONObject.accountOptionalInt(name: String): Int? {
    if (!has(name) || isNull(name)) return null
    return when (val value = opt(name)) {
        is Int -> value
        is Long -> value.takeIf { it >= Int.MIN_VALUE.toLong() && it <= Int.MAX_VALUE.toLong() }?.toInt()
            ?: throw IOException("Сервер вернул некорректное поле $name.")
        else -> throw IOException("Сервер вернул некорректное поле $name.")
    }
}

internal class AccountApiException(
    message: String,
    val httpStatusCode: Int? = null,
    val errorCode: String? = null,
) : IOException(message)

internal fun decodeAccountSessionUtf8Strict(bytes: ByteArray): String = try {
    StandardCharsets.UTF_8.newDecoder()
        .onMalformedInput(CodingErrorAction.REPORT)
        .onUnmappableCharacter(CodingErrorAction.REPORT)
        .decode(ByteBuffer.wrap(bytes))
        .toString()
} catch (_: CharacterCodingException) {
    throw IllegalArgumentException("Сохранённая сессия содержит некорректный UTF-8.")
}

internal class AccountSessionStore(context: Context) {
    private val preferences = context.applicationContext
        .getSharedPreferences("alexhost31_account_session", Context.MODE_PRIVATE)
    // Shared by every store instance in this process so a stale 401 cannot race
    // a login performed by another composition or activity.
    fun readAccessToken(): String? = synchronized(SESSION_LOCK) { readEncrypted(TOKEN_KEY) }

    fun writeAccessToken(token: String) = synchronized(SESSION_LOCK) {
        require(token.length in 1..8_192 && token.isNotBlank() && token.none { it.isWhitespace() || it.isISOControl() })
        writeEncrypted(TOKEN_KEY, token)
    }

    fun readDeviceId(): String? = synchronized(SESSION_LOCK) { readEncrypted(DEVICE_ID_KEY) }

    fun writeDeviceId(deviceId: String) = synchronized(SESSION_LOCK) {
        require(deviceId.matches(Regex("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")))
        writeEncrypted(DEVICE_ID_KEY, deviceId)
    }

    fun clearDeviceId() = synchronized(SESSION_LOCK) {
        check(preferences.edit().remove(DEVICE_ID_KEY).commit()) {
            "Не удалось сохранить состояние отключённого устройства."
        }
    }

    fun clear() = synchronized(SESSION_LOCK) { clearLocked() }

    /**
     * Atomically clears the durable session only if it still belongs to the request
     * that received the 401. Token writes and all clear operations use the same lock.
     */
    fun clearIfAccessTokenMatches(expectedToken: String?): Boolean = synchronized(SESSION_LOCK) {
        val storedToken = readEncrypted(TOKEN_KEY)
        // For a token-backed request, a missing token means another logout/corruption
        // path already removed it. For a tokenless logout, only an actually empty
        // store may be cleared; a newly written token belongs to a newer login.
        if (!canClearAccountSession(storedToken, expectedToken)) return@synchronized false
        clearLocked()
        true
    }

    private fun clearLocked() {
        check(preferences.edit().remove(TOKEN_KEY).remove(DEVICE_ID_KEY).commit()) {
            "Не удалось очистить сохранённую сессию аккаунта."
        }
    }

    private fun readEncrypted(key: String): String? {
        return try {
            val encoded = preferences.getString(key, null) ?: return null
            val bytes = Base64.decode(encoded, Base64.NO_WRAP)
            var iv: ByteArray? = null
            var encrypted: ByteArray? = null
            var plaintext: ByteArray? = null
            try {
                require(bytes.size > IV_LENGTH)
                val ivBytes = bytes.copyOfRange(0, IV_LENGTH)
                val encryptedBytes = bytes.copyOfRange(IV_LENGTH, bytes.size)
                iv = ivBytes
                encrypted = encryptedBytes
                val cipher = Cipher.getInstance(TRANSFORMATION)
                cipher.init(Cipher.DECRYPT_MODE, secretKey(), GCMParameterSpec(TAG_BITS, ivBytes))
                val plaintextBytes = cipher.doFinal(encryptedBytes)
                plaintext = plaintextBytes
                val decoded = decodeAccountSessionUtf8Strict(plaintextBytes)
                require(decoded.isNotBlank() && decoded.length <= 8_192 && decoded.none { it.isWhitespace() || it.isISOControl() }) {
                    "Повреждённая сохранённая сессия аккаунта."
                }
                if (key == DEVICE_ID_KEY) {
                    require(decoded.matches(Regex("^[0-9a-fA-F-]{36}$"))) {
                        "Повреждённый идентификатор устройства."
                    }
                }
                decoded
            } finally {
                bytes.fill(0)
                iv?.fill(0)
                encrypted?.fill(0)
                plaintext?.fill(0)
            }
        } catch (error: Exception) {
            resetAfterReadFailure(error)
            null
        }
    }

    internal fun resetAfterReadFailure(error: Throwable) {
        var cause: Throwable? = error
        val visited = mutableSetOf<Throwable>()
        var invalidatedKey = false
        while (cause != null && visited.add(cause)) {
            if (cause is KeyPermanentlyInvalidatedException || cause is UnrecoverableKeyException) {
                invalidatedKey = true
                break
            }
            cause = cause.cause
        }

        try {
            if (invalidatedKey) {
                KeyStore.getInstance(ANDROID_KEY_STORE).apply { load(null) }.deleteEntry(KEY_ALIAS)
            }
        } finally {
            // Clear both token and device binding even if alias deletion fails.
            clearLocked()
        }
    }

    private fun writeEncrypted(key: String, value: String) {
        val plaintext = value.toByteArray(Charsets.UTF_8)
        var iv: ByteArray? = null
        var encrypted: ByteArray? = null
        var combined: ByteArray? = null
        try {
            val cipher = Cipher.getInstance(TRANSFORMATION)
            cipher.init(Cipher.ENCRYPT_MODE, secretKey())
            val cipherIv = cipher.iv
            val cipherText = cipher.doFinal(plaintext)
            iv = cipherIv
            encrypted = cipherText
            val payload = ByteArray(cipherIv.size + cipherText.size).also { bytes ->
                cipherIv.copyInto(bytes, destinationOffset = 0)
                cipherText.copyInto(bytes, destinationOffset = cipherIv.size)
            }
            combined = payload
            check(
                preferences.edit().putString(
                    key,
                    Base64.encodeToString(payload, Base64.NO_WRAP)
                ).commit()
            ) {
                "Не удалось надёжно сохранить сессию аккаунта."
            }
        } finally {
            plaintext.fill(0)
            iv?.fill(0)
            encrypted?.fill(0)
            combined?.fill(0)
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
        val SESSION_LOCK = Any()
        const val TOKEN_KEY = "encrypted_access_token"
        const val DEVICE_ID_KEY = "encrypted_registered_device_id"
        const val KEY_ALIAS = "alexhost31.account.session.v1"
        const val ANDROID_KEY_STORE = "AndroidKeyStore"
        const val TRANSFORMATION = "AES/GCM/NoPadding"
        const val IV_LENGTH = 12
        const val TAG_BITS = 128
    }
}


internal fun canInvalidateAccountSession(storedToken: String?, expectedToken: String): Boolean =
    storedToken == null || storedToken == expectedToken

internal fun canClearAccountSession(storedToken: String?, expectedToken: String?): Boolean =
    if (expectedToken == null) storedToken == null
    else canInvalidateAccountSession(storedToken, expectedToken)
