package com.wdtt.plus.account

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertThrows
import org.junit.Test
import java.io.ByteArrayInputStream
import java.io.IOException
import java.io.InputStream

class WdttOfflineBackupDocumentTest {
    @Test
    fun readsDocumentWhenProviderDoesNotReportItsLength() {
        val expected = ByteArray(32_768) { (it % 251).toByte() }
        val actual = readBoundedWdttOfflineDocument(ByteArrayInputStream(expected), -1L)
        assertArrayEquals(expected, actual)
        actual.fill(0)
    }

    @Test
    fun rejectsAdvertisedOversizeBeforeReading() {
        var opened = false
        val input = object : InputStream() {
            override fun read(): Int {
                opened = true
                return -1
            }
        }
        assertThrows(IOException::class.java) {
            readBoundedWdttOfflineDocument(input, MAX_WDTT_OFFLINE_DOCUMENT_BYTES.toLong() + 1L)
        }
        org.junit.Assert.assertFalse(opened)
    }

    @Test
    fun enforcesLimitAgainstActualStreamEvenWhenLengthIsUnknown() {
        val input = object : InputStream() {
            private var remaining = MAX_WDTT_OFFLINE_DOCUMENT_BYTES + 1
            override fun read(): Int {
                if (remaining-- <= 0) return -1
                return 0x41
            }
        }
        assertThrows(IOException::class.java) {
            readBoundedWdttOfflineDocument(input)
        }
    }

    @Test
    fun rejectsEmptyDocuments() {
        assertThrows(IOException::class.java) {
            readBoundedWdttOfflineDocument(ByteArrayInputStream(ByteArray(0)))
        }
    }
}
