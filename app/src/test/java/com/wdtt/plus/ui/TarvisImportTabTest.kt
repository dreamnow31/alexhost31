package com.wdtt.plus.ui

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.assertThrows
import org.junit.Test
import java.io.ByteArrayInputStream
import java.io.IOException
import java.io.InputStream

class TarvisImportTabTest {
    @Test
    fun formatsTrafficValuesWithReadablePrecision() {
        assertEquals("1.50 GB", formatImportBytes(1_500_000_000L))
        assertEquals("1.50 MB", formatImportBytes(1_500_000L))
        assertEquals("999 B", formatImportBytes(999L))
    }

    @Test
    fun formatsMissingAndPresentExpiryValues() {
        assertEquals("не указано", formatImportExpiry(null))
        assertTrue(formatImportExpiry(1_800_000_000L).isNotBlank())
    }

    @Test
    fun encryptedDocumentUtf8MustBeStrictAndPreserveUnicode() {
        val valid = """{"label":"Резервная копия 🐈"}""".toByteArray(Charsets.UTF_8)
        assertEquals("""{"label":"Резервная копия 🐈"}""", decodeTarvisUtf8Strict(valid))
        assertThrows(IllegalArgumentException::class.java) {
            decodeTarvisUtf8Strict(byteArrayOf(0x7B, 0x22, 0x78, 0x22, 0x3A, 0x22, 0xC3.toByte(), 0x28, 0x22, 0x7D))
        }
    }

    @Test
    fun boundedReaderAcceptsNonEmptyDocumentWithinLimit() {
        val expected = ByteArray(64 * 1024) { (it % 251).toByte() }
        assertArrayEquals(expected, readBoundedTarvisStream(ByteArrayInputStream(expected)))
    }

    @Test
    fun boundedReaderRejectsEmptyAndOversizedDocuments() {
        assertThrows(IllegalArgumentException::class.java) {
            readBoundedTarvisStream(ByteArrayInputStream(ByteArray(0)))
        }
        assertThrows(IllegalArgumentException::class.java) {
            readBoundedTarvisStream(ByteArrayInputStream(ByteArray(24_000_001)))
        }
    }

    @Test
    fun boundedReaderPropagatesStreamFailureAfterCleanup() {
        val broken = object : InputStream() {
            private var delivered = false
            override fun read(): Int {
                if (!delivered) {
                    delivered = true
                    return 0x41
                }
                throw IOException("simulated provider read failure")
            }
        }
        assertThrows(IOException::class.java) { readBoundedTarvisStream(broken) }
    }
}
