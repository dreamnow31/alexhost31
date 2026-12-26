package com.wdtt.plus.account

import java.util.Base64
import org.json.JSONArray
import org.json.JSONObject
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.security.MessageDigest
import java.time.Instant
import java.util.zip.GZIPInputStream
import javax.crypto.Cipher
import javax.crypto.SecretKeyFactory
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.PBEKeySpec
import javax.crypto.spec.SecretKeySpec

/**
 * Local-only TARVIS .wdtt server-backup decryption.
 *
 * The backup password never leaves this process. The only returned bytes are the
 * integrity-checked passwords.json database; all other decrypted backup material
 * is validated and immediately discarded.
 */
internal data class WdttDecodedOfflineDocument(
    val database: ByteArray,
    val sourceHost: String?,
    val backupVersion: Int?,
)

internal object WdttOfflineBackupDecryptor {
    const val MAX_DOCUMENT_BYTES = 24_000_000
    private const val MAX_PLAINTEXT_BYTES = 16_000_000
    const val MAX_DATABASE_BYTES = 5_000_000
    private const val MAX_WG_KEYS_BYTES = 4_096
    private const val MAX_OUTBOUND_BYTES = 2 shl 20
    private const val MAX_POLICY_BYTES = 65_536
    private const val MIN_ITERATIONS = 100_000
    private const val MAX_ITERATIONS = 1_000_000

    fun isEncryptedServerBackup(document: ByteArray): Boolean {
        if (document.isEmpty() || document.size > MAX_DOCUMENT_BYTES) return false
        return runCatching {
            val envelope = JSONObject(decodeWdttJsonUtf8(document))
            envelope.optString("format") == "wdtt-plus-transfer" &&
                envelope.optString("kind") == "server-backup"
        }.getOrDefault(false)
    }

    /**
     * Accepts an encrypted .wdtt server backup or a supported plaintext passwords.json export.
     * Plain JSON exports never require a backup password and are copied only into transient memory.
     */
    fun decodeSelectedDocument(document: ByteArray, displayName: String, password: CharArray): ByteArray =
        decodeSelectedDocumentWithMetadata(document, displayName, password).database

    fun decodeSelectedDocumentWithMetadata(
        document: ByteArray,
        displayName: String,
        password: CharArray,
    ): WdttDecodedOfflineDocument {
        require(document.isNotEmpty() && document.size <= MAX_DOCUMENT_BYTES)
        require(
            displayName.isBlank() ||
                displayName.endsWith(".wdtt", ignoreCase = true) ||
                displayName.endsWith(".json", ignoreCase = true)
        ) { "unsupported WDTT export file extension" }
        if (isEncryptedServerBackup(document)) {
            require(password.isNotEmpty()) { "backup password is required for encrypted .wdtt files" }
            return decryptWithMetadata(document, password)
        }
        require(displayName.endsWith(".json", ignoreCase = true)) {
            "unencrypted files must be a supported .json export"
        }
        require(document.size <= MAX_DATABASE_BYTES) { "JSON export exceeds the database size limit" }
        val root = JSONObject(decodeWdttJsonUtf8(document))
        require(root.opt("main_password") is String)
        require(root.opt("passwords") is JSONObject && root.opt("devices") is JSONObject)
        // Plain JSON exports are not authenticated server backups. Never trust a host
        // field supplied by an editable document to establish cross-export source identity.
        return WdttDecodedOfflineDocument(document.copyOf(), null, null)
    }

    /** Returns only verified passwords.json bytes. Caller owns and must wipe the result. */
    fun decrypt(document: ByteArray, password: CharArray): ByteArray =
        decryptWithMetadata(document, password).database

    fun decryptWithMetadata(document: ByteArray, password: CharArray): WdttDecodedOfflineDocument {
        var salt: ByteArray? = null
        var nonce: ByteArray? = null
        var ciphertext: ByteArray? = null
        var key: ByteArray? = null
        var compressed: ByteArray? = null
        var plaintext: ByteArray? = null
        try {
            require(document.isNotEmpty() && document.size <= MAX_DOCUMENT_BYTES && password.isNotEmpty()) {
                "invalid TARVIS backup or password"
            }
            val envelope = JSONObject(decodeWdttJsonUtf8(document))
            require(
                requiredString(envelope, "format") == "wdtt-plus-transfer" &&
                    requiredInt(envelope, "version") == 1 &&
                    requiredString(envelope, "kind") == "server-backup" &&
                    requiredString(envelope, "kdf") == "PBKDF2-HMAC-SHA256"
            ) { "invalid TARVIS backup or password" }
            val iterations = requiredInt(envelope, "iterations")
            require(iterations in MIN_ITERATIONS..MAX_ITERATIONS) { "invalid TARVIS backup or password" }

            salt = decodeCanonicalBase64(requiredString(envelope, "salt"), 16, 16)
            nonce = decodeCanonicalBase64(requiredString(envelope, "iv"), 12, 12)
            val encodedData = requiredString(envelope, "data")
            require(encodedData.isNotEmpty() && encodedData.length <= MAX_DOCUMENT_BYTES) {
                "invalid TARVIS backup or password"
            }
            ciphertext = decodeCanonicalBase64(encodedData, 16, MAX_DOCUMENT_BYTES)
            val spec = PBEKeySpec(password, salt, iterations, 256)
            try {
                key = SecretKeyFactory.getInstance("PBKDF2WithHmacSHA256")
                    .generateSecret(spec).encoded
            } finally {
                spec.clearPassword()
            }
            val cipher = Cipher.getInstance("AES/GCM/NoPadding")
            cipher.init(Cipher.DECRYPT_MODE, SecretKeySpec(key, "AES"), GCMParameterSpec(128, nonce))
            compressed = cipher.doFinal(ciphertext)
            plaintext = gunzipBounded(compressed, MAX_PLAINTEXT_BYTES)
            val backup = JSONObject(decodeWdttJsonUtf8(plaintext))
            validateServerBackup(backup)
            val database = decodeBackupFile(
                requiredString(backup, "passwords_json_b64"),
                requiredString(backup, "passwords_json_sha256"),
                MAX_DATABASE_BYTES,
                required = true,
                allowMissingHash = false
            )
            try {
                validateDatabaseCounts(database, requiredInt(backup, "password_count"), requiredInt(backup, "device_count"))
            } catch (error: Exception) {
                database.fill(0)
                throw error
            }
            return WdttDecodedOfflineDocument(
                database = database,
                sourceHost = requiredString(backup, "source_host"),
                backupVersion = requiredInt(backup, "version"),
            )
        } catch (_: Exception) {
            throw IllegalArgumentException("invalid TARVIS backup or password")
        } finally {
            salt?.fill(0)
            nonce?.fill(0)
            ciphertext?.fill(0)
            key?.fill(0)
            compressed?.fill(0)
            plaintext?.fill(0)
            password.fill('\u0000')
        }
    }

    private fun requiredString(value: JSONObject, key: String): String =
        value.opt(key) as? String ?: throw IllegalArgumentException()

    private fun optionalString(value: JSONObject, key: String): String {
        if (!value.has(key) || value.isNull(key)) return ""
        return value.opt(key) as? String ?: throw IllegalArgumentException()
    }

    private fun requiredInt(value: JSONObject, key: String): Int {
        val number = value.opt(key) as? Number ?: throw IllegalArgumentException()
        if (number is Double || number is Float) throw IllegalArgumentException()
        val longValue = number.toLong()
        require(longValue in Int.MIN_VALUE.toLong()..Int.MAX_VALUE.toLong())
        return longValue.toInt()
    }

    private fun validateServerBackup(backup: JSONObject) {
        val version = requiredInt(backup, "version")
        val clients = requiredInt(backup, "password_count")
        val devices = requiredInt(backup, "device_count")
        require(
            requiredString(backup, "format") == "wdtt-server-backup" &&
                version in 2..4 &&
                clients in 0..500 &&
                devices in 0..2048 &&
                optionalString(backup, "owner_profile_source").let { it.isEmpty() || it == "server" }
        )
        Instant.parse(requiredString(backup, "created_at"))
        require(validBackupHost(requiredString(backup, "source_host")))

        val wgKeys = decodeBackupFile(
            requiredString(backup, "wg_keys_dat_b64"),
            requiredString(backup, "wg_keys_dat_sha256"),
            MAX_WG_KEYS_BYTES,
            required = true,
            allowMissingHash = false
        )
        try {
            val lines = decodeWdttUtf8(wgKeys).trim().split(Regex("\\s+"))
            require(lines.size == 4)
            lines.forEach { line ->
                val decoded = decodeCanonicalBase64(line, 32, 32)
                decoded.fill(0)
            }
        } finally {
            wgKeys.fill(0)
        }

        if (version >= 3 || optionalString(backup, "backup_policy_json_b64").isNotEmpty()) {
            val policy = decodeBackupFile(
                optionalString(backup, "backup_policy_json_b64"),
                optionalString(backup, "backup_policy_json_sha256"),
                MAX_POLICY_BYTES,
                required = version >= 3,
                allowMissingHash = false
            )
            try {
                if (policy.isNotEmpty()) JSONObject(decodeWdttJsonUtf8(policy))
            } finally {
                policy.fill(0)
            }
        }

        if (optionalString(backup, "outbound_profile_env_b64").isNotEmpty()) {
            val outbound = decodeBackupFile(
                requiredString(backup, "outbound_profile_env_b64"),
                requiredString(backup, "outbound_profile_env_sha256"),
                MAX_OUTBOUND_BYTES,
                required = true,
                allowMissingHash = version == 2
            )
            try {
                validateOutboundProfile(outbound)
            } finally {
                outbound.fill(0)
            }
        }
    }

    private fun validateDatabaseCounts(database: ByteArray, expectedClients: Int, expectedDevices: Int) {
        val root = JSONObject(decodeWdttJsonUtf8(database))
        require(root.opt("main_password") is String)
        val passwords = root.getJSONObject("passwords")
        val devices = root.getJSONObject("devices")
        require(passwords.length() == expectedClients && devices.length() <= 2048)
        val deviceKeys = devices.keys()
        while (deviceKeys.hasNext()) {
            val deviceId = deviceKeys.next()
            require(deviceId.isNotBlank() && devices.opt(deviceId) is JSONObject)
        }
        val deviceIds = HashSet<String>()
        val keys = passwords.keys()
        while (keys.hasNext()) {
            val record = passwords.getJSONObject(keys.next())
            record.optString("device_id").trim().takeIf { it.isNotEmpty() }?.let(deviceIds::add)
            val rawHistory = record.opt("bind_history")
            if (rawHistory == null || rawHistory == JSONObject.NULL) continue
            val history = rawHistory as? JSONArray ?: throw IllegalArgumentException()
            for (index in 0 until history.length()) {
                val entry = history.optJSONObject(index) ?: throw IllegalArgumentException()
                val id = entry.optString("device_id").trim()
                val status = entry.optString("status")
                val boundAt = entry.optLong("bound_at", 0L)
                if (id.isNotEmpty() && status != "denied_mismatch" &&
                    (boundAt > 0L || status == "active" || status == "unbound")
                ) deviceIds.add(id)
            }
        }
        require(deviceIds.size == expectedDevices)
    }

    private fun decodeBackupFile(
        encoded: String,
        expectedHash: String,
        maxBytes: Int,
        required: Boolean,
        allowMissingHash: Boolean
    ): ByteArray {
        if (encoded.isEmpty()) {
            require(!required)
            return ByteArray(0)
        }
        require(encoded.length <= 4 * ((maxBytes + 2) / 3))
        val data = decodeCanonicalBase64(encoded, 1, maxBytes)
        if (expectedHash.isEmpty() && allowMissingHash) return data
        if (expectedHash.length != 64) {
            data.fill(0)
            throw IllegalArgumentException()
        }
        val expected = runCatching { expectedHash.chunked(2).map { it.toInt(16).toByte() }.toByteArray() }
            .getOrElse { data.fill(0); throw IllegalArgumentException() }
        val actual = MessageDigest.getInstance("SHA-256").digest(data)
        val matches = MessageDigest.isEqual(actual, expected)
        actual.fill(0)
        expected.fill(0)
        if (!matches) {
            data.fill(0)
            throw IllegalArgumentException()
        }
        return data
    }

    private fun decodeCanonicalBase64(value: String, minBytes: Int, maxBytes: Int): ByteArray {
        val decoded = try {
            Base64.getDecoder().decode(value)
        } catch (_: IllegalArgumentException) {
            throw IllegalArgumentException()
        }
        if (decoded.size !in minBytes..maxBytes || Base64.getEncoder().encodeToString(decoded) != value) {
            decoded.fill(0)
            throw IllegalArgumentException()
        }
        return decoded
    }

    private fun gunzipBounded(compressed: ByteArray, maxBytes: Int): ByteArray {
        val output = WipingByteArrayOutputStream()
        try {
            GZIPInputStream(ByteArrayInputStream(compressed)).use { input ->
                val buffer = ByteArray(8192)
                try {
                    while (true) {
                        val count = input.read(buffer)
                        if (count < 0) break
                        if (count == 0) continue
                        require(output.size() + count <= maxBytes)
                        output.write(buffer, 0, count)
                    }
                } finally {
                    buffer.fill(0)
                }
            }
            val result = output.toByteArray()
            require(result.isNotEmpty() && result.size <= maxBytes)
            return result
        } finally {
            output.wipe()
        }
    }

    private class WipingByteArrayOutputStream : ByteArrayOutputStream() {
        fun wipe() {
            buf.fill(0)
            reset()
        }
    }

    private fun validateOutboundProfile(data: ByteArray) {
        require(data.none { it == 0.toByte() })
        decodeWdttUtf8(data).lineSequence().forEach { raw ->
            val line = raw.trim()
            if (line.isEmpty()) return@forEach
            val separator = line.indexOf('=')
            require(separator in 1..64)
            val key = line.substring(0, separator)
            require(key[0] in 'A'..'Z')
            require(key.drop(1).all { it in 'A'..'Z' || it in '0'..'9' || it == '_' })
        }
    }

    private fun validBackupHost(value: String): Boolean {
        val host = value.trim().removeSuffix(".")
        if (host.isEmpty() || host.length > 253 ||
            host.any { it.isWhitespace() || it == '/' || it == '\\' || it == '\u0000' || it == '%' }
        ) return false
        if (host.contains(':')) {
            return runCatching { java.net.InetAddress.getByName(host) is java.net.Inet6Address }.getOrDefault(false)
        }
        if (host.matches(Regex("^[0-9.]+$"))) {
            val parts = host.split('.')
            return parts.size == 4 && parts.all { part ->
                part.isNotEmpty() && part.all { it in '0'..'9' } && part.toIntOrNull()?.let { it in 0..255 } == true
            }
        }
        return host.split('.').all { label ->
            label.length in 1..63 &&
                label.first().isAsciiAlphaNumeric() &&
                label.last().isAsciiAlphaNumeric() &&
                label.all { it.isAsciiAlphaNumeric() || it == '-' }
        }
    }

    private fun Char.isAsciiAlphaNumeric(): Boolean =
        this in 'A'..'Z' || this in 'a'..'z' || this in '0'..'9'
}
