package com.wdtt.plus.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.assertIsNotFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performImeAction
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class AccountLoginKeyboardNavigationTest {
    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    @Test
    fun nextMovesFocusToPasswordAndDoneClearsFocus() {
        composeRule.setContent {
            AccountDashboard(
                actionsExpandedState = mutableStateOf(false),
                projectExpandedState = mutableStateOf(false),
                scrollPosition = mutableIntStateOf(0),
                projectSupportDialogRequest = 0,
                onProjectSupportDialogRequestConsumed = {},
            )
        }

        composeRule.waitUntil(timeoutMillis = 5_000) {
            composeRule.onAllNodesWithText("Логин или электронная почта").fetchSemanticsNodes().isNotEmpty()
        }

        val username = composeRule.onNodeWithText("Логин или электронная почта")
        val password = composeRule.onNodeWithText("Пароль")

        username.performClick()
        username.performImeAction()
        password.assertIsFocused()

        password.performImeAction()
        password.assertIsNotFocused()
    }
}
