package com.wdtt.plus

import java.io.File
import javax.imageio.ImageIO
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
    fun standardAndRoundLauncherIconsUseTheAlexHost31AdaptiveForeground() {
        listOf("ic_launcher.xml", "ic_launcher_round.xml").forEach { resourceName ->
            val launcher = parseResource("mipmap-anydpi-v26/$resourceName")
            val background = launcher.getElementsByTagName("background").item(0) as Element
            val foreground = launcher.getElementsByTagName("foreground").item(0) as Element
            val monochrome = launcher.getElementsByTagName("monochrome").item(0) as Element
            assertEquals(
                "$resourceName background",
                "@color/alexhost_splash_background",
                background.getAttribute("android:drawable"),
            )
            assertEquals(
                "$resourceName foreground",
                "@drawable/ic_alexhost31_adaptive",
                foreground.getAttribute("android:drawable"),
            )
            assertEquals(
                "$resourceName monochrome",
                "@drawable/ic_launcher_monochrome",
                monochrome.getAttribute("android:drawable"),
            )
        }

        val foreground = parseResource("drawable/ic_alexhost31_adaptive.xml").documentElement
        assertEquals("vector", foreground.tagName)
    }


    @Test
    fun legacyLauncherFallbackUsesDedicated48DpAlexHost31Vector() {
        listOf("ic_launcher.xml", "ic_launcher_round.xml").forEach { resourceName ->
            val fallback = parseResource("mipmap-anydpi/$resourceName").documentElement
            assertEquals("inset", fallback.tagName)
            assertEquals(
                "$resourceName drawable",
                "@drawable/ic_alexhost31_legacy",
                fallback.getAttribute("android:drawable"),
            )
            listOf(
                "android:insetLeft",
                "android:insetTop",
                "android:insetRight",
                "android:insetBottom",
            ).forEach { attribute ->
                assertEquals("$resourceName $attribute", "0dp", fallback.getAttribute(attribute))
            }
        }

        val legacy = parseResource("drawable/ic_alexhost31_legacy.xml").documentElement
        assertEquals("vector", legacy.tagName)
        assertEquals("48dp", legacy.getAttribute("android:width"))
        assertEquals("48dp", legacy.getAttribute("android:height"))
    }

    @Test
    fun themedLauncherMonochromeUsesTheSafeZoneShieldAndLockSilhouette() {
        val monochrome = parseResource("drawable/ic_launcher_monochrome.xml").documentElement
        assertEquals("vector", monochrome.tagName)
        assertEquals("108dp", monochrome.getAttribute("android:width"))
        assertEquals("108dp", monochrome.getAttribute("android:height"))

        val group = monochrome.getElementsByTagName("group").item(0) as Element
        assertEquals("0.66", group.getAttribute("android:scaleX"))
        assertEquals("0.66", group.getAttribute("android:scaleY"))
        assertEquals("54", group.getAttribute("android:pivotX"))
        assertEquals("54", group.getAttribute("android:pivotY"))

        val paths = monochrome.getElementsByTagName("path")
        assertTrue("Monochrome icon must contain shield and lock artwork", paths.length >= 2)
        (0 until paths.length).forEach { index ->
            val path = paths.item(index) as Element
            assertEquals(
                "Monochrome launcher paths must use the single-color mask",
                "#FFFFFFFF",
                path.getAttribute("android:fillColor"),
            )
        }
    }

    @Test
    fun densityLauncherBitmapsHaveExpectedDimensionsAndVisibleArtwork() {
        val expectedSizes = mapOf(
            "mdpi" to 48,
            "hdpi" to 72,
            "xhdpi" to 96,
            "xxhdpi" to 144,
            "xxxhdpi" to 192,
        )
        expectedSizes.forEach { (density, size) ->
            listOf("ic_launcher.png", "ic_launcher_round.png").forEach { fileName ->
                val file = File("src/main/res/mipmap-$density/$fileName").let { candidate ->
                    if (candidate.isFile) candidate else File("app/src/main/res/mipmap-$density/$fileName")
                }
                assertTrue("$density/$fileName must exist", file.isFile)
                val bitmap = ImageIO.read(file)
                assertTrue("$density/$fileName must be a readable PNG", bitmap != null)
                assertEquals("$density/$fileName width", size, bitmap.width)
                assertEquals("$density/$fileName height", size, bitmap.height)
                val hasVisiblePixel = (0 until bitmap.height).any { y ->
                    (0 until bitmap.width).any { x -> (bitmap.getRGB(x, y) ushr 24) != 0 }
                }
                assertTrue("$density/$fileName must contain visible artwork", hasVisiblePixel)
            }
        }

        val storeIcon = File("src/main/ic_launcher-playstore.png").let { candidate ->
            if (candidate.isFile) candidate else File("app/src/main/ic_launcher-playstore.png")
        }
        assertTrue("Play Store artwork must exist", storeIcon.isFile)
        val storeBitmap = ImageIO.read(storeIcon)
        assertTrue("Play Store artwork must be a readable PNG", storeBitmap != null)
        assertEquals("Play Store artwork width", 512, storeBitmap.width)
        assertEquals("Play Store artwork height", 512, storeBitmap.height)
    }

    @Test
    fun adaptiveLauncherBackgroundColorIsDefined() {
        val launcher = parseResource("mipmap-anydpi-v26/ic_launcher.xml")
        val background = launcher.getElementsByTagName("background").item(0) as Element
        val backgroundReference = background.getAttribute("android:drawable")
        assertEquals("@color/alexhost_splash_background", backgroundReference)

        val colors = parseResource("values/colors.xml")
        val entries = colors.getElementsByTagName("color")
        val defined = (0 until entries.length).any { index ->
            val entry = entries.item(index) as Element
            entry.getAttribute("name") == "alexhost_splash_background" &&
                entry.textContent.trim().isNotEmpty()
        }
        assertTrue("Adaptive launcher background color must be defined", defined)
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
