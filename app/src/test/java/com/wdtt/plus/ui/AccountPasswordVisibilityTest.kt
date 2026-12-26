package com.wdtt.plus.ui

import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import org.junit.Assert.assertEquals
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

class AccountPasswordVisibilityTest {
    @Test
    fun passwordIsMaskedUnlessUserExplicitlyRevealsIt() {
        assertTrue(accountPasswordVisualTransformation(false) is PasswordVisualTransformation)
        assertSame(VisualTransformation.None, accountPasswordVisualTransformation(true))
    }

    @Test
    fun toggleLabelDescribesTheNextAction() {
        assertEquals("Показать пароль", accountPasswordToggleLabel(false))
        assertEquals("Скрыть пароль", accountPasswordToggleLabel(true))
    }
}
