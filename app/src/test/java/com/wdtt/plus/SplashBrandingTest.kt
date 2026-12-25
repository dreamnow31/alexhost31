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
