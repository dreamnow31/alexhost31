package com.wdtt.plus.ui

import org.junit.Assert.assertEquals
import org.junit.Test

class AccountPasswordAccessibilityTest {
    @Test
    fun announcesActionToRevealHiddenPassword() {
        assertEquals("Показать пароль", passwordVisibilityContentDescription(false))
    }

    @Test
    fun announcesActionToHideVisiblePassword() {
        assertEquals("Скрыть пароль", passwordVisibilityContentDescription(true))
    }
}
