package com.wdtt.plus

import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.w3c.dom.Element

class AdaptiveIconSafeZoneTest {
    @Test
    fun brandMarkRemainsInsideCenteredAdaptiveIconSafeZone() {
        val resource = sequenceOf(
            File("src/main/res/drawable/ic_alexhost31_brand.xml"),
            File("app/src/main/res/drawable/ic_alexhost31_brand.xml"),
        ).firstOrNull(File::isFile)
            ?: error("Unable to locate ic_alexhost31_brand.xml from the Gradle test working directory.")

        val document = DocumentBuilderFactory.newInstance()
            .newDocumentBuilder()
            .parse(resource)
        val group = document.getElementsByTagName("group").item(0) as Element
        val scaleX = group.getAttribute("android:scaleX").toFloat()
        val scaleY = group.getAttribute("android:scaleY").toFloat()
        val pivotX = group.getAttribute("android:pivotX").toFloat()
        val pivotY = group.getAttribute("android:pivotY").toFloat()

        assertEquals(0.70f, scaleX, 0.0001f)
        assertEquals(0.70f, scaleY, 0.0001f)
        assertEquals(54f, pivotX, 0.0001f)
        assertEquals(54f, pivotY, 0.0001f)

        // The shield path spans 8..101 in the 108-unit viewport.
        // Android's centered 66dp safe zone spans 21..87 on each axis.
        val safeMin = 21f
        val safeMax = 87f
        val artworkMin = pivotX + (8f - pivotX) * scaleX
        val artworkMax = pivotX + (101f - pivotX) * scaleX

        assertTrue("Artwork starts outside the safe zone: $artworkMin", artworkMin >= safeMin)
        assertTrue("Artwork ends outside the safe zone: $artworkMax", artworkMax <= safeMax)
    }
}
