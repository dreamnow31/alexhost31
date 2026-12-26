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
    fun standardAndRoundLauncherIconsUseTheInsetAnimeForeground() {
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
