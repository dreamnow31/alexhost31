package com.wdtt.plus

import java.io.ByteArrayInputStream
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test

class TransferFilesTest {
    @Test
    fun readsWellFormedUtf8WithoutChangingContent() {
        val content = """{"format":"wdtt-plus-transfer","name":"Тариф"}"""
        val result = TransferFiles.TransferFiles.readBoundedTransferText(
            ByteArrayInputStream(content.toByteArray(Charsets.UTF_8))
        )
        assertEquals(content, result)
    }

    @Test
    fun rejectsMalformedUtf8InsteadOfReplacingInvalidBytes() {
        val invalid = byteArrayOf(0xC3.toByte(), 0x28)
        assertThrows(IllegalArgumentException::class.java) {
            TransferFiles.TransferFiles.readBoundedTransferText(ByteArrayInputStream(invalid))
        }
    }

    @Test
    fun handlesInputStreamsThatOccasionallyReportZeroBytesRead() {
        val content = "transfer"
        val delegate = ByteArrayInputStream(content.toByteArray(Charsets.UTF_8))
        val unusualStream = object : java.io.InputStream() {
            private var reportZero = true

            override fun read(): Int = delegate.read()

            override fun read(buffer: ByteArray, offset: Int, length: Int): Int {
                if (reportZero) {
                    reportZero = false
                    return 0
                }
                return delegate.read(buffer, offset, length)
            }
        }

        assertEquals(content, TransferFiles.TransferFiles.readBoundedTransferText(unusualStream))
    }

    @Test
    fun acceptsTransferFileAtExactFiveMegabyteLimit() {
        val exactLimit = ByteArray(5 * 1024 * 1024) { 'a'.code.toByte() }
        val result = TransferFiles.TransferFiles.readBoundedTransferText(ByteArrayInputStream(exactLimit))
        assertEquals(exactLimit.size, result.length)
    }

    @Test
    fun rejectsTransferFileLargerThanFiveMegabytes() {
        val oversized = ByteArray(5 * 1024 * 1024 + 1)
        assertThrows(IllegalArgumentException::class.java) {
            TransferFiles.TransferFiles.readBoundedTransferText(ByteArrayInputStream(oversized))
        }
    }
}
