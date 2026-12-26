package com.wdtt.plus

import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.w3c.dom.Element

class AdaptiveIconSafeZoneTest {
    @Test
    fun launcherMarksRemainInsideCenteredAdaptiveIconSafeZone() {
        val resources = listOf(
            "ic_alexhost31_brand.xml",
            "ic_alexhost31_adaptive.xml",
            "ic_alexhost31_legacy.xml",
            "ic_launcher_monochrome.xml",
        )
        val shieldVertices = listOf(
            54f to 8f,
            17f to 22f,
            91f to 22f,
            91f to 51f,
            91f to 75f,
            76f to 93f,
            54f to 101f,
            32f to 93f,
            17f to 75f,
            17f to 51f,
        )
        // Android's centered adaptive-icon safe circle has a 33dp radius.
        val safeRadius = 33.0

        resources.forEach { resourceName ->
            val resource = sequenceOf(
                File("src/main/res/drawable/$resourceName"),
                File("app/src/main/res/drawable/$resourceName"),
            ).firstOrNull { it.isFile }
                ?: error("Unable to locate $resourceName from the Gradle test working directory.")

            val document = DocumentBuilderFactory.newInstance()
                .newDocumentBuilder()
                .parse(resource)
            val group = document.getElementsByTagName("group").item(0) as Element
            val scaleX = group.getAttribute("android:scaleX").toFloat()
            val scaleY = group.getAttribute("android:scaleY").toFloat()
            val pivotX = group.getAttribute("android:pivotX").toFloat()
            val pivotY = group.getAttribute("android:pivotY").toFloat()

            assertEquals("$resourceName scaleX", 0.66f, scaleX, 0.0001f)
            assertEquals("$resourceName scaleY", 0.66f, scaleY, 0.0001f)
            assertEquals("$resourceName pivotX", 54f, pivotX, 0.0001f)
            assertEquals("$resourceName pivotY", 54f, pivotY, 0.0001f)

            shieldVertices.forEach { (x, y) ->
                val scaledX = pivotX + (x - pivotX) * scaleX
                val scaledY = pivotY + (y - pivotY) * scaleY
                val radius = kotlin.math.hypot(
                    (scaledX - pivotX).toDouble(),
                    (scaledY - pivotY).toDouble(),
                )
                assertTrue(
                    "$resourceName shield vertex ($x, $y) exceeds the adaptive safe circle: $radius dp",
                    radius <= safeRadius,
                )
            }
        }
    }

    @Test
    fun launcherVariantsReferenceTheSafeZoneBrandAndMonochromeAssets() {
        listOf("ic_launcher.xml", "ic_launcher_round.xml").forEach { resourceName ->
            val resource = sequenceOf(
                File("src/main/res/mipmap-anydpi-v26/$resourceName"),
                File("app/src/main/res/mipmap-anydpi-v26/$resourceName"),
            ).firstOrNull { it.isFile }
                ?: error("Unable to locate $resourceName from the Gradle test working directory.")

            val document = DocumentBuilderFactory.newInstance()
                .newDocumentBuilder()
                .parse(resource)
            val root = document.documentElement
            val foreground = root.getElementsByTagName("foreground").item(0) as Element
            val monochrome = root.getElementsByTagName("monochrome").item(0) as Element

            assertEquals(
                "$resourceName foreground",
                "@drawable/ic_alexhost31_adaptive",
                foreground.getAttribute("android:drawable"),
            )
            val foregroundResource = sequenceOf(
                File("src/main/res/drawable/ic_alexhost31_adaptive.xml"),
                File("app/src/main/res/drawable/ic_alexhost31_adaptive.xml"),
            ).firstOrNull { it.isFile }
                ?: error("Unable to locate the AlexHost31 adaptive foreground resource.")
            val foregroundDocument = DocumentBuilderFactory.newInstance()
                .newDocumentBuilder()
                .parse(foregroundResource)
            assertEquals("vector", foregroundDocument.documentElement.tagName)
            assertEquals(
                "$resourceName background",
                "@color/alexhost_splash_background",
                (root.getElementsByTagName("background").item(0) as Element)
                    .getAttribute("android:drawable"),
            )
            assertEquals(
                "$resourceName monochrome",
                "@drawable/ic_launcher_monochrome",
                monochrome.getAttribute("android:drawable"),
            )
        }
    }

    @Test
    fun legacyLauncherVariantsUseTheDedicated48DpShieldVector() {
        listOf("ic_launcher.xml", "ic_launcher_round.xml").forEach { resourceName ->
            val resource = sequenceOf(
                File("src/main/res/mipmap-anydpi/$resourceName"),
                File("app/src/main/res/mipmap-anydpi/$resourceName"),
            ).firstOrNull { it.isFile }
                ?: error("Unable to locate legacy $resourceName from the Gradle test working directory.")
            val document = DocumentBuilderFactory.newInstance()
                .newDocumentBuilder()
                .parse(resource)
            val root = document.documentElement
            assertEquals("inset", root.tagName)
            assertEquals("@drawable/ic_alexhost31_legacy", root.getAttribute("android:drawable"))
            listOf("Left", "Top", "Right", "Bottom").forEach { side ->
                assertEquals("0dp", root.getAttribute("android:inset$side"))
            }
        }
        val legacyVector = sequenceOf(
            File("src/main/res/drawable/ic_alexhost31_legacy.xml"),
            File("app/src/main/res/drawable/ic_alexhost31_legacy.xml"),
        ).firstOrNull { it.isFile }
            ?: error("Unable to locate the legacy AlexHost31 vector.")
        val document = DocumentBuilderFactory.newInstance()
            .newDocumentBuilder()
            .parse(legacyVector)
        assertEquals("48dp", document.documentElement.getAttribute("android:width"))
        assertEquals("48dp", document.documentElement.getAttribute("android:height"))
    }

}
