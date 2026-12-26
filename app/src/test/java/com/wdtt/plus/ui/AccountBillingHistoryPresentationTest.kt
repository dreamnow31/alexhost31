package com.wdtt.plus.ui

import com.wdtt.plus.account.AccountBillingHistoryItem
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class AccountBillingHistoryPresentationTest {
    @Test
    fun billingKindsUseReadableRussianLabels() {
        assertEquals("Пополнение баланса", billingHistoryKindLabel("top_up"))
        assertEquals("Возврат средств", billingHistoryKindLabel("refund"))
        assertEquals("Покупка тарифа", billingHistoryKindLabel("tariff_purchase"))
    }

    @Test
    fun billingStatusesNormalizeKnownServerValues() {
        assertEquals("Успешно", billingHistoryStatusLabel("succeeded"))
        assertEquals("В обработке", billingHistoryStatusLabel("processing"))
        assertEquals("Возвращено", billingHistoryStatusLabel("refunded"))
        assertEquals("Статус неизвестен", billingHistoryStatusLabel(""))
    }

    @Test
    fun billingAmountsKeepDirectionAndCurrencyVisible() {
        val topUp = billingItem(amountKopecks = 125_050, currency = "RUB")
        val refund = billingItem(amountKopecks = -2_500, currency = "RUB")
        val foreign = billingItem(amountKopecks = 3_000, currency = "USD")

        assertTrue(formatBillingHistoryAmount(topUp).startsWith("+"))
        assertTrue(formatBillingHistoryAmount(topUp).endsWith(" ₽"))
        assertTrue(formatBillingHistoryAmount(refund).startsWith("-"))
        assertTrue(formatBillingHistoryAmount(refund).endsWith(" ₽"))
        assertTrue(formatBillingHistoryAmount(foreign).startsWith("+"))
        assertTrue(formatBillingHistoryAmount(foreign).endsWith(" USD"))
    }

    @Test
    fun billingDatesNormalizeInstantsAndOffsetsToTheRequestedZone() {
        val utc = java.time.ZoneOffset.UTC
        assertEquals(
            "26.12.2026 12:30",
            formatBillingHistoryDate("2026-12-26T12:30:00Z", utc),
        )
        assertEquals(
            "26.12.2026 12:30",
            formatBillingHistoryDate("2026-12-26T14:30:00+02:00", utc),
        )
    }

    @Test
    fun billingDatesKeepDateOnlyAndReadableFallbackValues() {
        assertEquals(
            "26.12.2026",
            formatBillingHistoryDate("2026-12-26", java.time.ZoneOffset.UTC),
        )
        assertEquals("Дата не указана", formatBillingHistoryDate("  "))
        assertEquals("not-a-date", formatBillingHistoryDate("not-a-date"))
    }

    private fun billingItem(amountKopecks: Long, currency: String) = AccountBillingHistoryItem(
        id = "test-entry",
        kind = "payment",
        status = "completed",
        amountKopecks = amountKopecks,
        currency = currency,
        description = "Test",
        referenceType = null,
        referenceId = null,
        provider = null,
        createdAt = "2026-12-25T00:00:00Z",
    )
}
