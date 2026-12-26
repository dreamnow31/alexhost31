package com.wdtt.plus.account

import android.content.ContentResolver
import android.net.Uri
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.InputStream

internal data class WdttBackupDocument(
    val displayName: String,
    val bytes: ByteArray,
)

internal fun readWdttBackupDocument(
    resolver: ContentResolver,
    uri: Uri,
): WdttBackupDocument {
    val displayName = resolver.query(uri, arrayOf(android.provider.OpenableColumns.DISPLAY_NAME), null, null, null)
        ?.use { cursor ->
            if (cursor.moveToFirst()) {
                val index = cursor.getColumnIndex(android.provider.OpenableColumns.DISPLAY_NAME)
                if (index >= 0) cursor.getString(index) else null
            } else null
        }?.takeIf { it.isNotBlank() } ?: "backup.wdtt"

    val declaredSize = resolver.query(uri, arrayOf(android.provider.OpenableColumns.SIZE), null, null, null)
        ?.use { cursor ->
            if (cursor.moveToFirst()) {
                val index = cursor.getColumnIndex(android.provider.OpenableColumns.SIZE)
                if (index >= 0 && !cursor.isNull(index)) cursor.getLong(index) else null
            } else null
        }
    if (declaredSize != null && declaredSize > MAX_WDTT_BACKUP_DOCUMENT_BYTES) {
        throw IOException("Файл превышает допустимый размер 24 МБ.")
    }

    val output = WipingDocumentBuffer()
    val buffer = ByteArray(8192)
    try {
        resolver.openInputStream(uri)?.use { input ->
            var total = 0
            while (true) {
                val count = input.read(buffer)
                if (count < 0) break
                if (count == 0) {
                    val one = input.read()
                    if (one < 0) break
                    total++
                    if (total > MAX_WDTT_BACKUP_DOCUMENT_BYTES) {
                        throw IOException("Файл превышает допустимый размер 24 МБ.")
                    }
                    output.write(one)
                    continue
                }
                total += count
                if (total > MAX_WDTT_BACKUP_DOCUMENT_BYTES) {
                    throw IOException("Файл превышает допустимый размер 24 МБ.")
                }
                output.write(buffer, 0, count)
            }
        } ?: throw IOException("Не удалось открыть выбранный файл.")
        if (output.size() == 0) throw IOException("Выбран пустой файл.")
        val bytes = output.toByteArray()
        if (!WdttOfflineBackup.isEncryptedServerBackup(bytes)) {
            bytes.fill(0)
            throw IOException("Формат файла не поддерживается. Нужен зашифрованный TARVIS .wdtt server-backup.")
        }
        return WdttBackupDocument(displayName, bytes)
    } finally {
        buffer.fill(0)
        output.wipe()
    }
}

private class WipingDocumentBuffer : ByteArrayOutputStream() {
    fun wipe() {
        buf.fill(0)
        reset()
    }
}
