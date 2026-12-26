package com.wdtt.plus

import java.io.ByteArrayInputStream
import java.io.IOException
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test

class AdminConsoleApiTest {
    @Test
    fun adminApiResponseReaderPreservesValidUnicodeUtf8() {
        val expected = """{"message":"Проверка"}"""
        assertEquals(
            expected,
            readBoundedAdminApiResponse(ByteArrayInputStream(expected.toByteArray(Charsets.UTF_8))),
        )
    }

    @Test
    fun adminApiResponseReaderRejectsOversizedBodies() {
        val oversized = ByteArray(2 * 1024 * 1024 + 1)
        assertThrows(IOException::class.java) {
            readBoundedAdminApiResponse(ByteArrayInputStream(oversized))
        }
    }

    @Test
    fun adminApiResponseReaderRejectsMalformedUtf8() {
        val malformed = byteArrayOf(0xC3.toByte(), 0x28)
        assertThrows(IOException::class.java) {
            readBoundedAdminApiResponse(ByteArrayInputStream(malformed))
        }
    }

    @Test
    fun adminApiResponseReaderAcceptsEmptyBodies() {
        assertEquals("", readBoundedAdminApiResponse(ByteArrayInputStream(byteArrayOf())))
    }
}
