package com.wdtt.plus.ui

import com.wdtt.plus.account.AccountBillingHistoryItem
import org.junit.Assert.assertEquals
import org.junit.Test

class BillingHistoryPresentationTest {
    @Test
    fun labelsKnownBillingKindsAndStatuses() {
        assertEquals("Пополнение баланса", billingHistoryKindLabel("top_up"))
        assertEquals("Возврат средств", billingHistoryKindLabel("refund"))
        assertEquals("Успешно", billingHistoryStatusLabel("completed"))
        assertEquals("В обработке", billingHistoryStatusLabel("pending"))
        assertEquals("Возвращено", billingHistoryStatusLabel("refunded"))
    }

    @Test
    fun formatsPositiveAndNegativeRubAmountsWithoutLosingSign() {
        val topUp = AccountBillingHistoryItem(
            id = "top-up",
            kind = "top_up",
            status = "completed",
            amountKopecks = 12550,
            currency = "RUB",
            description = "",
            referenceType = null,
            referenceId = null,
            provider = null,
            createdAt = "",
        )
        val refund = topUp.copy(id = "refund", kind = "refund", amountKopecks = -2500)

        assertEquals("+125.50 ₽", formatBillingHistoryAmount(topUp))
        assertEquals("-25.00 ₽", formatBillingHistoryAmount(refund))
    }
}
