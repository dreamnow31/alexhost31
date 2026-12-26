package com.wdtt.plus.account

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.fail
import org.junit.Test
import java.io.ByteArrayInputStream
import java.io.IOException
import java.io.InputStream

class WdttOfflineBackupDocumentTest {
    @Test
    fun readsDocumentWhenProviderLengthIsUnknown() {
        val expected = "encrypted backup".toByteArray()
        val actual = readBoundedWdttOfflineDocument(ByteArrayInputStream(expected))
        assertArrayEquals(expected, actual)
        actual.fill(0)
    }

    @Test
    fun rejectsProviderAdvertisedOversizedDocumentBeforeReading() {
        val input = object : InputStream() {
            override fun read(): Int = throw AssertionError("oversized document must be rejected before reading")
        }
        try {
            readBoundedWdttOfflineDocument(input, MAX_WDTT_OFFLINE_DOCUMENT_BYTES.toLong() + 1L)
            fail("oversized declared document must be rejected")
        } catch (_: IOException) {
            // Expected.
        }
    }

    @Test
    fun rejectsInvalidNegativeProviderLength() {
        try {
            readBoundedWdttOfflineDocument(ByteArrayInputStream(byteArrayOf(1)), -2L)
            fail("only -1 may represent an unknown provider length")
        } catch (_: IOException) {
            // Expected.
        }
    }

    @Test
    fun enforcesLimitWhenProviderUnderReportsDocumentLength() {
        val oversized = ByteArray(MAX_WDTT_OFFLINE_DOCUMENT_BYTES + 1)
        try {
            readBoundedWdttOfflineDocument(
                ByteArrayInputStream(oversized),
                declaredLength = 1L,
            )
            fail("actual streamed size must be checked even when provider under-reports")
        } catch (_: IOException) {
            // Expected.
        } finally {
            oversized.fill(0)
        }
    }

    @Test
    fun acceptsExactAdvertisedMaximumSize() {
        val payload = ByteArray(MAX_WDTT_OFFLINE_DOCUMENT_BYTES) { 3 }
        val actual = readBoundedWdttOfflineDocument(
            ByteArrayInputStream(payload),
            declaredLength = MAX_WDTT_OFFLINE_DOCUMENT_BYTES.toLong(),
        )
        assertEquals(payload.size, actual.size)
        actual.fill(0)
        payload.fill(0)
    }

    @Test
    fun enforcesLimitAgainstActualBytesWhenProviderLengthIsUnknown() {
        val oversized = ByteArray(MAX_WDTT_OFFLINE_DOCUMENT_BYTES + 1)
        try {
            readBoundedWdttOfflineDocument(ByteArrayInputStream(oversized))
            fail("oversized stream must be rejected")
        } catch (_: IOException) {
            // Expected.
        } finally {
            oversized.fill(0)
        }
    }

    @Test
    fun handlesZeroProgressReadWithoutLooping() {
        val payload = "backup".toByteArray()
        val input = object : InputStream() {
            private var first = true
            private val delegate = ByteArrayInputStream(payload)

            override fun read(buffer: ByteArray, offset: Int, length: Int): Int {
                if (first) {
                    first = false
                    return 0
                }
                return delegate.read(buffer, offset, length)
            }

            override fun read(): Int = delegate.read()
        }
        val actual = readBoundedWdttOfflineDocument(input, -1L)
        assertArrayEquals(payload, actual)
        actual.fill(0)
    }

    @Test
    fun rejectsEmptyDocument() {
        try {
            readBoundedWdttOfflineDocument(ByteArrayInputStream(ByteArray(0)))
            fail("empty document must be rejected")
        } catch (_: IOException) {
            // Expected.
        }
    }

    @Test
    fun acceptsExactMaximumSize() {
        val payload = ByteArray(MAX_WDTT_OFFLINE_DOCUMENT_BYTES) { 7 }
        val actual = readBoundedWdttOfflineDocument(ByteArrayInputStream(payload))
        assertEquals(payload.size, actual.size)
        actual.fill(0)
        payload.fill(0)
    }
}
