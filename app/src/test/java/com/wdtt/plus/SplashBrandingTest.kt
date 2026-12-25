package com.wdtt.plus

import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.w3c.dom.Element

class SplashBrandingTest {
    @Test
    fun legacyAndAndroid12SplashUseTheCurrentLauncherIcon() {
        val legacySplash = parseResource("drawable/splash_legacy.xml")
        val legacyItems = legacySplash.getElementsByTagName("item")
        val usesLauncherIcon = (0 until legacyItems.length).any { index ->
            val item = legacyItems.item(index) as Element
            item.getAttribute("android:drawable") == "@mipmap/ic_launcher"
        }
        assertTrue("Legacy splash must display the current adaptive launcher icon", usesLauncherIcon)

        val modernTheme = parseResource("values-v31/themes.xml")
        val splashBackground = modernTheme.getElementsByTagName("item")
        val items = (0 until splashBackground.length).map { splashBackground.item(it) as Element }
            .associate { it.getAttribute("name") to it.textContent.trim() }

        assertEquals(
            "@color/alexhost_splash_background",
            items["android:windowSplashScreenBackground"],
        )
        assertEquals(
            "@mipmap/ic_launcher",
            items["android:windowSplashScreenAnimatedIcon"],
        )
    }


    @Test
    fun standardAndRoundLauncherIconsUseTheInsetAnimeForeground() {
        listOf("ic_launcher.xml", "ic_launcher_round.xml").forEach { resourceName ->
            val launcher = parseResource("mipmap-anydpi-v26/$resourceName")
            val background = launcher.getElementsByTagName("background").item(0) as Element
            val foreground = launcher.getElementsByTagName("foreground").item(0) as Element
            val monochrome = launcher.getElementsByTagName("monochrome").item(0) as Element
            assertEquals(
                "$resourceName background",
                "@drawable/ic_launcher_background",
                background.getAttribute("android:drawable"),
            )
            assertEquals(
                "$resourceName foreground",
                "@drawable/ic_launcher_anime_foreground",
                foreground.getAttribute("android:drawable"),
            )
            assertEquals(
                "$resourceName monochrome",
                "@drawable/ic_launcher_monochrome",
                monochrome.getAttribute("android:drawable"),
            )
        }

        val animeForeground = parseResource("drawable/ic_launcher_anime_foreground.xml")
            .documentElement
        listOf("android:insetLeft", "android:insetTop", "android:insetRight", "android:insetBottom")
            .forEach { attribute ->
                assertEquals(
                    "$attribute keeps the artwork in the adaptive safe area",
                    "22dp",
                    animeForeground.getAttribute(attribute),
                )
            }
        val bitmap = animeForeground.getElementsByTagName("bitmap").item(0) as Element
        assertEquals("@drawable/ic_alexhost31_anime_brand", bitmap.getAttribute("android:src"))
        assertEquals("fill", bitmap.getAttribute("android:gravity"))
    }


    @Test
    fun legacyLauncherFallbackUsesInsetAlexHost31AnimeArtwork() {
        listOf("ic_launcher.xml", "ic_launcher_round.xml").forEach { resourceName ->
            val fallback = parseResource("mipmap-anydpi/$resourceName").documentElement
            listOf(
                "android:insetLeft",
                "android:insetTop",
                "android:insetRight",
                "android:insetBottom",
            ).forEach { attribute ->
                assertEquals(
                    "$resourceName $attribute",
                    "22dp",
                    fallback.getAttribute(attribute),
                )
            }
            val bitmap = fallback.getElementsByTagName("bitmap").item(0) as Element
            assertEquals(
                "$resourceName bitmap source",
                "@drawable/ic_alexhost31_anime_brand",
                bitmap.getAttribute("android:src"),
            )
            assertEquals(
                "$resourceName bitmap gravity",
                "fill",
                bitmap.getAttribute("android:gravity"),
            )
        }
    }

    private fun parseResource(relativePath: String) = DocumentBuilderFactory.newInstance()
        .newDocumentBuilder()
        .parse(
            sequenceOf(
                File("src/main/res/$relativePath"),
                File("app/src/main/res/$relativePath"),
            ).firstOrNull { it.isFile }
                ?: error("Unable to locate $relativePath from the Gradle test working directory."),
        )
}
