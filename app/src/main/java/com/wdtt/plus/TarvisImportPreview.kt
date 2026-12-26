package com.wdtt.plus

import org.json.JSONObject
import java.security.MessageDigest
import java.math.BigDecimal
import java.util.Base64
import java.util.UUID
import java.time.Instant
import java.time.LocalDate
import java.util.regex.Pattern
import java.nio.ByteBuffer
import java.nio.charset.CodingErrorAction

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
    val quotaMode: String,
    val downloadQuotaBytes: Long?,
    val uploadQuotaBytes: Long?,
    val downloadKbps: Long,
    val uploadKbps: Long,
    val speedLimitMbps: Int? = null,
    val sourceRecordSha256: String = "",
)

data class TarvisImportPreview(
    val sourceHost: String,
    val createdAt: String,
    val clients: List<TarvisImportPreviewClient>,
    val sourceFormatVersion: Int = 4,
    val sourceDatabaseSha256: String = "",
) {
    val activeCount: Int get() = clients.count { it.accessStatus == "active" }
    val expiredCount: Int get() = clients.count { it.accessStatus == "expired" }
    val disabledCount: Int get() = clients.count { it.accessStatus == "disabled" }
}

object TarvisImportPreviewParser {
    private const val MAX_BACKUP_DOCUMENT_CHARS = 24_000_000
    private const val MAX_DATABASE_BYTES = 5_000_000
    private const val MAX_CLIENTS = 500
    private const val MAX_TRAFFIC_DAYS = 3660
    private const val MAX_BIND_HISTORY = 50
    private const val MAX_COUNTER = (1L shl 61) - 1
    private const val MAX_QUOTA = 1_000_000_000_000_000L
    private const val MAX_RATE_KBPS = 10_000_000L
    private const val MAX_UNIX_SECONDS = 253_402_300_799L
    private val hostLabel = Pattern.compile("^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$")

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
        require(backup.strictString("format") == "wdtt-server-backup") {
            "В файле отсутствует база сервера TARVIS."
        }
        val version = backup.strictLong("version", -1L)
        require(version in 2L..4L) {
            "Версия базы TARVIS не поддерживается."
        }
        val createdAt = backup.strictString("created_at")
        require(runCatching { Instant.parse(createdAt) }.isSuccess) {
            "Дата резервной копии TARVIS некорректна."
        }
        val sourceHost = backup.strictString("source_host")
        require(isValidSourceHost(sourceHost)) {
            "Адрес исходного сервера TARVIS некорректен."
        }
        val expectedClients = backup.strictLong("password_count", -1L)
        val expectedDevices = backup.strictLong("device_count", -1L)
        require(expectedClients in 1L..MAX_CLIENTS.toLong() && expectedDevices in 0L..2048L) {
            "Счётчики резервной копии TARVIS некорректны."
        }
        val ownerProfileSource = if (backup.has("owner_profile_source")) {
            backup.strictString("owner_profile_source")
        } else ""
        require(ownerProfileSource.let { it.isBlank() || it == "server" }) {
            "Источник профиля владельца в резервной копии не поддерживается."
        }
        validateBackupAuxiliaryFiles(backup, version.toInt())
        val encoded = backup.strictString("passwords_json_b64")
        val expectedHash = backup.strictString("passwords_json_sha256")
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

            val root = runCatching { JSONObject(decodeUtf8Strict(database)) }
                .getOrElse { throw IllegalArgumentException("База клиентов TARVIS имеет неверный формат.") }
            require(root.has("main_password") && root.opt("main_password") is String) {
                "В базе TARVIS отсутствует пароль владельца."
            }
            val passwords = root.optJSONObject("passwords")
                ?: throw IllegalArgumentException("В базе TARVIS отсутствует список клиентов.")
            val devices = root.optJSONObject("devices")
                ?: throw IllegalArgumentException("В базе TARVIS отсутствует список устройств.")
            require(passwords.length().toLong() == expectedClients) {
                "Количество клиентов не совпадает с манифестом резервной копии."
            }
            require(devices.length().toLong() == expectedDevices) {
                "Количество устройств не совпадает с манифестом резервной копии."
            }
            require(passwords.length() <= MAX_CLIENTS) {
                "В резервной копии больше $MAX_CLIENTS клиентов."
            }
            val clients = ArrayList<TarvisImportPreviewClient>(passwords.length())
            val deviceKeys = devices.keys()
            while (deviceKeys.hasNext()) {
                val deviceId = deviceKeys.next()
                require(deviceId.isNotBlank() && devices.optJSONObject(deviceId) != null) {
                    "В базе TARVIS найдена повреждённая запись устройства."
                }
            }
            val legacyKeys = mutableListOf<String>()
            val keys = passwords.keys()
            while (keys.hasNext()) legacyKeys += keys.next()
            legacyKeys.sort()
            for ((clientIndex, legacyKey) in legacyKeys.withIndex())
                require(legacyKey.isNotBlank()) { "В базе найден пустой идентификатор клиента." }
                val record = passwords.optJSONObject(legacyKey)
                    ?: throw IllegalArgumentException("В базе найден повреждённый клиент.")
                val limits = if (record.has("limits") && !record.isNull("limits")) {
                    record.optJSONObject("limits")
                        ?: throw IllegalArgumentException("Ограничения клиента TARVIS имеют неверный формат.")
                } else JSONObject()
                val expires = record.strictLong("expires_at", 0L)
                require(expires in 0..MAX_UNIX_SECONDS) { "В базе найден некорректный срок доступа." }
                val history = record.strictArray("bind_history")
                require(history == null || history.length() <= MAX_BIND_HISTORY) {
                    "История привязки устройства превышает допустимый размер."
                }
                if (history != null) {
                    for (historyIndex in 0 until history.length()) {
                        require(history.optJSONObject(historyIndex) != null) {
                            "История привязки устройства повреждена."
                        }
                    }
                }
                val traffic = record.strictArray("traffic")
                require(traffic == null || traffic.length() <= MAX_TRAFFIC_DAYS) {
                    "История трафика клиента превышает допустимый размер."
                }
                if (traffic != null) {
                    for (trafficIndex in 0 until traffic.length()) {
                        val day = traffic.optJSONObject(trafficIndex)
                            ?: throw IllegalArgumentException("История трафика клиента повреждена.")
                        require(runCatching { LocalDate.parse(day.strictString("date")) }.isSuccess) {
                            "История трафика клиента содержит неверную дату."
                        }
                        val dayDown = day.strictLong("down_bytes", -1L)
                        val dayUp = day.strictLong("up_bytes", -1L)
                        require(dayDown in 0..MAX_COUNTER && dayUp in 0..MAX_COUNTER) {
                            "История трафика клиента содержит некорректные счётчики."
                        }
                    }
                }
                val down = record.strictLong("down_bytes", 0L)
                val up = record.strictLong("up_bytes", 0L)
                val quotaMode = limits.strictString("quota_mode", "")
                require(quotaMode.isBlank() || quotaMode == "total" || quotaMode == "split") {
                    "В базе найден неизвестный режим ограничения трафика."
                }
                val quota = limits.strictLong("quota_bytes", 0L)
                val downloadQuota = limits.strictLong("download_quota_bytes", 0L)
                val uploadQuota = limits.strictLong("upload_quota_bytes", 0L)
                val used = limits.strictLong("used_bytes", 0L)
                val downloadUsed = limits.strictLong("download_used_bytes", 0L)
                val uploadUsed = limits.strictLong("upload_used_bytes", 0L)
                val downloadKbps = limits.strictLong("download_kbps", 0L)
                val uploadKbps = limits.strictLong("upload_kbps", 0L)
                val speedLimitMbps = limits.strictLong("speed_limit_mbps", 0L)
                require(down in 0..MAX_COUNTER && up in 0..MAX_COUNTER) {
                    "В базе найдены некорректные счётчики трафика."
                }
                require(quota in 0..MAX_QUOTA && downloadQuota in 0..MAX_QUOTA &&
                    uploadQuota in 0..MAX_QUOTA && used in 0..MAX_COUNTER &&
                    downloadUsed >= 0L && uploadUsed >= 0L &&
                    downloadUsed <= used && uploadUsed <= used - downloadUsed &&
                    downloadKbps in 0..MAX_RATE_KBPS && uploadKbps in 0..MAX_RATE_KBPS &&
                    speedLimitMbps in 0L..100_000L) {
                    "В базе найдены некорректные ограничения клиента."
                }
                val deactivated = record.strictBoolean("is_deactivated", false)
                val status = when {
                    deactivated -> "disabled"
                    expires > 0L && nowUnixSeconds >= expires -> "expired"
                    else -> "active"
                }
                val safeLabel = record.strictString("label", "").filterNot { it.isISOControl() }.take(80)
                val fingerprintFields = listOf(
                    expectedHash.lowercase(),
                    clientIndex.toString(),
                    safeLabel,
                    status,
                    expires.toString(),
                    down.toString(),
                    up.toString(),
                    quotaMode.ifBlank { "total" },
                    quota.takeIf { it > 0L && quotaMode != "split" }?.toString().orEmpty(),
                    downloadQuota.takeIf { it > 0L && quotaMode == "split" }?.toString().orEmpty(),
                    uploadQuota.takeIf { it > 0L && quotaMode == "split" }?.toString().orEmpty(),
                    downloadKbps.toString(),
                    uploadKbps.toString(),
                    speedLimitMbps.toString(),
                )
                val fingerprintMaterial = fingerprintFields.joinToString(separator = "") { "${it.length}:$it;" }
                val sourceRecordSha256 = MessageDigest.getInstance("SHA-256")
                    .digest(fingerprintMaterial.toByteArray(Charsets.UTF_8))
                    .joinToString("") { "%02x".format(it.toInt() and 0xff) }
                clients += TarvisImportPreviewClient(
                    rowId = UUID.randomUUID().toString(),
                    label = safeLabel,
                    accessStatus = status,
                    expiresAtUnix = expires.takeIf { it > 0L },
                    neverExpires = expires == 0L,
                    downBytes = down,
                    upBytes = up,
                    quotaBytes = quota.takeIf { it > 0L && quotaMode != "split" },
                    quotaMode = quotaMode.ifBlank { "total" },
                    downloadQuotaBytes = downloadQuota.takeIf { it > 0L && quotaMode == "split" },
                    uploadQuotaBytes = uploadQuota.takeIf { it > 0L && quotaMode == "split" },
                    downloadKbps = downloadKbps,
                    uploadKbps = uploadKbps,
                    speedLimitMbps = speedLimitMbps.takeIf { it > 0L }?.toInt(),
                    sourceRecordSha256 = sourceRecordSha256,
                )
                // Do not retain the legacy key in the preview model.
            }
            return TarvisImportPreview(sourceHost, createdAt, clients, version.toInt(), expectedHash.lowercase())
        } finally {
            database.fill(0)
        }
    }


    private fun validateBackupAuxiliaryFiles(backup: JSONObject, version: Int) {
        val wgKeys = decodeVerifiedFile(
            backup, "wg_keys_dat_b64", "wg_keys_dat_sha256", 4096, required = true,
        )
        try {
            val lines = decodeUtf8Strict(wgKeys).trim().split(Regex("\\s+"))
            require(lines.size == 4 && lines.all { line ->
                val decoded = runCatching { Base64.getDecoder().decode(line) }.getOrNull()
                val valid = decoded?.size == 32 &&
                    Base64.getEncoder().encodeToString(decoded) == line
                decoded?.fill(0)
                valid
            }) { "Файл ключей WireGuard в резервной копии повреждён." }
        } finally {
            wgKeys.fill(0)
        }

        val policyEncoded = backup.strictString("backup_policy_json_b64", "")
        if (version >= 3 || policyEncoded.isNotBlank()) {
            val policy = decodeVerifiedFile(
                backup, "backup_policy_json_b64", "backup_policy_json_sha256",
                65_536, required = true,
            )
            try {
                require(runCatching { JSONObject(decodeUtf8Strict(policy)) }.isSuccess) {
                    "Политика резервного копирования TARVIS повреждена."
                }
            } finally {
                policy.fill(0)
            }
        }

        val outboundEncoded = backup.strictString("outbound_profile_env_b64", "")
        if (outboundEncoded.isNotBlank()) {
            val outbound = decodeVerifiedFile(
                backup, "outbound_profile_env_b64", "outbound_profile_env_sha256",
                2 * 1024 * 1024, required = true, allowMissingHash = version == 2,
            )
            try {
                val text = decodeUtf8Strict(outbound)
                require(!text.contains('\u0000')) { "Профиль исходящего подключения повреждён." }
                text.lineSequence().map { it.trim() }.filter { it.isNotEmpty() }.forEach { line ->
                    val key = line.substringBefore('=', "")
                    require('=' in line && key.isNotEmpty() && key.length <= 64 &&
                        key.allIndexed { index, char ->
                            char in 'A'..'Z' || index > 0 && (char in '0'..'9' || char == '_')
                        }) { "Профиль исходящего подключения имеет неверный формат." }
                }
            } finally {
                outbound.fill(0)
            }
        }
    }

    private fun decodeVerifiedFile(
        backup: JSONObject,
        dataField: String,
        hashField: String,
        maxBytes: Int,
        required: Boolean,
        allowMissingHash: Boolean = false,
    ): ByteArray {
        val encoded = backup.strictString(dataField, "")
        if (encoded.isBlank()) {
            require(!required) { "В резервной копии отсутствует обязательный файл." }
            return ByteArray(0)
        }
        require(encoded.length <= 4 * ((maxBytes + 2) / 3)) {
            "Вложенный файл резервной копии слишком большой."
        }
        val bytes = runCatching { Base64.getDecoder().decode(encoded) }
            .getOrElse { throw IllegalArgumentException("Вложенный файл резервной копии повреждён.") }
        try {
            require(bytes.isNotEmpty() && bytes.size <= maxBytes &&
                Base64.getEncoder().encodeToString(bytes) == encoded) {
                "Размер или кодировка вложенного файла резервной копии недопустимы."
            }
            val hash = backup.strictString(hashField, "")
            if (hash.isBlank() && allowMissingHash) return bytes
            require(hash.matches(Regex("^[0-9a-fA-F]{64}$"))) {
                "Для вложенного файла резервной копии отсутствует контрольная сумма."
            }
            val expected = hexToBytes(hash)
            val actual = MessageDigest.getInstance("SHA-256").digest(bytes)
            require(MessageDigest.isEqual(actual, expected)) {
                "Контрольная сумма вложенного файла резервной копии не совпадает."
            }
            return bytes
        } catch (failure: Exception) {
            bytes.fill(0)
            throw failure
        }
    }


    private fun decodeUtf8Strict(bytes: ByteArray): String = try {
        Charsets.UTF_8.newDecoder()
            .onMalformedInput(CodingErrorAction.REPORT)
            .onUnmappableCharacter(CodingErrorAction.REPORT)
            .decode(ByteBuffer.wrap(bytes))
            .toString()
    } catch (failure: Exception) {
        throw IllegalArgumentException("Резервная копия содержит некорректный UTF-8 текст.", failure)
    }

    private fun JSONObject.strictString(key: String): String {
        val value = opt(key)
        return value as? String
            ?: throw IllegalArgumentException("Поле $key должно быть строкой.")
    }

    private fun JSONObject.strictString(key: String, default: String): String {
        if (!has(key) || isNull(key)) return default
        return opt(key) as? String
            ?: throw IllegalArgumentException("Поле $key должно быть строкой.")
    }

    private fun JSONObject.strictArray(key: String): org.json.JSONArray? {
        if (!has(key) || isNull(key)) return null
        return optJSONArray(key)
            ?: throw IllegalArgumentException("Поле $key должно быть массивом.")
    }

    private fun JSONObject.strictLong(key: String, default: Long): Long {
        if (!has(key) || isNull(key)) return default
        val number = opt(key) as? Number
            ?: throw IllegalArgumentException("Поле $key должно быть целым числом.")
        require(number !is Float && number !is Double && number !is BigDecimal) {
            "Поле $key должно быть целым числом без дробной части."
        }
        return runCatching { BigDecimal(number.toString()).longValueExact() }
            .getOrElse { throw IllegalArgumentException("Поле $key должно быть целым числом в допустимом диапазоне.") }
    }

    private fun JSONObject.strictBoolean(key: String, default: Boolean): Boolean {
        if (!has(key) || isNull(key)) return default
        return opt(key) as? Boolean
            ?: throw IllegalArgumentException("Поле $key должно иметь логическое значение.")
    }

    private inline fun CharSequence.allIndexed(predicate: (Int, Char) -> Boolean): Boolean {
        for (index in indices) if (!predicate(index, this[index])) return false
        return true
    }

    private fun isValidSourceHost(value: String): Boolean {
        val host = value.trim().removeSuffix(".")
        if (host.isEmpty() || host.length > 253 || host.any { it.isWhitespace() || it.isISOControl() || it == '/' }) {
            return false
        }
        return host.split('.').all { label ->
            label.isNotEmpty() && label.length <= 63 && hostLabel.matcher(label).matches()
        }
    }

    private fun hexToBytes(value: String): ByteArray {
        require(value.length % 2 == 0)
        return ByteArray(value.length / 2) { index ->
            value.substring(index * 2, index * 2 + 2).toInt(16).toByte()
        }
    }
}
