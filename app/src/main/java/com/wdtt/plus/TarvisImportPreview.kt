package com.wdtt.plus

import org.json.JSONObject
import java.security.MessageDigest
import java.util.Base64
import java.util.UUID

/**
 * Sanitized, in-memory preview row for an encrypted TARVIS server backup.
 *
 * The legacy client key is deliberately never copied into this model or returned
 * to Compose. Import creates a new AlexHost31 credential later; old VPN keys are
 * not reused.
 */
data class TarvisImportPreviewClient(
    val rowId: String,
    val label: String,
    val accessStatus: String,
    val expiresAtUnix: Long?,
    val neverExpires: Boolean,
    val downBytes: Long,
    val upBytes: Long,
    val quotaBytes: Long?,
    val downloadKbps: Long,
    val uploadKbps: Long,
)

data class TarvisImportPreview(
    val sourceHost: String,
    val createdAt: String,
    val clients: List<TarvisImportPreviewClient>,
) {
    val activeCount: Int get() = clients.count { it.accessStatus == "active" }
    val expiredCount: Int get() = clients.count { it.accessStatus == "expired" }
    val disabledCount: Int get() = clients.count { it.accessStatus == "disabled" }
}

object TarvisImportPreviewParser {
    private const val MAX_BACKUP_DOCUMENT_CHARS = 24_000_000
    private const val MAX_DATABASE_BYTES = 5_000_000
    private const val MAX_CLIENTS = 500
    private const val MAX_COUNTER = (1L shl 61) - 1
    private const val MAX_QUOTA = 1_000_000_000_000_000L
    private const val MAX_RATE_KBPS = 10_000_000L

    /**
     * Accepts only the authenticated/decrypted inner server-backup JSON returned
     * by WdttTransferCodec.decryptServerBackup. It verifies the embedded database
     * SHA-256 before parsing and projects an allowlist of non-secret fields.
     */
    fun parse(decryptedBackupJson: String, nowUnixSeconds: Long): TarvisImportPreview {
        require(decryptedBackupJson.isNotBlank() &&
            decryptedBackupJson.length <= MAX_BACKUP_DOCUMENT_CHARS) {
            "Резервная копия пуста или превышает допустимый размер."
        }
        val backup = runCatching { JSONObject(decryptedBackupJson) }
            .getOrElse { throw IllegalArgumentException("Повреждённая структура резервной копии TARVIS.") }
        require(backup.optString("format") == "wdtt-server-backup") {
            "В файле отсутствует база сервера TARVIS."
        }
        require(backup.optInt("version") in 2..4) {
            "Версия базы TARVIS не поддерживается."
        }
        val encoded = backup.optString("passwords_json_b64")
        val expectedHash = backup.optString("passwords_json_sha256")
        require(encoded.isNotBlank() && encoded.length <= 4 * ((MAX_DATABASE_BYTES + 2) / 3)) {
            "База клиентов отсутствует или слишком велика."
        }
        val database = runCatching { Base64.getDecoder().decode(encoded) }
            .getOrElse { throw IllegalArgumentException("База клиентов TARVIS повреждена.") }
        try {
            require(database.isNotEmpty() && database.size <= MAX_DATABASE_BYTES &&
                Base64.getEncoder().encodeToString(database) == encoded) {
                "Размер или кодировка базы клиентов недопустимы."
            }
            require(expectedHash.matches(Regex("^[0-9a-fA-F]{64}$"))) {
                "В резервной копии отсутствует контрольная сумма базы клиентов."
            }
            val actualHash = MessageDigest.getInstance("SHA-256").digest(database)
            val expected = runCatching { hexToBytes(expectedHash) }
                .getOrElse { throw IllegalArgumentException("Контрольная сумма базы клиентов повреждена.") }
            require(MessageDigest.isEqual(actualHash, expected)) {
                "Контрольная сумма базы клиентов не совпадает."
            }

            val root = runCatching { JSONObject(database.toString(Charsets.UTF_8)) }
                .getOrElse { throw IllegalArgumentException("База клиентов TARVIS имеет неверный формат.") }
            val passwords = root.optJSONObject("passwords")
                ?: throw IllegalArgumentException("В базе TARVIS отсутствует список клиентов.")
            require(passwords.length() <= MAX_CLIENTS) {
                "В резервной копии больше $MAX_CLIENTS клиентов."
            }
            val clients = ArrayList<TarvisImportPreviewClient>(passwords.length())
            val keys = passwords.keys()
            while (keys.hasNext()) {
                val legacyKey = keys.next()
                require(legacyKey.isNotBlank()) { "В базе найден пустой идентификатор клиента." }
                val record = passwords.optJSONObject(legacyKey)
                    ?: throw IllegalArgumentException("В базе найден повреждённый клиент.")
                val limits = record.optJSONObject("limits") ?: JSONObject()
                val expires = record.optLong("expires_at", 0L)
                require(expires >= 0L) { "В базе найден некорректный срок доступа." }
                val down = record.optLong("down_bytes", 0L)
                val up = record.optLong("up_bytes", 0L)
                val quota = limits.optLong("quota_bytes", 0L)
                val downloadKbps = limits.optLong("download_kbps", 0L)
                val uploadKbps = limits.optLong("upload_kbps", 0L)
                require(down in 0..MAX_COUNTER && up in 0..MAX_COUNTER) {
                    "В базе найдены некорректные счётчики трафика."
                }
                require(quota in 0..MAX_QUOTA &&
                    downloadKbps in 0..MAX_RATE_KBPS && uploadKbps in 0..MAX_RATE_KBPS) {
                    "В базе найдены некорректные ограничения клиента."
                }
                val deactivated = record.optBoolean("is_deactivated", false)
                val status = when {
                    deactivated -> "disabled"
                    expires > 0L && nowUnixSeconds >= expires -> "expired"
                    else -> "active"
                }
                clients += TarvisImportPreviewClient(
                    rowId = UUID.randomUUID().toString(),
                    label = record.optString("label").filterNot { it.isISOControl() }.take(80),
                    accessStatus = status,
                    expiresAtUnix = expires.takeIf { it > 0L },
                    neverExpires = expires == 0L,
                    downBytes = down,
                    upBytes = up,
                    quotaBytes = quota.takeIf { it > 0L },
                    downloadKbps = downloadKbps,
                    uploadKbps = uploadKbps,
                )
                // Do not retain the legacy key in the preview model.
            }
            val createdAt = backup.optString("created_at")
            val sourceHost = backup.optString("source_host")
                .takeIf { it.isNotBlank() } ?: "не указан"
            return TarvisImportPreview(sourceHost, createdAt, clients)
        } finally {
            database.fill(0)
        }
    }

    private fun hexToBytes(value: String): ByteArray {
        require(value.length % 2 == 0)
        return ByteArray(value.length / 2) { index ->
            value.substring(index * 2, index * 2 + 2).toInt(16).toByte()
        }
    }
}
