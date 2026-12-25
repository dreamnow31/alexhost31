package com.wdtt.plus

import org.junit.Assert.assertEquals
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
}
