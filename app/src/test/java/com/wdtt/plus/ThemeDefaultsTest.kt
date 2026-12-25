package com.wdtt.plus

import androidx.compose.ui.graphics.Color
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Test

class ThemeDefaultsTest {
    @Test
    fun freshInstallUsesBrightThemeByDefault() {
        assertEquals("light", DEFAULT_THEME_MODE)
    }

    @Test
    fun freshInstallUsesBrightPaletteByDefault() {
        assertEquals("bright", DEFAULT_THEME_PALETTE)
    }

    @Test
    fun freshInstallKeepsBrandPaletteInsteadOfSystemDynamicColors() {
        assertEquals(false, DEFAULT_DYNAMIC_COLOR)
    }

    @Test
    fun brightPaletteResolvesToBrightLightAndDarkColors() {
        assertEquals(Color(0xFFFF6D00), getAppColorScheme("bright", isDark = false).primary)
        assertEquals(Color(0xFFFFB77D), getAppColorScheme("bright", isDark = true).primary)
    }

    @Test
    fun legacyPalettesRemainDistinctFromBrightPalette() {
        assertNotEquals(
            getAppColorScheme("bright", isDark = false).primary,
            getAppColorScheme("indigo", isDark = false).primary
        )
        assertNotEquals(
            getAppColorScheme("bright", isDark = false).primary,
            getAppColorScheme("espresso", isDark = false).primary
        )
    }
}
