package com.wdtt.plus.account

import kotlinx.coroutines.runBlocking
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Test
import java.io.ByteArrayInputStream
import java.io.IOException
import java.io.InputStream

class AccountApiTest {
    @Test
    fun accountSessionDecoderRejectsMalformedUtf8() {
        assertEquals("session-token", decodeAccountSessionUtf8Strict("session-token".toByteArray(Charsets.UTF_8)))
        org.junit.Assert.assertThrows(IllegalArgumentException::class.java) {
            decodeAccountSessionUtf8Strict(byteArrayOf(0xC3.toByte(), 0x28))
        }
    }

    @Test
    fun acceptsCanonicalPurchaseUuid() {
        assertEquals(true, AccountApi.isValidPurchaseId("33333333-3333-4333-8333-333333333333"))
        assertEquals(true, AccountApi.isValidPurchaseId("ABCDEF12-ABCD-ABCD-ABCD-ABCDEF123456"))
    }

    @Test
    fun rejectsMalformedPurchaseUuid() {
        assertEquals(false, AccountApi.isValidPurchaseId("33333333333343338333333333333333"))
        assertEquals(false, AccountApi.isValidPurchaseId("33333333-3333-4333-8333-33333333333"))
        assertEquals(false, AccountApi.isValidPurchaseId("33333333-3333-4333-8333-33333333333Z"))
        assertEquals(false, AccountApi.isValidPurchaseId("../../../cancel"))
        assertEquals(false, AccountApi.isValidPurchaseId(""))
    }

    @Test
    fun accountApiResponseReaderIsBoundedAndStrictUtf8() {
        val expected = """{"ok":true,"title":"Локации"}"""
        assertEquals(
            expected,
            readBoundedAccountApiResponse(ByteArrayInputStream(expected.toByteArray(Charsets.UTF_8))),
        )
        assertEquals("", readBoundedAccountApiResponse(ByteArrayInputStream(ByteArray(0))))
        val exactLimit = ByteArray(4 * 1024 * 1024) { 'a'.code.toByte() }
        assertEquals(exactLimit.size, readBoundedAccountApiResponse(ByteArrayInputStream(exactLimit)).length)
        org.junit.Assert.assertThrows(IOException::class.java) {
            readBoundedAccountApiResponse(ByteArrayInputStream(ByteArray(4 * 1024 * 1024 + 1)))
        }
        org.junit.Assert.assertThrows(IOException::class.java) {
            readBoundedAccountApiResponse(ByteArrayInputStream(byteArrayOf(0xC3.toByte(), 0x28)))
        }
    }

    @Test
    fun accountApiResponseReaderMakesProgressWhenStreamReturnsZeroBytes() {
        val expected = """{"ok":true,"title":"Личный кабинет"}"""
        val bytes = expected.toByteArray(Charsets.UTF_8)
        val stream = object : InputStream() {
            private var returnZero = true
            private var offset = 0

            override fun read(): Int =
                if (offset >= bytes.size) -1 else bytes[offset++].toInt() and 0xff

            override fun read(target: ByteArray, start: Int, length: Int): Int {
                if (returnZero) {
                    returnZero = false
                    return 0
                }
                if (offset >= bytes.size) return -1
                val count = minOf(length, bytes.size - offset)
                bytes.copyInto(target, start, offset, offset + count)
                offset += count
                return count
            }
        }

        assertEquals(expected, readBoundedAccountApiResponse(stream))
    }

    @Test
    fun locationCatalogRequiresAnArrayAndFiltersMalformedRowsWithoutCoercion() {
        org.junit.Assert.assertThrows(IOException::class.java) {
            AccountApi.parseAccountLocations(JSONObject())
        }
        org.junit.Assert.assertThrows(IOException::class.java) {
            AccountApi.parseAccountLocations(JSONObject().put("locations", "not-an-array"))
        }

        val parsed = AccountApi.parseAccountLocations(
            JSONObject().put("generated_at", 123)
                .put("locations", org.json.JSONArray()
                    .put(JSONObject().put("id", 123).put("name", "Bad id").put("status", "available"))
                    .put(JSONObject().put("id", "../admin").put("name", "Unsafe id").put("status", "available"))
                    .put(JSONObject().put("id", "bad-status").put("name", "Unknown").put("status", "unknown"))
                    .put(JSONObject().put("id", "bad-load").put("name", "Load").put("status", "available")
                        .put("load_percent", "42"))
                    .put(JSONObject().put("id", "bad-maintenance").put("name", "Maintenance")
                        .put("status", "maintenance").put("maintenance", "false"))
                ),
        )
        assertEquals(2, parsed.locations.size)
        assertNull(parsed.generatedAt)
        assertNull(parsed.locations[0].loadPercent)
        assertEquals(false, parsed.locations[0].maintenance)
        assertEquals(false, parsed.locations[1].maintenance)
    }

    @Test
    fun parsesAccountSummaryWithoutInventingUnavailableValues() {
        val summary = AccountApi.parseAccountSummary(JSONObject().put("balance_rub", 125.5))

        assertEquals(125.5, summary.balanceRub!!, 0.001)
        assertNull(summary.subscriptionStatus)
        assertNull(summary.remainingDays)
        assertNull(summary.trafficUsedBytes)
        assertNull(summary.trafficQuotaBytes)
        assertNull(summary.pingMs)
        assertNull(summary.deviceCount)
        assertNull(summary.planName)
    }

    @Test
    fun planCatalogRejectsCoercedPricesAndDeviceLimits() {
        val validPlan = JSONObject()
            .put("id", "standard")
            .put("name", "Стандартный")
            .put("category", "personal")
            .put("billing_interval", "month")
            .put("monthly_price_kopecks", 9900)
            .put("price_on_request", false)
            .put("included_devices", 5)
            .put("max_devices", 100)
            .put("extra_device_monthly_kopecks", 2000)
            .put("max_members", 1)
            .put("version", 3)
        assertEquals(1, AccountApi.parseAccountPlanCatalog(
            JSONObject().put("plans", org.json.JSONArray().put(validPlan)),
        ).size)
        val adminConfigured = AccountApi.parseAccountPlanCatalog(
            JSONObject().put("plans", org.json.JSONArray().put(
                JSONObject(validPlan.toString()).put("included_devices", 3).put("max_devices", 12),
            )),
        ).single()
        assertEquals(3, adminConfigured.includedDevices)
        assertEquals(12, adminConfigured.maxDevices)

        val invalidPlans = listOf(
            JSONObject(validPlan.toString()).put("monthly_price_kopecks", "9900"),
            JSONObject(validPlan.toString()).put("price_on_request", "false"),
            JSONObject(validPlan.toString()).put("included_devices", 5.5),
            JSONObject(validPlan.toString()).put("max_devices", 0),
            JSONObject(validPlan.toString()).put("extra_device_monthly_kopecks", -1),
            JSONObject(validPlan.toString()).put("max_members", "1"),
        )
        invalidPlans.forEach { plan ->
            org.junit.Assert.assertThrows(java.io.IOException::class.java) {
                AccountApi.parseAccountPlanCatalog(
                    JSONObject().put("plans", org.json.JSONArray().put(plan)),
                )
            }
        }
        org.junit.Assert.assertThrows(java.io.IOException::class.java) {
            AccountApi.parseAccountPlanCatalog(JSONObject())
        }
    }

    @Test
    fun accountSummaryRejectsCoercedFractionalAndNegativeMetrics() {
        val invalid = listOf(
            JSONObject().put("remaining_days", "12"),
            JSONObject().put("traffic_used_bytes", 1.5),
            JSONObject().put("traffic_quota_bytes", "5000000"),
            JSONObject().put("ping_ms", -1),
            JSONObject().put("device_count", -1),
            JSONObject().put("balance_rub", "125.50"),
        )
        invalid.forEach { response ->
            org.junit.Assert.assertThrows(java.io.IOException::class.java) {
                AccountApi.parseAccountSummary(response)
            }
        }
    }

    @Test
    fun parsesAllDashboardFieldsFromServerResponse() {
        val summary = AccountApi.parseAccountSummary(
            JSONObject()
                .put("balance_rub", 300.0)
                .put("subscription_status", "active")
                .put("remaining_days", 12)
                .put("traffic_used_bytes", 1_000_000_000L)
                .put("traffic_quota_bytes", 5_000_000_000L)
                .put("ping_ms", 34)
                .put("device_count", 7)
                .put("plan_name", "Основной")
        )

        assertEquals(300.0, summary.balanceRub!!, 0.001)
        assertEquals("active", summary.subscriptionStatus)
        assertEquals(12L, summary.remainingDays)
        assertEquals(1_000_000_000L, summary.trafficUsedBytes)
        assertEquals(5_000_000_000L, summary.trafficQuotaBytes)
        assertEquals(34L, summary.pingMs)
        assertEquals(7, summary.deviceCount)
        assertEquals("Основной", summary.planName)
    }

    @Test
    fun parsesMultipleSubscriptionsAndPrepaidQueue() {
        val tariffs = AccountApi.parseAccountTariffs(
            JSONObject()
                .put("subscriptions", org.json.JSONArray().put(
                    JSONObject()
                        .put("id", "11111111-1111-4111-8111-111111111111")
                        .put("plan_id", "basic")
                        .put("plan_name", "Базовый")
                        .put("status", "active")
                        .put("starts_at", "2026-12-01T00:00:00Z")
                        .put("ends_at", "2027-01-01T00:00:00Z")
                        .put("auto_renew", true)
                        .put("price_kopecks", 9900)
                ).put(
                    JSONObject()
                        .put("id", "22222222-2222-4222-8222-222222222222")
                        .put("plan_id", "pro")
                        .put("plan_name", "Профессиональный")
                        .put("status", "active")
                        .put("starts_at", "2026-12-02T00:00:00Z")
                        .put("auto_renew", false)
                        .put("price_kopecks", 19900)
                ))
                .put("pending_activation", org.json.JSONArray().put(
                    JSONObject()
                        .put("id", "33333333-3333-4333-8333-333333333333")
                        .put("plan_id", "pro")
                        .put("plan_name", "Профессиональный")
                        .put("status", "pending_activation")
                        .put("price_kopecks", 19900)
                        .put("purchased_at", "2026-12-20T10:00:00Z")
                ))
                .put("purchase_history", org.json.JSONArray().put(
                    JSONObject()
                        .put("id", "33333333-3333-4333-8333-333333333333")
                        .put("plan_id", "pro")
                        .put("plan_name", "Профессиональный")
                        .put("status", "pending_activation")
                        .put("price_kopecks", 19900)
                        .put("purchased_at", "2026-12-20T10:00:00Z")
                ))
        )

        assertEquals(2, tariffs.subscriptions.size)
        assertEquals("basic", tariffs.subscriptions[0].planId)
        assertEquals(true, tariffs.subscriptions[0].autoRenew)
        assertEquals(19900L, tariffs.subscriptions[1].priceKopecks)
        assertNull(tariffs.subscriptions[1].endsAt)
        assertEquals(1, tariffs.pendingActivation.size)
        assertEquals("pending_activation", tariffs.pendingActivation[0].status)
        assertNull(tariffs.pendingActivation[0].subscriptionId)
        assertEquals(1, tariffs.purchaseHistory.size)
        assertEquals("pending_activation", tariffs.purchaseHistory[0].status)
    }

    @Test
    fun tariffCatalogRejectsMissingArraysAndCoercedPurchaseFields() {
        val validPurchase = JSONObject()
            .put("id", "33333333-3333-4333-8333-333333333333")
            .put("plan_id", "pro")
            .put("plan_name", "Профессиональный")
            .put("status", "pending_activation")
            .put("price_kopecks", 19900)
            .put("purchased_at", "2026-12-20T10:00:00Z")
        val valid = JSONObject()
            .put("subscriptions", org.json.JSONArray())
            .put("pending_activation", org.json.JSONArray().put(validPurchase))
            .put("purchase_history", org.json.JSONArray().put(validPurchase))
        assertEquals(1, AccountApi.parseAccountTariffs(valid).pendingActivation.size)

        val invalidResponses = listOf(
            JSONObject().put("subscriptions", org.json.JSONArray()),
            JSONObject(valid.toString()).put("subscriptions", "not-an-array"),
            JSONObject(valid.toString()).put("pending_activation", org.json.JSONArray().put(
                JSONObject(validPurchase.toString()).put("price_kopecks", "19900"),
            )),
            JSONObject(valid.toString()).put("pending_activation", org.json.JSONArray().put(
                JSONObject(validPurchase.toString()).put("id", 333333),
            )),
            JSONObject(valid.toString()).put("pending_activation", org.json.JSONArray().put(
                JSONObject(validPurchase.toString()).put("status", 12),
            )),
        )
        invalidResponses.forEach { response ->
            org.junit.Assert.assertThrows(java.io.IOException::class.java) {
                AccountApi.parseAccountTariffs(response)
            }
        }
    }

    @Test
    fun reloadAfterCancellationShowsPurchaseOnlyInHistory() {
        // This is the server response expected on the next dashboard load:
        // the refunded purchase is absent from pending_activation but remains
        // visible in purchase_history with its cancelled status.
        val tariffs = AccountApi.parseAccountTariffs(
            JSONObject()
                .put("subscriptions", org.json.JSONArray())
                .put("pending_activation", org.json.JSONArray())
                .put("purchase_history", org.json.JSONArray().put(
                    JSONObject()
                        .put("id", "33333333-3333-4333-8333-333333333333")
                        .put("plan_id", "pro")
                        .put("plan_name", "Профессиональный")
                        .put("status", "cancelled")
                        .put("price_kopecks", 19900)
                        .put("purchased_at", "2026-12-20T10:00:00Z")
                ))
        )

        assertEquals(0, tariffs.pendingActivation.size)
        assertEquals(1, tariffs.purchaseHistory.size)
        assertEquals("cancelled", tariffs.purchaseHistory.single().status)
        assertEquals(19900L, tariffs.purchaseHistory.single().priceKopecks)
    }

    @Test
    fun confirmedCancellationIsInsertedIntoHistoryAndRemovedFromPending() {
        val pending = TariffPurchase(
            id = "33333333-3333-4333-8333-333333333333",
            planId = "pro",
            planName = "Профессиональный",
            status = "pending_activation",
            priceKopecks = 19900,
            purchasedAt = "2026-12-20T10:00:00Z",
            activatedAt = null,
            subscriptionId = null,
        )
        val cancelled = pending.copy(status = "cancelled")
        val current = AccountTariffs(
            subscriptions = emptyList(),
            pendingActivation = listOf(pending),
            purchaseHistory = emptyList(),
        )

        val updated = AccountApi.withCancelledPurchase(current, cancelled)

        assertEquals(0, updated.pendingActivation.size)
        assertEquals(1, updated.purchaseHistory.size)
        assertEquals("cancelled", updated.purchaseHistory.single().status)
        assertEquals(19900L, updated.purchaseHistory.single().priceKopecks)
    }

    @Test
    fun confirmedCancellationReplacesExistingHistoryEntryWithoutDuplicates() {
        val pending = TariffPurchase(
            id = "33333333-3333-4333-8333-333333333333",
            planId = "pro",
            planName = "Профессиональный",
            status = "pending_activation",
            priceKopecks = 19900,
            purchasedAt = "2026-12-20T10:00:00Z",
            activatedAt = null,
            subscriptionId = null,
        )
        val existing = pending.copy(status = "pending_activation")
        val cancelled = pending.copy(status = "cancelled")
        val current = AccountTariffs(emptyList(), listOf(pending), listOf(existing))

        val updated = AccountApi.withCancelledPurchase(current, cancelled)

        assertEquals(0, updated.pendingActivation.size)
        assertEquals(1, updated.purchaseHistory.size)
        assertEquals("cancelled", updated.purchaseHistory.single().status)
    }

    @Test
    fun parsesActivatedPurchaseReplay() {
        val purchase = AccountApi.parseTariffPurchase(
            JSONObject()
                .put("id", "33333333-3333-4333-8333-333333333333")
                .put("plan_id", "pro")
                .put("plan_name", "Профессиональный")
                .put("status", "activated")
                .put("price_kopecks", 19900)
                .put("purchased_at", "2026-12-20T10:00:00Z")
                .put("activated_at", "2026-12-24T10:00:00Z")
                .put("subscription_id", "44444444-4444-4444-8444-444444444444")
        )

        assertEquals("activated", purchase.status)
        assertEquals("44444444-4444-4444-8444-444444444444", purchase.subscriptionId)
        assertEquals("2026-12-24T10:00:00Z", purchase.activatedAt)
    }


    @Test
    fun parsesCancelledPrepaidPurchaseRefund() {
        val purchase = AccountApi.parseTariffPurchase(
            JSONObject()
                .put("id", "33333333-3333-4333-8333-333333333333")
                .put("plan_id", "pro")
                .put("plan_name", "Профессиональный")
                .put("status", "cancelled")
                .put("price_kopecks", 19900)
                .put("purchased_at", "2026-12-20T10:00:00Z")
        )

        assertEquals("cancelled", purchase.status)
        assertEquals(19900L, purchase.priceKopecks)
        assertNull(purchase.subscriptionId)
    }

    @Test
    fun parsesDeviceListAndBillingMetadata() {
        val result = AccountApi.parseAccountDevices(
            JSONObject()
                .put("included_devices", 5)
                .put("max_devices", 50)
                .put("extra_device_monthly_kopecks", 2000)
                .put("devices", org.json.JSONArray().put(
                    JSONObject()
                        .put("id", "11111111-1111-4111-8111-111111111111")
                        .put("display_name", "Pixel")
                        .put("platform", "android")
                        .put("created_at", "2026-12-20T10:00:00Z")
                        .put("last_seen_at", "2026-12-24T10:00:00Z")
                        .put("billing_status", "included")
                ))
        )

        assertEquals(1, result.devices.size)
        assertEquals("Pixel", result.devices.single().displayName)
        assertEquals("android", result.devices.single().platform)
        assertEquals("included", result.devices.single().billingStatus)
        assertNull(result.devices.single().billingPeriodEndsAt)
        assertEquals(5, result.includedDevices)
        assertEquals(50, result.maxDevices)
        assertEquals(2000L, result.extraDeviceMonthlyKopecks)
    }

    @Test
    fun devicePolicyRequiresStrictServerLimitsAndDeviceFields() {
        val valid = JSONObject()
            .put("included_devices", 5)
            .put("max_devices", 100)
            .put("extra_device_monthly_kopecks", 2000)
            .put("devices", org.json.JSONArray().put(
                JSONObject()
                    .put("id", "11111111-1111-4111-8111-111111111111")
                    .put("display_name", "Pixel")
                    .put("platform", "android")
                    .put("created_at", "2026-12-20T10:00:00Z")
                    .put("billing_status", "active"),
            ))
        val parsed = AccountApi.parseAccountDevices(valid)
        assertEquals(5, parsed.includedDevices)
        assertEquals(100, parsed.maxDevices)
        assertEquals(2000L, parsed.extraDeviceMonthlyKopecks)
        assertEquals("Pixel", parsed.devices.single().displayName)
        val futurePlatform = AccountApi.parseAccountDevices(
            JSONObject(valid.toString()).put("devices", org.json.JSONArray().put(
                JSONObject(valid.getJSONArray("devices").getJSONObject(0).toString())
                    .put("platform", "macos"),
            )),
        )
        assertEquals("macos", futurePlatform.devices.single().platform)

        val invalid = listOf(
            JSONObject(valid.toString()).put("max_devices", "100"),
            JSONObject(valid.toString()).put("max_devices", 100.5),
            JSONObject(valid.toString()).put("included_devices", 101),
            JSONObject(valid.toString()).put("included_devices", 6).put("max_devices", 5),
            JSONObject(valid.toString()).put("extra_device_monthly_kopecks", -1),
            JSONObject(valid.toString()).put("devices", "not-an-array"),
            JSONObject().put("included_devices", 5).put("max_devices", 100)
                .put("extra_device_monthly_kopecks", 2000).put("devices", org.json.JSONArray().put(
                    JSONObject().put("id", 123).put("display_name", "Pixel")
                        .put("platform", "android").put("created_at", "2026-12-20T10:00:00Z")
                        .put("billing_status", "active"),
                )),
        )
        invalid.forEach { response ->
            org.junit.Assert.assertThrows(java.io.IOException::class.java) {
                AccountApi.parseAccountDevices(response)
            }
        }
    }

    @Test
    fun parsesYooMoneyPaymentIntentWithoutTreatingItAsPaid() {
        val intent = AccountApi.parseAccountPaymentIntent(
            JSONObject()
                .put("id", "11111111-1111-4111-8111-111111111111")
                .put("label", "AH31111111111141118111111111111111")
                .put("amount_kopecks", 50000)
                .put("currency", "RUB")
                .put("checkout_url", "https://yoomoney.ru/quickpay/confirm")
                .put("receiver", "410000000000000")
                .put("form_type", "button")
                .put("payment_types", org.json.JSONArray().put("PC").put("AC"))
        )

        assertEquals(50000L, intent.amountKopecks)
        assertEquals("RUB", intent.currency)
        assertEquals("https://yoomoney.ru/quickpay/confirm", intent.checkoutUrl)
        assertEquals(listOf("PC", "AC"), intent.paymentTypes)
    }



    @Test
    fun paymentIntentRejectsCoercedAmountAndMalformedPaymentTypes() {
        val valid = JSONObject()
            .put("id", "payment-1")
            .put("label", "Пополнение AlexHost31")
            .put("amount_kopecks", 50000)
            .put("currency", "RUB")
            .put("checkout_url", "https://yoomoney.ru/quickpay/confirm")
            .put("receiver", "410000000000000")
            .put("form_type", "button")
            .put("payment_types", org.json.JSONArray().put("PC").put("AC"))
        assertEquals(50000L, AccountApi.parseAccountPaymentIntent(valid).amountKopecks)

        val invalid = listOf(
            JSONObject(valid.toString()).put("amount_kopecks", "50000"),
            JSONObject(valid.toString()).put("amount_kopecks", -1),
            JSONObject(valid.toString()).put("currency", 123),
            JSONObject(valid.toString()).put("currency", "EUR"),
            JSONObject(valid.toString()).put("payment_types", "PC"),
            JSONObject(valid.toString()).put("payment_types", org.json.JSONArray().put(12)),
        )
        invalid.forEach { response ->
            org.junit.Assert.assertThrows(java.io.IOException::class.java) {
                AccountApi.parseAccountPaymentIntent(response)
            }
        }
    }

    @Test
    fun locationCatalogUsesAuthenticatedAccountRouteAndParsesAvailability() = runBlocking {
        val server = MockWebServer()
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setHeader("Content-Type", "application/json")
                .setBody(
                    """{"generated_at":"2026-12-26T00:00:00Z","locations":[{"id":"de-frankfurt","name":"Frankfurt","country_code":"DE","city":"","status":"available","load_percent":42,"maintenance":false}]}""",
                ),
        )
        server.start()
        try {
            val result = AccountApi(server.url("/").toString()).locations("account-token")
            val request = server.takeRequest()
            assertEquals("/api/v1/account/locations", request.path)
            assertEquals("Bearer account-token", request.getHeader("Authorization"))
            assertEquals("Frankfurt", result.locations.single().name)
            assertEquals(42, result.locations.single().loadPercent)
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun accountApiDoesNotForwardRequestsThroughRedirects() = runBlocking {
        val server = MockWebServer()
        server.start()
        try {
            server.enqueue(
                MockResponse()
                    .setResponseCode(302)
                    .setHeader("Location", server.url("/redirected").toString()),
            )
            val api = AccountApi(server.url("/").toString())
            val failure = runCatching { api.summary("sensitive-access-token") }.exceptionOrNull()
            assertEquals(true, failure is AccountApiException)
            assertEquals(302, (failure as AccountApiException).httpStatusCode)
            assertEquals(1, server.requestCount)
            assertEquals("Bearer sensitive-access-token", server.takeRequest().getHeader("Authorization"))
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun unauthorizedAccountResponseExposesHttpStatusForSessionRecovery() = runBlocking {
        val server = MockWebServer()
        server.enqueue(
            MockResponse()
                .setResponseCode(401)
                .setHeader("Content-Type", "application/json")
                .setBody("""{"message":"session expired"}""")
        )
        server.start()
        try {
            val api = AccountApi(server.url("/").toString())
            val error = runCatching { api.summary("expired-token") }.exceptionOrNull()
            assertEquals(true, error is AccountApiException)
            assertEquals(401, (error as AccountApiException).httpStatusCode)
            val request = server.takeRequest()
            assertEquals("Bearer expired-token", request.getHeader("Authorization"))
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun cancellationUsesAuthenticatedPostAndParsesServerConfirmation() = runBlocking {
        val server = MockWebServer()
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setHeader("Content-Type", "application/json")
                .setBody(
                    """{"id":"33333333-3333-4333-8333-333333333333","plan_id":"pro","plan_name":"Профессиональный","status":"cancelled","price_kopecks":19900,"purchased_at":"2026-12-20T10:00:00Z"}"""
                )
        )
        server.start()
        try {
            val api = AccountApi(server.url("/").toString())
            val purchase = api.cancelTariffPurchase(
                "test-access-token",
                "33333333-3333-4333-8333-333333333333"
            )

            val request = server.takeRequest()
            assertEquals("POST", request.method)
            assertEquals(
                "/api/v1/account/tariff-purchases/33333333-3333-4333-8333-333333333333/cancel",
                request.path
            )
            assertEquals("Bearer test-access-token", request.getHeader("Authorization"))
            assertEquals("application/json; charset=utf-8", request.getHeader("Content-Type"))
            assertEquals("{}", request.body.readUtf8())
            assertEquals("cancelled", purchase.status)
            assertEquals(19900L, purchase.priceKopecks)
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun planCatalogUsesDocumentedAccountRoute() = runBlocking {
        val server = MockWebServer()
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setHeader("Content-Type", "application/json")
                .setBody("""{"plans":[]}""")
        )
        server.start()
        try {
            val api = AccountApi(server.url("/").toString())
            assertEquals(emptyList<AccountPlan>(), api.catalog())
            assertEquals("/api/v1/account/plans", server.takeRequest().path)
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun planCatalogParsesServerPricingAndDeviceLimits() = runBlocking {
        val server = MockWebServer()
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setHeader("Content-Type", "application/json")
                .setBody(
                    """{"plans":[
                        {"id":"basic","name":"Базовый","category":"personal",
                         "billing_interval":"month","monthly_price_kopecks":9900,
                         "included_devices":5,"max_devices":50,
                         "extra_device_monthly_kopecks":2000,"max_members":1,"version":3},
                        {"id":"","name":"Некорректный тариф"}
                    ]}"""
                )
        )
        server.start()
        try {
            val plan = AccountApi(server.url("/").toString()).catalog().single()
            assertEquals("basic", plan.id)
            assertEquals("Базовый", plan.name)
            assertEquals(9900L, plan.monthlyPriceKopecks)
            assertFalse(plan.priceOnRequest)
            assertEquals(5, plan.includedDevices)
            assertEquals(50, plan.maxDevices)
            assertEquals(2000L, plan.extraDeviceMonthlyKopecks)
            assertEquals(1, plan.maxMembers)
            assertEquals(3, plan.version)
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun logoutUsesDocumentedAuthenticatedRouteAndAcceptsNoContent() = runBlocking {
        val server = MockWebServer()
        server.enqueue(MockResponse().setResponseCode(200).setBody("""{"ok":true}"""))
        server.start()
        try {
            AccountApi(server.url("/").toString()).logout("session-token")
            val request = server.takeRequest()
            assertEquals("/api/v1/auth/logout", request.path)
            assertEquals("POST", request.method)
            assertEquals("Bearer session-token", request.getHeader("Authorization"))
            assertEquals("{}", request.body.readUtf8())
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun loginUsesDocumentedRouteAndReturnsAccessToken() = runBlocking {
        val server = MockWebServer()
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setHeader("Content-Type", "application/json")
                .setBody("""{"access_token":"session-token"}""")
        )
        server.start()
        try {
            val token = AccountApi(server.url("/").toString()).login("  alex  ", " secret ")
            val request = server.takeRequest()
            assertEquals("session-token", token)
            assertEquals("/api/v1/auth/login", request.path)
            assertEquals("POST", request.method)
            val payload = JSONObject(request.body.readUtf8())
            assertEquals("alex", payload.getString("username"))
            assertEquals(" secret ", payload.getString("password"))
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun loginRejectsSuccessfulResponseWithoutAccessToken() = runBlocking {
        val server = MockWebServer()
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setHeader("Content-Type", "application/json")
                .setBody("""{"message":"ok"}""")
        )
        server.start()
        try {
            val error = runCatching {
                AccountApi(server.url("/").toString()).login("alex", "secret")
            }.exceptionOrNull()
            assertEquals("Сервер не вернул токен доступа.", error?.message)
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun yoomoneyPaymentUsesDocumentedRouteAndIdempotencyKey() = runBlocking {
        val server = MockWebServer()
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setHeader("Content-Type", "application/json")
                .setBody(
                    """{"id":"payment-1","label":"Пополнение AlexHost31",
                        "amount_kopecks":50000,"currency":"RUB",
                        "checkout_url":"https://pay.example/checkout",
                        "receiver":"410000000000000","form_type":"payment",
                        "payment_types":["AC"]}"""
                )
        )
        server.start()
        try {
            val intent = AccountApi(server.url("/").toString())
                .createYooMoneyPayment("session-token", 50000, "idempotency-key-123")
            val request = server.takeRequest()
            assertEquals("/api/v1/payments/yoomoney", request.path)
            assertEquals("POST", request.method)
            assertEquals("Bearer session-token", request.getHeader("Authorization"))
            val payload = JSONObject(request.body.readUtf8())
            assertEquals(50000L, payload.getLong("amount_kopecks"))
            assertEquals("idempotency-key-123", payload.getString("idempotency_key"))
            assertEquals("payment-1", intent.id)
            assertEquals("https://pay.example/checkout", intent.checkoutUrl)
            assertEquals("RUB", intent.currency)
            assertEquals(listOf("AC"), intent.paymentTypes)
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun subscriptionAutoRenewUsesDocumentedPatchRoute() = runBlocking {
        val server = MockWebServer()
        server.enqueue(MockResponse().setResponseCode(204))
        server.start()
        try {
            AccountApi(server.url("/").toString())
                .setSubscriptionAutoRenew(
                    "session-token",
                    "11111111-1111-4111-8111-111111111111",
                    false,
                )
            val request = server.takeRequest()
            assertEquals(
                "/api/v1/account/subscriptions/11111111-1111-4111-8111-111111111111/auto-renew",
                request.path,
            )
            assertEquals("PATCH", request.method)
            assertEquals("Bearer session-token", request.getHeader("Authorization"))
            assertEquals(false, JSONObject(request.body.readUtf8()).getBoolean("enabled"))
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun tariffPurchaseUsesDocumentedPostRouteAndIdempotencyKey() = runBlocking {
        val server = MockWebServer()
        server.enqueue(
            MockResponse().setResponseCode(201)
                .setHeader("Content-Type", "application/json")
                .setBody(
                    """{"id":"33333333-3333-4333-8333-333333333333",
                        "plan_id":"pro","plan_name":"Профессиональный",
                        "status":"pending","price_kopecks":19900,
                        "purchased_at":"2026-12-24T10:00:00Z"}"""
                )
        )
        server.start()
        try {
            val purchase = AccountApi(server.url("/").toString()).purchaseTariff(
                "session-token", "pro", "purchase-idempotency-123", false,
            )
            val request = server.takeRequest()
            assertEquals("/api/v1/account/tariff-purchases", request.path)
            assertEquals("POST", request.method)
            assertEquals("Bearer session-token", request.getHeader("Authorization"))
            val payload = JSONObject(request.body.readUtf8())
            assertEquals("pro", payload.getString("plan_id"))
            assertEquals("purchase-idempotency-123", payload.getString("idempotency_key"))
            assertEquals(false, payload.getBoolean("activate_now"))
            assertEquals("pending", purchase.status)
            assertEquals(19900L, purchase.priceKopecks)
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun tariffActivationUsesDocumentedPostRoute() = runBlocking {
        val server = MockWebServer()
        server.enqueue(
            MockResponse().setResponseCode(200)
                .setHeader("Content-Type", "application/json")
                .setBody(
                    """{"id":"33333333-3333-4333-8333-333333333333",
                        "plan_id":"pro","plan_name":"Профессиональный",
                        "status":"activated","price_kopecks":19900,
                        "purchased_at":"2026-12-24T10:00:00Z"}"""
                )
        )
        server.start()
        try {
            val purchase = AccountApi(server.url("/").toString()).activateTariffPurchase(
                "session-token", "33333333-3333-4333-8333-333333333333",
            )
            val request = server.takeRequest()
            assertEquals(
                "/api/v1/account/tariff-purchases/33333333-3333-4333-8333-333333333333/activate",
                request.path,
            )
            assertEquals("POST", request.method)
            assertEquals("Bearer session-token", request.getHeader("Authorization"))
            assertEquals("activated", purchase.status)
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun deviceListUsesDocumentedRouteAndParsesServerBillingPolicy() = runBlocking {
        val server = MockWebServer()
        server.enqueue(
            MockResponse().setResponseCode(200)
                .setHeader("Content-Type", "application/json")
                .setBody(
                    """{"devices":[{"id":"44444444-4444-4444-8444-444444444444",
                        "display_name":"Pixel","platform":"android",
                        "created_at":"2026-12-24T10:00:00Z","billing_status":"included"}],
                        "included_devices":5,"max_devices":50,
                        "extra_device_monthly_kopecks":2000}"""
                )
        )
        server.start()
        try {
            val result = AccountApi(server.url("/").toString()).devices("session-token")
            val request = server.takeRequest()
            assertEquals("/api/v1/account/devices", request.path)
            assertEquals("GET", request.method)
            assertEquals("Bearer session-token", request.getHeader("Authorization"))
            assertEquals(1, result.devices.size)
            assertEquals("Pixel", result.devices.single().displayName)
            assertEquals(5, result.includedDevices)
            assertEquals(50, result.maxDevices)
            assertEquals(2000L, result.extraDeviceMonthlyKopecks)
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun deviceRegistrationUsesDocumentedPostRouteAndPayload() = runBlocking {
        val server = MockWebServer()
        server.enqueue(
            MockResponse().setResponseCode(201)
                .setHeader("Content-Type", "application/json")
                .setBody(
                    """{"id":"44444444-4444-4444-8444-444444444444",
                        "display_name":"Pixel","platform":"android",
                        "created_at":"2026-12-24T10:00:00Z","billing_status":"included"}"""
                )
        )
        server.start()
        try {
            val device = AccountApi(server.url("/").toString()).registerDevice(
                "session-token", "android-device-key-123", "Pixel", "android",
            )
            val request = server.takeRequest()
            assertEquals("/api/v1/account/devices", request.path)
            assertEquals("POST", request.method)
            assertEquals("Bearer session-token", request.getHeader("Authorization"))
            val payload = JSONObject(request.body.readUtf8())
            assertEquals("android-device-key-123", payload.getString("device_key"))
            assertEquals("Pixel", payload.getString("display_name"))
            assertEquals("android", payload.getString("platform"))
            assertEquals("44444444-4444-4444-8444-444444444444", device.id)
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun deviceRevocationUsesDocumentedDeleteRouteAndAcceptsNoContent() = runBlocking {
        val server = MockWebServer()
        server.enqueue(MockResponse().setResponseCode(204))
        server.start()
        try {
            AccountApi(server.url("/").toString()).revokeDevice(
                "session-token", "44444444-4444-4444-8444-444444444444",
            )
            val request = server.takeRequest()
            assertEquals(
                "/api/v1/account/devices/44444444-4444-4444-8444-444444444444",
                request.path,
            )
            assertEquals("DELETE", request.method)
            assertEquals("Bearer session-token", request.getHeader("Authorization"))
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun deviceRegistrationPreservesPaymentRequiredStatus() = runBlocking {
        val server = MockWebServer()
        server.enqueue(
            MockResponse().setResponseCode(402)
                .setHeader("Content-Type", "application/json")
                .setBody("""{"code":"insufficient_balance","message":"top up required","monthly_price_kopecks":2000}""")
        )
        server.start()
        try {
            val error = try {
                AccountApi(server.url("/").toString()).registerDevice(
                    "session-token", "android-device-key-123", "Pixel", "android",
                )
                throw AssertionError("Expected AccountApiException")
            } catch (expected: AccountApiException) {
                expected
            }
            assertEquals(402, error.httpStatusCode)
            assertEquals("insufficient_balance", error.errorCode)
            assertEquals(
                "Для выполнения операции недостаточно средств. Пополните баланс или проверьте стоимость услуги.",
                error.message,
            )
            val request = server.takeRequest()
            assertEquals("/api/v1/account/devices", request.path)
            assertEquals("POST", request.method)
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun deviceListPreservesUnauthorizedStatusForSessionRecovery() = runBlocking {
        val server = MockWebServer()
        server.enqueue(
            MockResponse().setResponseCode(401)
                .setHeader("Content-Type", "application/json")
                .setBody("""{"message":"session expired"}""")
        )
        server.start()
        try {
            val error = try {
                AccountApi(server.url("/").toString()).devices("expired-token")
                throw AssertionError("Expected AccountApiException")
            } catch (expected: AccountApiException) {
                expected
            }
            assertEquals(401, error.httpStatusCode)
            assertEquals("Bearer expired-token", server.takeRequest().getHeader("Authorization"))
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun locationListUsesAuthenticatedRouteAndParsesOnlySafePublicFields() = runBlocking {
        val server = MockWebServer()
        server.enqueue(
            MockResponse().setResponseCode(200)
                .setHeader("Content-Type", "application/json")
                .setHeader("Cache-Control", "no-store")
                .setBody(
                    """{"generated_at":"2026-12-24T12:00:00Z","locations":[
                        {"id":"de-fra-1","name":"Germany — Frankfurt","country_code":"DE","city":"Frankfurt","status":"available","load_percent":42,"maintenance":false},
                        {"id":"nl-ams-1","name":"Netherlands — Amsterdam","country_code":"NL","city":"Amsterdam","status":"busy","load_percent":120,"maintenance":false},
                        {"id":"bad-status","name":"Unknown","status":"unknown","load_percent":20},
                        {"id":"missing-name","status":"offline"}
                    ]}""".trimIndent()
                )
        )
        server.start()
        try {
            val result = AccountApi(server.url("/").toString()).locations("session-token")
            assertEquals(2, result.locations.size)
            assertEquals("de-fra-1", result.locations[0].id)
            assertEquals("DE", result.locations[0].countryCode)
            assertEquals(42, result.locations[0].loadPercent)
            assertEquals("available", result.locations[0].status)
            assertNull(result.locations[1].loadPercent)
            assertEquals("2026-12-24T12:00:00Z", result.generatedAt)
            val request = server.takeRequest()
            assertEquals("/api/v1/account/locations", request.path)
            assertEquals("GET", request.method)
            assertEquals("Bearer session-token", request.getHeader("Authorization"))
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun parsesUnifiedBillingHistoryAndPreservesSignedAmounts() {
        val history = AccountApi.parseAccountBillingHistory(
            JSONObject().put("items", org.json.JSONArray()
                .put(JSONObject().put("id", "ledger-1").put("kind", "top_up")
                    .put("status", "completed").put("amount_kopecks", 12500)
                    .put("currency", "RUB").put("description", "Пополнение баланса")
                    .put("reference_type", "payment").put("reference_id", "payment-1")
                    .put("provider", "yoomoney").put("created_at", "2026-12-24T10:00:00Z"))
                .put(JSONObject().put("id", "ledger-2").put("kind", "refund")
                    .put("status", "completed").put("amount_kopecks", -2500)
                    .put("currency", "RUB").put("created_at", "2026-12-23T10:00:00Z"))
                .put(JSONObject().put("kind", "malformed-without-id"))
                .put(JSONObject().put("id", "ledger-coerced").put("kind", "top_up")
                    .put("status", "completed").put("amount_kopecks", "9900"))
            )
        )
        assertEquals(2, history.items.size)
        assertEquals("top_up", history.items[0].kind)
        assertEquals(12500L, history.items[0].amountKopecks)
        assertEquals("payment", history.items[0].referenceType)
        assertEquals("payment-1", history.items[0].referenceId)
        assertEquals("yoomoney", history.items[0].provider)
        assertEquals(-2500L, history.items[1].amountKopecks)
        assertNull(history.items[1].referenceId)
        assertFalse(history.items.any { it.id == "ledger-coerced" })
        assertEquals("2026-12-23T10:00:00Z", history.items[1].createdAt)
    }

    @Test
    fun billingHistoryUsesAuthenticatedDocumentedRoute() = runBlocking {
        val server = MockWebServer()
        server.enqueue(MockResponse().setResponseCode(200)
            .setHeader("Content-Type", "application/json")
            .setBody("""{"items":[{"id":"event-1","kind":"top_up","status":"completed","amount_kopecks":50000,"currency":"RUB","created_at":"2026-12-24T10:00:00Z"}]}"""))
        server.start()
        try {
            val result = AccountApi(server.url("/").toString()).billingHistory("session-token")
            val request = server.takeRequest()
            assertEquals("/api/v1/account/billing-history", request.path)
            assertEquals("GET", request.method)
            assertEquals("Bearer session-token", request.getHeader("Authorization"))
            assertEquals(1, result.items.size)
            assertEquals(50000L, result.items.single().amountKopecks)
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun billingHistoryPreservesUnauthorizedStatus() = runBlocking {
        val server = MockWebServer()
        server.enqueue(MockResponse().setResponseCode(401)
            .setHeader("Content-Type", "application/json")
            .setBody("""{"message":"session expired"}"""))
        server.start()
        try {
            val error = try {
                AccountApi(server.url("/").toString()).billingHistory("expired-token")
                throw AssertionError("Expected AccountApiException")
            } catch (expected: AccountApiException) {
                expected
            }
            assertEquals(401, error.httpStatusCode)
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun locationListPreservesUnauthorizedStatus() = runBlocking {
        val server = MockWebServer()
        server.enqueue(
            MockResponse().setResponseCode(401)
                .setHeader("Content-Type", "application/json")
                .setBody("""{"message":"session expired"}""")
        )
        server.start()
        try {
            val error = try {
                AccountApi(server.url("/").toString()).locations("expired-token")
                throw AssertionError("Expected AccountApiException")
            } catch (expected: AccountApiException) {
                expected
            }
            assertEquals(401, error.httpStatusCode)
        } finally {
            server.shutdown()
        }
    }

}
