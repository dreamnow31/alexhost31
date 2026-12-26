package com.wdtt.plus.ui

import org.junit.Assert.assertEquals
import org.junit.Test

class AccountStatusPresentationTest {
    @Test
    fun subscriptionStatusesUseReadableRussianLabels() {
        assertEquals("Пробный период", accountSubscriptionStatusLabel("trial"))
        assertEquals("Активна", accountSubscriptionStatusLabel("ACTIVE"))
        assertEquals("Ожидает оплаты", accountSubscriptionStatusLabel("past_due"))
        assertEquals("Отменена", accountSubscriptionStatusLabel("canceled"))
    }

    @Test
    fun deviceBillingStatusesExplainIncludedAndPaidDevices() {
        assertEquals("Оплачено", deviceBillingStatusLabel("active"))
        assertEquals("Включено в тариф", deviceBillingStatusLabel("included"))
        assertEquals("Ожидает оплаты", deviceBillingStatusLabel("past_due"))
    }

    @Test
    fun tariffPurchaseStatusesAreLocalizedAndUnknownValuesRemainVisible() {
        assertEquals("Ожидает активации", tariffPurchaseStatusLabel("pending_activation"))
        assertEquals("Активирован", tariffPurchaseStatusLabel("activated"))
        assertEquals("Отменена", tariffPurchaseStatusLabel("cancelled"))
        assertEquals("custom_state", tariffPurchaseStatusLabel("custom_state"))
        assertEquals("Статус неизвестен", tariffPurchaseStatusLabel(""))
    }
}
