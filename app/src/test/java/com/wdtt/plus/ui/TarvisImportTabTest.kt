package com.wdtt.plus.ui

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertThrows
import org.junit.Test
import java.io.ByteArrayInputStream
import java.io.IOException
import java.io.InputStream

class TarvisImportTabTest {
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
