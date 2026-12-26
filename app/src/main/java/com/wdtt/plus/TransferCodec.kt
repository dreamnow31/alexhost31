package com.wdtt.plus

import org.json.JSONObject
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.net.URLDecoder
import java.net.URLEncoder
import java.math.BigDecimal
import java.math.BigInteger
import java.nio.ByteBuffer
import java.nio.charset.CodingErrorAction
import java.nio.charset.CharacterCodingException
import java.nio.charset.StandardCharsets
import java.security.SecureRandom
import java.util.Base64
import java.util.zip.GZIPInputStream
import java.util.zip.GZIPOutputStream
import javax.crypto.Cipher
import javax.crypto.SecretKeyFactory
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.PBEKeySpec
import javax.crypto.spec.SecretKeySpec

private const val TRANSFER_FORMAT = "wdtt-plus-transfer"
private const val TRANSFER_VERSION = 2
private const val LEGACY_TRANSFER_VERSION = 1
internal const val MAX_TRANSFER_PASSWORD_CHARS = 256
private const val ADMIN_KIND = "admin-settings"
private const val SERVER_BACKUP_KIND = "server-backup"
private const val PBKDF2_ITERATIONS = 210_000
private const val KDF_ALGORITHM = "PBKDF2-HMAC-SHA256"
private const val KEY_BITS = 256
private const val GCM_TAG_BITS = 128
private const val MAX_TRANSFER_DOCUMENT_CHARS = 24_000_000
private const val MAX_TRANSFER_PLAINTEXT_BYTES = 16_000_000
private val SOURCE_VERSION_PATTERN = Regex("[A-Za-z0-9][A-Za-z0-9._+-]{0,63}")
private const val MAX_TRANSFER_EXPORT_BYTES = 3_500_000

private fun fitsUtf8ByteLimit(value: String, maxBytes: Int): Boolean {
    var byteCount = 0
    var index = 0
    while (index < value.length) {
        val current = value[index]
        val bytes = when {
            current.code <= 0x7F -> 1
            current.code <= 0x7FF -> 2
            Character.isHighSurrogate(current) -> {
                if (index + 1 >= value.length || !Character.isLowSurrogate(value[index + 1])) {
                    return false
                }
                index++
                4
            }
            Character.isLowSurrogate(current) -> return false
            else -> 3
        }
        byteCount += bytes
        if (byteCount > maxBytes) return false
        index++
    }
    return true
}

private class WipingByteArrayOutputStream : ByteArrayOutputStream() {
    fun wipe() {
        buf.fill(0)
        reset()
    }
}

data class AdminTransferPreview(
    val createdAt: Long,
    val profileCount: Int,
    val sourceVersion: String
)

object WdttTransferCodec {
    private val random = SecureRandom()

    fun buildConnectionLink(parts: WdttLinkParts): String {
        val values = linkedMapOf(
            "v" to "1",
            "host" to parts.host,
            "dtls" to parts.dtlsPort.toString(),
            "wg" to parts.wgPort.toString(),
            "local" to parts.localPort.toString(),
            "password" to parts.password,
            "hashes" to parts.hashes
        )
        normalizeVpnProfileName(parts.profileName)
            .takeIf { it.isNotBlank() }
            ?.let { values["name"] = it }
        parts.maxWorkers
            .takeIf {
                it in TUNNEL_WORKERS_PER_GROUP..APP_MAX_WORKERS &&
                    it % TUNNEL_WORKERS_PER_GROUP == 0
            }
            ?.let { values["max_workers"] = it.toString() }
        return "wdtt://connect?" + values.entries.joinToString("&") { (key, value) ->
            "${encode(key)}=${encode(value)}"
        }
    }

    fun parseConnectionLink(value: String): WdttLinkParts? = runCatching {
        parseConnectionLinkUnsafe(value)
    }.getOrNull()

    private fun parseConnectionLinkUnsafe(value: String): WdttLinkParts? {
        val clean = extractWdttLink(value) ?: return null
        if (!clean.startsWith("wdtt://connect?", ignoreCase = true)) return null
        val query = clean.substringAfter('?', "")
        val values = query.split('&')
            .mapNotNull { token ->
                val separator = token.indexOf('=')
                if (separator <= 0) null
                else decode(token.substring(0, separator)) to decode(token.substring(separator + 1))
            }
            .toMap()
        if (values["v"] != "1") return null
        val maxWorkers = values["max_workers"]?.takeIf { it.isNotBlank() }?.let { raw ->
            raw.toIntOrNull()?.takeIf {
                it in TUNNEL_WORKERS_PER_GROUP..APP_MAX_WORKERS &&
                    it % TUNNEL_WORKERS_PER_GROUP == 0
            } ?: return null
        } ?: 0
        return WdttLinkParts(
            host = values["host"].orEmpty(),
            dtlsPort = values["dtls"]?.toIntOrNull() ?: return null,
            wgPort = values["wg"]?.toIntOrNull() ?: return null,
            localPort = values["local"]?.toIntOrNull() ?: return null,
            password = values["password"].orEmpty(),
            hashes = values["hashes"].orEmpty(),
            profileName = values["name"].orEmpty(),
            maxWorkers = maxWorkers
        )
    }

    fun extractWdttLink(value: String): String? {
        val start = value.indexOf("wdtt://", ignoreCase = true)
        if (start < 0) return null
        return value.substring(start)
            .substringBeforeAny(charArrayOf('\n', '\r', '\t', ' '))
            .trimEnd('.', ',', ';', ')', ']', '}', '»', '"', '\'')
            .takeIf { it.isNotBlank() }
    }

    fun encryptAdminSettings(settingsJson: String, password: CharArray): String {
        return encryptDocument(settingsJson, password, ADMIN_KIND)
    }

    fun encryptServerBackup(backupJson: String, password: CharArray): String {
        return encryptDocument(backupJson, password, SERVER_BACKUP_KIND)
    }

    private fun encryptDocument(value: String, password: CharArray, kind: String): String {
        require(password.size in 8..MAX_TRANSFER_PASSWORD_CHARS) {
            "Пароль должен содержать от 8 до $MAX_TRANSFER_PASSWORD_CHARS символов."
        }
        require(fitsUtf8ByteLimit(value, MAX_TRANSFER_EXPORT_BYTES)) {
            "Данные для передачи слишком большие или содержат некорректный Unicode."
        }
        val sourceVersion = BuildConfig.VERSION_NAME
        require(SOURCE_VERSION_PATTERN.matches(sourceVersion)) { "Некорректная версия источника." }
        val plaintext = value.toByteArray(StandardCharsets.UTF_8)
        try {
            require(plaintext.size <= MAX_TRANSFER_EXPORT_BYTES) {
                "Данные для передачи слишком большие или содержат некорректный Unicode."
            }
            val salt = ByteArray(16).also(random::nextBytes)
            val iv = ByteArray(12).also(random::nextBytes)
            try {
                val createdAt = System.currentTimeMillis()
                val saltEncoded = Base64.getEncoder().encodeToString(salt)
                val ivEncoded = Base64.getEncoder().encodeToString(iv)
                val aad = transferAssociatedData(
                    TRANSFER_VERSION, kind, createdAt, sourceVersion, PBKDF2_ITERATIONS, saltEncoded, ivEncoded
                )
                try {
                    val keyBytes = deriveKey(password, salt, PBKDF2_ITERATIONS)
                    val encrypted = try {
                        val compressed = gzip(plaintext)
                        try {
                                val cipher = Cipher.getInstance("AES/GCM/NoPadding")
                                cipher.init(
                                    Cipher.ENCRYPT_MODE,
                                    SecretKeySpec(keyBytes, "AES"),
                                    GCMParameterSpec(GCM_TAG_BITS, iv)
                                )
                                cipher.updateAAD(aad)
                                cipher.doFinal(compressed)
                        } finally {
                            compressed.fill(0)
                        }
                    } finally {
                        keyBytes.fill(0)
                    }
                    return try {
                        JSONObject()
                            .put("format", TRANSFER_FORMAT)
                            .put("version", TRANSFER_VERSION)
                            .put("kind", kind)
                            .put("createdAt", createdAt)
                            .put("sourceVersion", sourceVersion)
                            .put("kdf", KDF_ALGORITHM)
                            .put("iterations", PBKDF2_ITERATIONS)
                            .put("salt", saltEncoded)
                            .put("iv", ivEncoded)
                            .put("data", Base64.getEncoder().encodeToString(encrypted))
                            .toString()
                    } finally {
                        encrypted.fill(0)
                    }
                } finally {
                    aad.fill(0)
                }
            } finally {
                salt.fill(0)
                iv.fill(0)
            }
        } finally {
            plaintext.fill(0)
        }
    }
    fun isAdminTransfer(value: String): Boolean = runCatching {
        hasEnvelopeKind(value, ADMIN_KIND)
    }.getOrDefault(false)

    fun isEncryptedServerBackup(value: String): Boolean = runCatching {
        hasEnvelopeKind(value, SERVER_BACKUP_KIND)
    }.getOrDefault(false)

    fun documentFormat(value: String): String? = runCatching {
        strictString(JSONObject(value.trim()), "format").takeIf { it.isNotBlank() }
    }.getOrNull()

    fun previewAdminTransfer(value: String): AdminTransferPreview {
        val json = requireAdminEnvelope(value)
        val sourceVersion = strictString(json, "sourceVersion")
        require(SOURCE_VERSION_PATTERN.matches(sourceVersion)) { "Некорректная версия источника." }
        val createdAt = strictLong(json, "createdAt")
        require(createdAt > 0L) { "Некорректная дата создания файла." }
        return AdminTransferPreview(
            createdAt = createdAt,
            profileCount = 3,
            sourceVersion = sourceVersion,
        )
    }

    fun decryptAdminSettings(value: String, password: CharArray): String {
        return decryptDocument(value, password, ADMIN_KIND)
    }

    fun decryptServerBackup(value: String, password: CharArray): String {
        return decryptDocument(value, password, SERVER_BACKUP_KIND)
    }

    private fun decryptDocument(value: String, password: CharArray, kind: String): String {
        require(password.size in 1..MAX_TRANSFER_PASSWORD_CHARS) {
            "Пароль должен содержать не больше $MAX_TRANSFER_PASSWORD_CHARS символов."
        }
        val json = requireEnvelope(value, kind)
        val version = strictInt(json, "version")
        require(strictString(json, "kdf") == KDF_ALGORITHM) {
            "Алгоритм защиты файла не поддерживается."
        }
        val iterations = strictInt(json, "iterations")
        require(iterations in 100_000..1_000_000) { "Некорректные параметры защиты файла." }
        val data = strictString(json, "data")
        require(data.length <= MAX_TRANSFER_DOCUMENT_CHARS) { "Файл передачи слишком большой." }
        val saltEncoded = strictString(json, "salt")
        val ivEncoded = strictString(json, "iv")
        require(saltEncoded.length == 24 && ivEncoded.length == 16) { "Файл передачи повреждён." }
        val createdAt = strictLong(json, "createdAt")
        require(createdAt > 0L) { "Некорректная дата создания файла." }
        val sourceVersion = strictString(json, "sourceVersion")
        require(SOURCE_VERSION_PATTERN.matches(sourceVersion)) { "Некорректная версия источника." }
        val salt = runCatching { Base64.getDecoder().decode(saltEncoded) }
            .getOrElse { throw IllegalArgumentException("Файл передачи повреждён.") }
        return try {
            val iv = runCatching { Base64.getDecoder().decode(ivEncoded) }
                .getOrElse { throw IllegalArgumentException("Файл передачи повреждён.") }
            try {
                val encrypted = runCatching { Base64.getDecoder().decode(data) }
                    .getOrElse { throw IllegalArgumentException("Файл передачи повреждён.") }
                try {
                    require(salt.size == 16 && iv.size == 12) { "Файл передачи повреждён." }
                    val keyBytes = deriveKey(password, salt, iterations)
                    try {
                        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
                        cipher.init(
                            Cipher.DECRYPT_MODE,
                            SecretKeySpec(keyBytes, "AES"),
                            GCMParameterSpec(GCM_TAG_BITS, iv)
                        )
                        if (version >= TRANSFER_VERSION) {
                            val aad = transferAssociatedData(
                                version, kind, createdAt, sourceVersion, iterations, saltEncoded, ivEncoded
                            )
                            try { cipher.updateAAD(aad) } finally { aad.fill(0) }
                        }
                        val compressed = try {
                            cipher.doFinal(encrypted)
                        } catch (_: Exception) {
                            throw IllegalArgumentException("Неверный пароль или файл повреждён.")
                        }
                        try {
                            val plaintext = ungzip(compressed, MAX_TRANSFER_PLAINTEXT_BYTES)
                            try { decodeUtf8Strict(plaintext) } finally { plaintext.fill(0) }
                        } finally {
                            compressed.fill(0)
                        }
                    } finally {
                        keyBytes.fill(0)
                    }
                } finally {
                    encrypted.fill(0)
                }
            } finally {
                iv.fill(0)
            }
        } finally {
            salt.fill(0)
        }
    }
    private fun requireAdminEnvelope(value: String): JSONObject {
        return requireEnvelope(value, ADMIN_KIND)
    }

    private fun hasEnvelopeKind(value: String, kind: String): Boolean {
        if (value.length > MAX_TRANSFER_DOCUMENT_CHARS) return false
        val json = JSONObject(value.trim())
        return strictString(json, "format") == TRANSFER_FORMAT &&
            strictInt(json, "version") in LEGACY_TRANSFER_VERSION..TRANSFER_VERSION &&
            strictString(json, "kind") == kind
    }

    private fun requireEnvelope(value: String, kind: String): JSONObject {
        require(value.length <= MAX_TRANSFER_DOCUMENT_CHARS) { "Файл передачи слишком большой." }
        val json = runCatching { JSONObject(value.trim()) }
            .getOrElse { throw IllegalArgumentException("Файл передачи повреждён или имеет неизвестный формат.") }
        require(strictString(json, "format") == TRANSFER_FORMAT) { "Это не файл передачи TARVIS." }
        val version = strictInt(json, "version")
        require(version in LEGACY_TRANSFER_VERSION..TRANSFER_VERSION) { "Версия файла пока не поддерживается." }
        require(strictString(json, "kind") == kind) {
            if (kind == ADMIN_KIND) "В файле нет настроек администратора."
            else "В файле нет резервной копии сервера."
        }
        return json
    }

    private fun strictString(json: JSONObject, key: String): String =
        json.opt(key) as? String ?: throw IllegalArgumentException("Поле $key в файле передачи повреждено.")

    private fun strictLong(json: JSONObject, key: String): Long = when (val value = json.opt(key)) {
        is Int -> value.toLong()
        is Long -> value
        is BigInteger -> runCatching { value.longValueExact() }.getOrElse {
            throw IllegalArgumentException("Поле $key в файле передачи повреждено.")
        }
        is BigDecimal -> runCatching { value.longValueExact() }.getOrElse {
            throw IllegalArgumentException("Поле $key в файле передачи повреждено.")
        }
        else -> throw IllegalArgumentException("Поле $key в файле передачи повреждено.")
    }

    private fun strictInt(json: JSONObject, key: String): Int {
        val value = strictLong(json, key)
        require(value in Int.MIN_VALUE.toLong()..Int.MAX_VALUE.toLong()) {
            "Поле $key в файле передачи повреждено."
        }
        return value.toInt()
    }

    private fun transferAssociatedData(
        version: Int,
        kind: String,
        createdAt: Long,
        sourceVersion: String,
        iterations: Int,
        salt: String,
        iv: String,
    ): ByteArray = listOf(
        TRANSFER_FORMAT,
        version.toString(),
        kind,
        createdAt.toString(),
        sourceVersion,
        KDF_ALGORITHM,
        iterations.toString(),
        salt,
        iv,
    ).joinToString("\n").toByteArray(StandardCharsets.UTF_8)

    private fun decodeUtf8Strict(bytes: ByteArray): String = try {
        StandardCharsets.UTF_8.newDecoder()
            .onMalformedInput(CodingErrorAction.REPORT)
            .onUnmappableCharacter(CodingErrorAction.REPORT)
            .decode(ByteBuffer.wrap(bytes))
            .toString()
    } catch (_: CharacterCodingException) {
        throw IllegalArgumentException("Файл передачи содержит некорректный UTF-8.")
    }

    private fun deriveKey(password: CharArray, salt: ByteArray, iterations: Int): ByteArray {
        val spec = PBEKeySpec(password, salt, iterations, KEY_BITS)
        return try {
            SecretKeyFactory.getInstance("PBKDF2WithHmacSHA256").generateSecret(spec).encoded
        } finally {
            spec.clearPassword()
        }
    }

    private fun gzip(value: ByteArray): ByteArray {
        val output = WipingByteArrayOutputStream()
        return try {
            GZIPOutputStream(output).use { it.write(value) }
            output.toByteArray()
        } finally {
            output.wipe()
        }
    }

    private fun ungzip(value: ByteArray, maxBytes: Int): ByteArray {
        val output = WipingByteArrayOutputStream()
        val buffer = ByteArray(16 * 1024)
        return try {
            GZIPInputStream(ByteArrayInputStream(value)).use { input ->
                var total = 0
                while (true) {
                    val read = input.read(buffer)
                    if (read < 0) break
                    total += read
                    require(total <= maxBytes) { "Распакованные данные слишком большие." }
                    output.write(buffer, 0, read)
                }
            }
            output.toByteArray()
        } finally {
            buffer.fill(0)
            output.wipe()
        }
    }

    private fun encode(value: String): String = URLEncoder.encode(value, StandardCharsets.UTF_8.name())
        .replace("+", "%20")

    private fun decode(value: String): String = URLDecoder.decode(value, StandardCharsets.UTF_8.name())

    private fun String.substringBeforeAny(delimiters: CharArray): String {
        val index = indexOfFirst { it in delimiters }
        return if (index < 0) this else substring(0, index)
    }
}
