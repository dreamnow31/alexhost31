package com.wdtt.plus

import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class LauncherAdaptiveIconTest {
    @Test
    fun adaptiveAndRoundLauncherIconsUseTheSameAlexHost31BrandAssets() {
        val standard = readResourceXml("mipmap-anydpi-v26/ic_launcher.xml")
        val round = readResourceXml("mipmap-anydpi-v26/ic_launcher_round.xml")

        listOf(standard, round).forEach { document ->
            val root = document.documentElement
            assertEquals("adaptive-icon", root.tagName)
            assertEquals(
                "@color/alexhost_splash_background",
                root.getElementsByTagName("background").item(0).attributes
                    .getNamedItem("android:drawable")?.nodeValue,
            )
            assertEquals(
                "@drawable/ic_alexhost31_adaptive",
                root.getElementsByTagName("foreground").item(0).attributes
                    .getNamedItem("android:drawable")?.nodeValue,
            )
            assertEquals(
                "@drawable/ic_launcher_monochrome",
                root.getElementsByTagName("monochrome").item(0).attributes
                    .getNamedItem("android:drawable")?.nodeValue,
            )
        }
    }

    @Test
    fun brandedForegroundAndMonochromeStayInsideTheAdaptiveMaskSafeZone() {
        val androidNs = "http://schemas.android.com/apk/res/android"
        val foreground = readResourceXml("drawable/ic_alexhost31_adaptive.xml")
        assertEquals("vector", foreground.documentElement.tagName)
        val foregroundGroup = foreground.getElementsByTagName("group").item(0)
        assertEquals("0.66", foregroundGroup.attributes.getNamedItemNS(androidNs, "scaleX")?.nodeValue)
        assertEquals("0.66", foregroundGroup.attributes.getNamedItemNS(androidNs, "scaleY")?.nodeValue)
        assertEquals("54", foregroundGroup.attributes.getNamedItemNS(androidNs, "pivotX")?.nodeValue)
        assertEquals("54", foregroundGroup.attributes.getNamedItemNS(androidNs, "pivotY")?.nodeValue)

        val monochrome = readResourceXml("drawable/ic_launcher_monochrome.xml")
        val monochromeGroup = monochrome.getElementsByTagName("group").item(0)
        assertEquals("0.66", monochromeGroup.attributes.getNamedItemNS(androidNs, "scaleX")?.nodeValue)
        assertEquals("0.66", monochromeGroup.attributes.getNamedItemNS(androidNs, "scaleY")?.nodeValue)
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
