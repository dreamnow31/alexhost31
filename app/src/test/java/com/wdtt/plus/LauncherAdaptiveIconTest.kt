package com.wdtt.plus

import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class LauncherAdaptiveIconTest {
    @Test
    fun adaptiveAndRoundLauncherIconsUseTheSameBrandAssets() {
        val standard = readResourceXml("mipmap-anydpi-v26/ic_launcher.xml")
        val round = readResourceXml("mipmap-anydpi-v26/ic_launcher_round.xml")

        listOf(standard, round).forEach { document ->
            val root = document.documentElement
            assertEquals("adaptive-icon", root.tagName)
            assertEquals(
                "@drawable/ic_launcher_background",
                root.getElementsByTagName("background").item(0).attributes
                    .getNamedItem("http://schemas.android.com/apk/res/android:drawable")?.nodeValue
                    ?: root.getElementsByTagName("background").item(0).attributes
                        .getNamedItem("android:drawable")?.nodeValue,
            )
            assertEquals(
                "@drawable/ic_launcher_anime_foreground",
                root.getElementsByTagName("foreground").item(0).attributes
                    .getNamedItem("http://schemas.android.com/apk/res/android:drawable")?.nodeValue
                    ?: root.getElementsByTagName("foreground").item(0).attributes
                        .getNamedItem("android:drawable")?.nodeValue,
            )
            assertEquals(
                "@drawable/ic_launcher_monochrome",
                root.getElementsByTagName("monochrome").item(0).attributes
                    .getNamedItem("http://schemas.android.com/apk/res/android:drawable")?.nodeValue
                    ?: root.getElementsByTagName("monochrome").item(0).attributes
                        .getNamedItem("android:drawable")?.nodeValue,
            )
        }
    }

    @Test
    fun launcherForegroundWrapperKeepsMaskSafeInsets() {
        val document = readResourceXml("drawable/ic_launcher_anime_foreground.xml")
        val root = document.documentElement
        assertEquals("inset", root.tagName)
        val androidNs = "http://schemas.android.com/apk/res/android"
        assertEquals("22dp", root.getAttributeNS(androidNs, "insetLeft"))
        assertEquals("22dp", root.getAttributeNS(androidNs, "insetTop"))
        assertEquals("22dp", root.getAttributeNS(androidNs, "insetRight"))
        assertEquals("22dp", root.getAttributeNS(androidNs, "insetBottom"))
        assertTrue(root.getElementsByTagName("bitmap").length == 1)
    }

    private fun readResourceXml(relativePath: String) =
        DocumentBuilderFactory.newInstance().apply {
            isNamespaceAware = true
            setFeature("http://apache.org/xml/features/disallow-doctype-decl", true)
            setFeature("http://xml.org/sax/features/external-general-entities", false)
            setFeature("http://xml.org/sax/features/external-parameter-entities", false)
        }.newDocumentBuilder().parse(
            sequenceOf(
                File("src/main/res/$relativePath"),
                File("app/src/main/res/$relativePath"),
            ).firstOrNull { it.isFile }
                ?: error("Unable to locate $relativePath from the Gradle test working directory."),
        )
}
