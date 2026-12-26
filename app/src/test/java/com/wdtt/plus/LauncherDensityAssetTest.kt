package com.wdtt.plus

import java.io.File
import javax.imageio.ImageIO
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class LauncherDensityAssetTest {
    @Test
    fun launcherBitmapsMatchAndroidDensityDimensionsAndRoundMask() {
        val densities = mapOf(
            "mdpi" to 48,
            "hdpi" to 72,
            "xhdpi" to 96,
            "xxhdpi" to 144,
            "xxxhdpi" to 192,
        )

        densities.forEach { (density, expectedSize) ->
            val square = readLauncherBitmap("mipmap-$density/ic_launcher.png")
            val round = readLauncherBitmap("mipmap-$density/ic_launcher_round.png")

            assertEquals("$density square width", expectedSize, square.width)
            assertEquals("$density square height", expectedSize, square.height)
            assertEquals("$density round width", expectedSize, round.width)
            assertEquals("$density round height", expectedSize, round.height)
            assertTrue("$density square icon must contain visible artwork", hasVisiblePixel(square))
            assertTrue("$density round icon must contain visible artwork", hasVisiblePixel(round))
            assertEquals(
                "$density round icon corner must remain transparent for launcher masks",
                0,
                round.getRGB(0, 0) ushr 24,
            )

            listOf(
                0 to 0,
                (expectedSize - 1) to 0,
                0 to (expectedSize - 1),
                (expectedSize - 1) to (expectedSize - 1),
            ).forEach { (x, y) ->
                assertEquals(
                    "$density round icon corner ($x,$y) must remain transparent",
                    0,
                    round.getRGB(x, y) ushr 24,
                )
            }
        }
    }

    private fun hasVisiblePixel(image: java.awt.image.BufferedImage): Boolean =
        image.getRGB(0, 0, image.width, image.height, null, 0, image.width)
            .any { pixel -> pixel ushr 24 != 0 }

    private fun readLauncherBitmap(relativePath: String) =
        ImageIO.read(
            sequenceOf(
                File("src/main/res/$relativePath"),
                File("app/src/main/res/$relativePath"),
            ).firstOrNull { it.isFile }
                ?: error("Unable to locate $relativePath from the Gradle test working directory."),
        ) ?: error("Unable to decode launcher bitmap $relativePath.")
}
