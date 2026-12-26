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
        assertEquals("Активно", deviceBillingStatusLabel("active"))
        assertEquals("Включено в тариф", deviceBillingStatusLabel("included"))
        assertEquals("Ожидает оплаты", deviceBillingStatusLabel("past_due"))
    }

    @Test
    fun devicePlatformsUseReadableNames() {
        assertEquals("Android", accountDevicePlatformLabel("android"))
        assertEquals("Windows", accountDevicePlatformLabel("WINDOWS"))
        assertEquals("iOS", accountDevicePlatformLabel("ios"))
        assertEquals("Другое устройство", accountDevicePlatformLabel("other"))
    }

    @Test
    fun deviceRevocationPromptNamesTheTargetAndExplainsAccessImpact() {
        val message = deviceRevocationConfirmationMessage("Мой телефон")
        assertEquals(true, message.contains("«Мой телефон»"))
        assertEquals(true, message.contains("потеряет доступ к аккаунту и VPN"))
        assertEquals(true, message.contains("не удаляет сам аккаунт"))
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
