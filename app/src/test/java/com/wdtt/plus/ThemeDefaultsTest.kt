package com.wdtt.plus

import com.wdtt.plus.ui.paletteDisplayName

import androidx.compose.ui.graphics.Color
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.datastore.preferences.core.booleanPreferencesKey
import androidx.datastore.preferences.core.mutablePreferencesOf
import androidx.datastore.preferences.core.stringPreferencesKey
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.json.JSONObject
import org.junit.Test

class ThemeDefaultsTest {
    @Test
    fun unknownPaletteNamesFallBackToTheStandardColorSchemeInBothModes() {
        listOf(false, true).forEach { isDark ->
            assertEquals(
                getAppColorScheme("indigo", isDark).primary,
                getAppColorScheme("custom-palette", isDark).primary,
            )
            assertEquals(
                getAppColorScheme("indigo", isDark).surface,
                getAppColorScheme("custom-palette", isDark).surface,
            )
        }
    }

    @Test
    fun packageInstallTimestampDetectionDistinguishesFreshAndUpdatedInstalls() {
        org.junit.Assert.assertFalse(SettingsStore.packageInfoIndicatesExistingInstall(1_000L, 1_000L))
        org.junit.Assert.assertTrue(SettingsStore.packageInfoIndicatesExistingInstall(1_000L, 2_000L))
    }

    @Test
    fun dynamicColorSelectionUsesMatchingLightAndDarkSystemSchemes() {
        val light = lightColorScheme(primary = Color(0xFF123456))
        val dark = darkColorScheme(primary = Color(0xFF654321))

        assertEquals(light, selectDynamicColorScheme(isDark = false, lightScheme = light, darkScheme = dark))
        assertEquals(dark, selectDynamicColorScheme(isDark = true, lightScheme = light, darkScheme = dark))
    }

    @Test
    fun freshInstallUsesLightBrightAlexHost31ThemeByDefault() {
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
    fun animeAeroPaletteResolvesToNeonBlueLightAndDarkColors() {
        assertEquals(Color(0xFF075985), getAppColorScheme("anime-aero", isDark = false).primary)
        assertEquals(Color(0xFF1685FF), getAppColorScheme("anime-aero", isDark = true).primary)
    }

    @Test
    fun forestPaletteUsesDistinctGreenAccentsInBothModes() {
        assertEquals(Color(0xFF2E6B45), getAppColorScheme("forest", isDark = false).primary)
        assertEquals(Color(0xFF9BD4A8), getAppColorScheme("forest", isDark = true).primary)
    }

    @Test
    fun standardAndAlternativePalettesRemainDistinctFromAnimeAero() {
        assertEquals(Color(0xFF5B588D), getAppColorScheme("indigo", isDark = false).primary)
        listOf("bright", "indigo", "forest", "espresso").forEach { palette ->
            assertNotEquals(
                "$palette must remain distinct from Anime Aero",
                getAppColorScheme("anime-aero", isDark = false).primary,
                getAppColorScheme(palette, isDark = false).primary,
            )
        }
    }

    @Test
    fun allSelectablePalettesMeetNonTextContrastForControlOutlines() {
        listOf("anime-aero", "bright", "indigo", "forest", "espresso").forEach { palette ->
            listOf(false, true).forEach { isDark ->
                val scheme = getAppColorScheme(palette, isDark)
                val foregroundLuminance = relativeLuminance(scheme.outline)
                val backgroundLuminance = relativeLuminance(scheme.surface)
                val lighter = maxOf(foregroundLuminance, backgroundLuminance)
                val darker = minOf(foregroundLuminance, backgroundLuminance)
                val ratio = (lighter + 0.05) / (darker + 0.05)
                org.junit.Assert.assertTrue(
                    "$palette outline contrast in dark=$isDark is $ratio; expected at least 3:1",
                    ratio >= 3.0,
                )
            }
        }
    }

    @Test
    fun allSelectablePalettesMeetWcagAaTextAndActionContrast() {
        listOf("anime-aero", "bright", "indigo", "forest", "espresso").forEach { palette ->
            listOf(false, true).forEach { isDark ->
                val scheme = getAppColorScheme(palette, isDark)
                assertAaContrast("$palette primary", scheme.onPrimary, scheme.primary)
                assertAaContrast("$palette secondary", scheme.onSecondary, scheme.secondary)
                assertAaContrast("$palette tertiary", scheme.onTertiary, scheme.tertiary)
                assertAaContrast("$palette primary container", scheme.onPrimaryContainer, scheme.primaryContainer)
                assertAaContrast("$palette secondary container", scheme.onSecondaryContainer, scheme.secondaryContainer)
                assertAaContrast("$palette tertiary container", scheme.onTertiaryContainer, scheme.tertiaryContainer)
                assertAaContrast("$palette background", scheme.onBackground, scheme.background)
                assertAaContrast("$palette surface", scheme.onSurface, scheme.surface)
                assertAaContrast("$palette surface variant", scheme.onSurfaceVariant, scheme.surfaceVariant)
            }
        }
    }

    private fun assertAaContrast(label: String, foreground: Color, background: Color) {
        val foregroundLuminance = relativeLuminance(foreground)
        val backgroundLuminance = relativeLuminance(background)
        val lighter = maxOf(foregroundLuminance, backgroundLuminance)
        val darker = minOf(foregroundLuminance, backgroundLuminance)
        val ratio = (lighter + 0.05) / (darker + 0.05)
        org.junit.Assert.assertTrue(
            "$label contrast ratio $ratio is below WCAG AA 4.5:1",
            ratio >= 4.5,
        )
    }

    private fun relativeLuminance(color: Color): Double {
        fun linear(channel: Float): Double {
            val value = channel.toDouble()
            return if (value <= 0.04045) value / 12.92
            else Math.pow((value + 0.055) / 1.055, 2.4)
        }
        return 0.2126 * linear(color.red) +
            0.7152 * linear(color.green) +
            0.0722 * linear(color.blue)
    }

    @Test
    fun existingInstallWithoutSavedThemeKeepsLegacyAppearance() {
        val defaults = resolveThemePreferenceDefaults(
            isExistingInstall = true,
            supportsDynamicColor = true,
        )
        assertEquals("system", defaults.mode)
        assertEquals("indigo", defaults.palette)
        assertEquals(true, defaults.dynamicColor)
    }

    @Test
    fun existingInstallWithoutAndroidDynamicColorsKeepsLegacyModeAndPalette() {
        val defaults = resolveThemePreferenceDefaults(
            isExistingInstall = true,
            supportsDynamicColor = false,
        )
        assertEquals("system", defaults.mode)
        assertEquals("indigo", defaults.palette)
        assertEquals(false, defaults.dynamicColor)
    }

    @Test
    fun freshInstallUsesBrightPaletteWithoutSystemDynamicColors() {
        val defaults = resolveThemePreferenceDefaults(
            isExistingInstall = false,
            supportsDynamicColor = true,
        )
        assertEquals("light", defaults.mode)
        assertEquals("bright", defaults.palette)
        assertEquals(false, defaults.dynamicColor)
    }

    @Test
    fun brightPaletteUsesItsBrandAccentsInBothAppearanceModes() {
        assertEquals(Color(0xFFBF4A00), getAppColorScheme("bright", isDark = false).primary)
        assertEquals(Color(0xFFFFB77D), getAppColorScheme("bright", isDark = true).primary)
        assertEquals(Color(0xFF00796B), getAppColorScheme("bright", isDark = false).secondary)
        assertEquals(Color(0xFF80CBC4), getAppColorScheme("bright", isDark = true).secondary)
    }

    @Test
    fun themeMigrationMarksDefaultsAndNeverReappliesAfterUserChanges() {
        val prefs = mutablePreferencesOf()
        SettingsStore.initializeThemePreferenceDefaults(
            prefs,
            resolveThemePreferenceDefaults(isExistingInstall = false, supportsDynamicColor = true),
        )
        assertEquals(true, prefs[booleanPreferencesKey("theme_defaults_initialized")])

        prefs[stringPreferencesKey("theme_palette")] = "forest"
        SettingsStore.initializeThemePreferenceDefaults(
            prefs,
            resolveThemePreferenceDefaults(isExistingInstall = true, supportsDynamicColor = true),
        )
        assertEquals("forest", prefs[stringPreferencesKey("theme_palette")])
        assertEquals("light", prefs[stringPreferencesKey("theme_mode")])
    }

    @Test
    fun themeMigrationFillsOnlyMissingValuesAndPreservesSavedUserChoice() {
        val prefs = mutablePreferencesOf(
            stringPreferencesKey("theme_mode") to "dark",
            stringPreferencesKey("theme_palette") to "forest",
            booleanPreferencesKey("is_dynamic_color") to false,
        )
        SettingsStore.initializeThemePreferenceDefaults(
            prefs,
            resolveThemePreferenceDefaults(isExistingInstall = false, supportsDynamicColor = true),
        )
        val values = prefs.asMap().entries.associate { it.key.name to it.value }
        assertEquals("dark", values["theme_mode"])
        assertEquals("forest", values["theme_palette"])
        assertEquals(false, values["is_dynamic_color"])
    }

    @Test
    fun themeMigrationRestoresLegacyDefaultsForExistingInstallWithoutPreferences() {
        val prefs = mutablePreferencesOf()
        SettingsStore.initializeThemePreferenceDefaults(
            prefs,
            resolveThemePreferenceDefaults(isExistingInstall = true, supportsDynamicColor = true),
        )
        val values = prefs.asMap().entries.associate { it.key.name to it.value }
        assertEquals("system", values["theme_mode"])
        assertEquals("indigo", values["theme_palette"])
        assertEquals(true, values["is_dynamic_color"])
    }

    @Test
    fun themeMigrationUsesBrightDefaultsForFreshInstallWithoutPreferences() {
        val prefs = mutablePreferencesOf()
        SettingsStore.initializeThemePreferenceDefaults(
            prefs,
            resolveThemePreferenceDefaults(isExistingInstall = false, supportsDynamicColor = true),
        )
        val values = prefs.asMap().entries.associate { it.key.name to it.value }
        assertEquals("light", values["theme_mode"])
        assertEquals("bright", values["theme_palette"])
        assertEquals(false, values["is_dynamic_color"])
    }
    @Test
    fun standardPaletteHasAnExplicitVisibleName() {
        assertEquals("Стандартная", paletteDisplayName("indigo"))
    }

    @Test
    fun animeAeroPaletteHasAnExplicitVisibleName() {
        assertEquals("Anime Aero", paletteDisplayName("anime-aero"))
    }

    @Test
    fun unknownPaletteNameRemainsReadable() {
        assertEquals("custom-palette", paletteDisplayName("custom-palette"))
    }
    @Test
    fun legacySettingsBackupWithoutThemeFieldsPreservesCurrentTheme() {
        val imported = parseImportedThemeSettings(JSONObject().put("format", "wdtt-plus-admin-settings"))
        assertNull(imported.mode)
        assertNull(imported.dynamicColor)
        assertNull(imported.palette)
    }

    @Test
    fun importedThemeFieldsAcceptOnlyKnownValuesAndRealBooleans() {
        val imported = parseImportedThemeSettings(
            JSONObject()
                .put("themeMode", "light")
                .put("dynamicColor", true)
                .put("themePalette", "indigo"),
        )
        assertEquals("light", imported.mode)
        assertEquals(true, imported.dynamicColor)
        assertEquals("indigo", imported.palette)
    }

    @Test
    fun unknownThemeValuesAreIgnoredInsteadOfReplacingTheCurrentChoice() {
        val imported = parseImportedThemeSettings(
            JSONObject()
                .put("themeMode", "future-mode")
                .put("dynamicColor", false)
                .put("themePalette", "future-palette"),
        )
        assertNull(imported.mode)
        assertEquals(false, imported.dynamicColor)
        assertNull(imported.palette)
    }

    @Test
    fun malformedImportedThemeTypesAreRejectedBeforeSettingsMutation() {
        assertThrows(IllegalArgumentException::class.java) {
            parseImportedThemeSettings(JSONObject().put("themeMode", true))
        }
        assertThrows(IllegalArgumentException::class.java) {
            parseImportedThemeSettings(JSONObject().put("dynamicColor", "true"))
        }
    }
}
