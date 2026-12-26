package com.wdtt.plus.account

import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.InputStream

internal const val MAX_WDTT_OFFLINE_DOCUMENT_BYTES = 24_000_000

private class WipingWdttDocumentBuffer : ByteArrayOutputStream() {
    fun wipe() {
        buf.fill(0)
        reset()
    }
}

/**
 * Reads a Storage Access Framework document without trusting its advertised
 * length. The caller owns the returned bytes and must clear them after use.
 */
internal fun readBoundedWdttOfflineDocument(
    input: InputStream,
    declaredLength: Long = -1L,
): ByteArray {
    if (declaredLength < -1L) {
        throw IOException("Источник файла сообщил некорректный размер.")
    }
    if (declaredLength > MAX_WDTT_OFFLINE_DOCUMENT_BYTES) {
        throw IOException("Файл резервной копии превышает допустимый размер.")
    }
    val output = WipingWdttDocumentBuffer()
    val buffer = ByteArray(8192)
    try {
        var total = 0
        while (true) {
            val count = input.read(buffer)
            if (count < 0) break
            if (count == 0) {
                val one = input.read()
                if (one < 0) break
                total++
                if (total > MAX_WDTT_OFFLINE_DOCUMENT_BYTES) {
                    throw IOException("Файл резервной копии превышает допустимый размер.")
                }
                output.write(one)
                continue
            }
            total += count
            if (total > MAX_WDTT_OFFLINE_DOCUMENT_BYTES) {
                throw IOException("Файл резервной копии превышает допустимый размер.")
            }
            output.write(buffer, 0, count)
        }
        if (total == 0) throw IOException("Файл резервной копии пуст.")
        return output.toByteArray()
    } finally {
        buffer.fill(0)
        output.wipe()
    }
}
