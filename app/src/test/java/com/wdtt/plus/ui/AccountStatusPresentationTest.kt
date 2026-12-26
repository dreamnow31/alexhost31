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
        assertEquals("custom_state", accountSubscriptionStatusLabel(" custom_state "))
        assertEquals("Статус неизвестен", accountSubscriptionStatusLabel("   "))
    }

    @Test
    fun deviceBillingStatusesExplainIncludedAndPaidDevices() {
        assertEquals("Активно", deviceBillingStatusLabel("active"))
        assertEquals("Включено в тариф", deviceBillingStatusLabel("included"))
        assertEquals("Ожидает оплаты", deviceBillingStatusLabel("past_due"))
        assertEquals("custom_state", deviceBillingStatusLabel(" custom_state "))
        assertEquals("Статус неизвестен", deviceBillingStatusLabel("   "))
    }

    @Test
    fun devicePlatformsUseReadableNames() {
        assertEquals("Android", accountDevicePlatformLabel("android"))
        assertEquals("Windows", accountDevicePlatformLabel("WINDOWS"))
        assertEquals("iOS", accountDevicePlatformLabel("ios"))
        assertEquals("Другое устройство", accountDevicePlatformLabel("other"))
        assertEquals("custom_platform", accountDevicePlatformLabel(" custom_platform "))
        assertEquals("Устройство", accountDevicePlatformLabel("   "))
    }

    @Test
    fun tariffPurchaseStatusesAreLocalizedAndUnknownValuesRemainVisible() {
        assertEquals("Ожидает активации", tariffPurchaseStatusLabel("pending_activation"))
        assertEquals("Активирован", tariffPurchaseStatusLabel("activated"))
        assertEquals("Отменена", tariffPurchaseStatusLabel("cancelled"))
        assertEquals("custom_state", tariffPurchaseStatusLabel("custom_state"))
        assertEquals("Статус неизвестен", tariffPurchaseStatusLabel(""))
        assertEquals("custom_state", tariffPurchaseStatusLabel(" custom_state "))
        assertEquals("Статус неизвестен", tariffPurchaseStatusLabel("   "))
    }
}
