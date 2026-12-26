package com.wdtt.plus.ui

import com.wdtt.plus.account.AccountBillingHistoryItem
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AccountBillingHistoryPresentationTest {
    @Test
    fun billingKindsUseReadableRussianLabels() {
        assertEquals("Пополнение баланса", billingHistoryKindLabel("top_up"))
        assertEquals("Возврат средств", billingHistoryKindLabel("refund"))
        assertEquals("Покупка тарифа", billingHistoryKindLabel("tariff_purchase"))
        assertEquals("Пополнение баланса", billingHistoryKindLabel("  TOP_UP  "))
        assertEquals("Тип операции неизвестен", billingHistoryKindLabel("  "))
        assertEquals("Пользовательская операция", billingHistoryKindLabel(" custom_operation "))
    }

    @Test
    fun billingStatusesNormalizeKnownServerValues() {
        assertEquals("Успешно", billingHistoryStatusLabel("succeeded"))
        assertEquals("В обработке", billingHistoryStatusLabel("processing"))
        assertEquals("Возвращено", billingHistoryStatusLabel("refunded"))
        assertEquals("Статус неизвестен", billingHistoryStatusLabel(""))
        assertEquals("Успешно", billingHistoryStatusLabel("  COMPLETED  "))
        assertEquals("Статус неизвестен", billingHistoryStatusLabel("   "))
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
    fun billingAmountFormattingHandlesLongMinimumZeroAndMissingCurrency() {
        val minimumRefund = formatBillingHistoryAmount(billingItem(Long.MIN_VALUE, "RUB"))
        val zero = formatBillingHistoryAmount(billingItem(0L, "RUB"))
        val missingCurrency = formatBillingHistoryAmount(billingItem(100L, ""))

        assertTrue(minimumRefund.startsWith("-"))
        assertTrue(minimumRefund.endsWith(" ₽"))
        assertFalse(zero.startsWith("+") || zero.startsWith("-"))
        assertTrue(zero.endsWith(" ₽"))
        assertTrue(missingCurrency.endsWith(" —"))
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
