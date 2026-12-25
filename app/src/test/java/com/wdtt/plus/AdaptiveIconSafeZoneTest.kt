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
        ).firstOrNull { it.isFile }
            ?: error("Unable to locate ic_alexhost31_brand.xml from the Gradle test working directory.")

        val document = DocumentBuilderFactory.newInstance()
            .newDocumentBuilder()
            .parse(resource)
        val group = document.getElementsByTagName("group").item(0) as Element
        val scaleX = group.getAttribute("android:scaleX").toFloat()
        val scaleY = group.getAttribute("android:scaleY").toFloat()
        val pivotX = group.getAttribute("android:pivotX").toFloat()
        val pivotY = group.getAttribute("android:pivotY").toFloat()

        assertEquals(0.66f, scaleX, 0.0001f)
        assertEquals(0.66f, scaleY, 0.0001f)
        assertEquals(54f, pivotX, 0.0001f)
        assertEquals(54f, pivotY, 0.0001f)

        // Android's centered adaptive-icon safe circle has a 33dp radius.
        // Check the outer shield vertices after scaling around the viewport center.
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
        val safeRadius = 33.0
        shieldVertices.forEach { (x, y) ->
            val scaledX = pivotX + (x - pivotX) * scaleX
            val scaledY = pivotY + (y - pivotY) * scaleY
            val radius = kotlin.math.hypot(
                (scaledX - pivotX).toDouble(),
                (scaledY - pivotY).toDouble(),
            )
            assertTrue(
                "Shield vertex ($x, $y) exceeds the adaptive safe circle: $radius dp",
                radius <= safeRadius,
            )
        }
    }
}
