package com.wdtt.plus.ui

import java.io.ByteArrayInputStream
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test

class TarvisImportDocumentReaderTest {
    @Test
    fun boundedReaderReturnsCompleteDocumentBytes() {
        val expected = "резервная копия".toByteArray(Charsets.UTF_8)
        val actual = readBoundedTarvisStream(ByteArrayInputStream(expected))
        try {
            assertArrayEquals(expected, actual)
            assertEquals("резервная копия", decodeTarvisUtf8Strict(actual))
        } finally {
            actual.fill(0)
        }
    }

    @Test
    fun strictDecoderRejectsMalformedUtf8() {
        assertThrows(IllegalArgumentException::class.java) {
            decodeTarvisUtf8Strict(byteArrayOf(0xC3.toByte(), 0x28))
        }
    }

    @Test
    fun boundedReaderRejectsEmptyDocuments() {
        assertThrows(IllegalArgumentException::class.java) {
            readBoundedTarvisStream(ByteArrayInputStream(byteArrayOf()))
        }
    }

    @Test
    fun boundedReaderRejectsDocumentsOverTheSizeLimit() {
        val oversized = ByteArray(24_000_001)
        assertThrows(IllegalArgumentException::class.java) {
            readBoundedTarvisStream(ByteArrayInputStream(oversized))
        }
    }
}
