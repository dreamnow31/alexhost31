package com.wdtt.plus.account

import org.json.JSONObject
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.nio.ByteBuffer
import java.nio.charset.CodingErrorAction
import java.security.MessageDigest
import java.time.OffsetDateTime
import java.util.Base64
import java.util.zip.GZIPInputStream
import javax.crypto.Cipher
import javax.crypto.SecretKeyFactory
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.PBEKeySpec
import javax.crypto.spec.SecretKeySpec

internal const val MAX_WDTT_BACKUP_DOCUMENT_BYTES = 24_000_000
private const val MAX_WDTT_BACKUP_PLAINTEXT_BYTES = 16_000_000
private const val MAX_WDTT_DATABASE_BYTES = 5_000_000

private class WipingOutputStream : ByteArrayOutputStream() {
    fun wipe() { buf.fill(0); reset() }
}

/**
 * Decrypts a TARVIS server-backup wrapper locally and returns only its verified
 * passwords.json document. No old credentials, VPN keys, or backup metadata
 * are exposed to callers.
 */
internal object WdttOfflineBackup {
    fun isEncryptedServerBackup(document: ByteArray): Boolean {
        if (document.isEmpty() || document.size > MAX_WDTT_BACKUP_DOCUMENT_BYTES) return false
        return runCatching {
            val root = JSONObject(strictUtf8(document))
            root.optString("format") == "wdtt-plus-transfer" &&
                root.optString("kind") == "server-backup"
        }.getOrDefault(false)
    }

    fun decryptServerBackup(document: ByteArray, password: CharArray): ByteArray {
        require(document.isNotEmpty() && document.size <= MAX_WDTT_BACKUP_DOCUMENT_BYTES)
        require(password.isNotEmpty() && password.size <= 256)
        var salt = ByteArray(0)
        var nonce = ByteArray(0)
        var ciphertext = ByteArray(0)
        var keyBytes = ByteArray(0)
        var compressed = ByteArray(0)
        var plaintext = ByteArray(0)
        try {
            val envelope = JSONObject(strictUtf8(document))
            require(envelope.optString("format") == "wdtt-plus-transfer")
            require(envelope.optInt("version", -1) == 1)
            require(envelope.optString("kind") == "server-backup")
            require(envelope.optString("kdf") == "PBKDF2-HMAC-SHA256")
            val iterations = envelope.optInt("iterations", -1)
            require(iterations in 100_000..1_000_000)
            val saltText = envelope.getString("salt")
            val ivText = envelope.getString("iv")
            val dataText = envelope.getString("data")
            require(dataText.isNotEmpty() && dataText.length <= MAX_WDTT_BACKUP_DOCUMENT_BYTES)
            salt = decodeCanonicalBase64(saltText, 16)
            nonce = decodeCanonicalBase64(ivText, 12)
            ciphertext = Base64.getDecoder().decode(dataText)
            require(ciphertext.size in 16..MAX_WDTT_BACKUP_DOCUMENT_BYTES)
            require(Base64.getEncoder().encodeToString(ciphertext) == dataText)

            val spec = PBEKeySpec(password, salt, iterations, 256)
            try {
                keyBytes = SecretKeyFactory.getInstance("PBKDF2WithHmacSHA256")
                    .generateSecret(spec).encoded
            } finally {
                spec.clearPassword()
            }
            val cipher = Cipher.getInstance("AES/GCM/NoPadding")
            cipher.init(Cipher.DECRYPT_MODE, SecretKeySpec(keyBytes, "AES"), GCMParameterSpec(128, nonce))
            compressed = cipher.doFinal(ciphertext)
            plaintext = readGzipBounded(compressed, MAX_WDTT_BACKUP_PLAINTEXT_BYTES)
            val backup = JSONObject(strictUtf8(plaintext))
            validateBackup(backup)
            val database = decodeBackupFile(
                backup.getString("passwords_json_b64"),
                backup.getString("passwords_json_sha256"),
                MAX_WDTT_DATABASE_BYTES,
                required = true,
                allowMissingHash = false,
            )
            try {
                validateDatabaseCounts(database, backup.getInt("password_count"), backup.getInt("device_count"))
                return database.copyOf()
            } finally {
                database.fill(0)
            }
        } catch (failure: Exception) {
            throw IllegalArgumentException("Файл TARVIS или пароль недействителен либо формат не поддерживается.")
        } finally {
            salt.fill(0)
            nonce.fill(0)
            ciphertext.fill(0)
            keyBytes.fill(0)
            compressed.fill(0)
            plaintext.fill(0)
            password.fill('\u0000')
        }
    }

    private fun validateBackup(backup: JSONObject) {
        require(backup.optString("format") == "wdtt-server-backup")
        val version = backup.optInt("version", -1)
        require(version in 2..4)
        val clients = backup.optInt("password_count", -1)
        val devices = backup.optInt("device_count", -1)
        require(clients in 0..500 && devices in 0..2048)
        require(backup.optString("owner_profile_source").let { it.isEmpty() || it == "server" })
        val createdAt = backup.getString("created_at")
        OffsetDateTime.parse(createdAt)
        require(validHost(backup.getString("source_host")))

        val wg = decodeBackupFile(
            backup.getString("wg_keys_dat_b64"), backup.getString("wg_keys_dat_sha256"),
            4096, required = true, allowMissingHash = false,
        )
        try {
            val lines = wg.toString(Charsets.UTF_8).trim().split(Regex("\\s+"))
            require(lines.size == 4 && lines.all { line ->
                val decoded = runCatching { Base64.getDecoder().decode(line) }.getOrNull()
                val valid = decoded != null && decoded.size == 32 && Base64.getEncoder().encodeToString(decoded) == line
                decoded?.fill(0)
                valid
            })
        } finally { wg.fill(0) }

        if (version >= 3 || backup.optString("backup_policy_json_b64").isNotEmpty()) {
            val policy = decodeBackupFile(
                backup.optString("backup_policy_json_b64"), backup.optString("backup_policy_json_sha256"),
                65_536, required = version >= 3, allowMissingHash = false,
            )
            try { JSONObject(strictUtf8(policy)) } finally { policy.fill(0) }
        }
        if (backup.optString("outbound_profile_env_b64").isNotEmpty()) {
            val outbound = decodeBackupFile(
                backup.getString("outbound_profile_env_b64"), backup.getString("outbound_profile_env_sha256"),
                2 shl 20, required = true, allowMissingHash = version == 2,
            )
            try {
                val text = strictUtf8(outbound)
                require(!text.contains('\u0000'))
                text.lineSequence().map { it.trim() }.filter { it.isNotEmpty() }.forEach { line ->
                    val key = line.substringBefore('=', missingDelimiterValue = "")
                    require(key.isNotEmpty() && key.length <= 64)
                    require(key.withIndex().all { (i, c) ->
                        c in 'A'..'Z' || (i > 0 && (c in '0'..'9' || c == '_'))
                    })
                    require('=' in line)
                }
            } finally { outbound.fill(0) }
        }
    }

    private fun decodeBackupFile(
        encoded: String,
        expectedHash: String,
        maxBytes: Int,
        required: Boolean,
        allowMissingHash: Boolean,
    ): ByteArray {
        if (encoded.isEmpty()) {
            require(!required)
            return ByteArray(0)
        }
        require(encoded.length <= 4 * ((maxBytes + 2) / 3))
        val data = Base64.getDecoder().decode(encoded)
        try {
            require(data.isNotEmpty() && data.size <= maxBytes)
            require(Base64.getEncoder().encodeToString(data) == encoded)
            if (expectedHash.isEmpty() && allowMissingHash) return data.copyOf()
            require(expectedHash.matches(Regex("[0-9a-fA-F]{64}")))
            val expected = expectedHash.chunked(2).map { it.toInt(16).toByte() }.toByteArray()
            val actual = MessageDigest.getInstance("SHA-256").digest(data)
            try { require(MessageDigest.isEqual(actual, expected)) }
            finally { expected.fill(0); actual.fill(0) }
            return data.copyOf()
        } finally { data.fill(0) }
    }

    private fun validateDatabaseCounts(database: ByteArray, expectedClients: Int, expectedDevices: Int) {
        val root = JSONObject(strictUtf8(database))
        require(root.has("main_password") && root.opt("main_password") is String)
        val passwords = root.optJSONObject("passwords") ?: error("Missing clients")
        val devices = root.optJSONObject("devices") ?: error("Missing devices")
        require(passwords.length() == expectedClients)
        require(devices.length() in 0..2048)
        val deviceKeys = devices.keys()
        while (deviceKeys.hasNext()) {
            val deviceId = deviceKeys.next()
            require(deviceId.isNotBlank())
            require(devices.optJSONObject(deviceId) != null)
        }
        val deviceIds = mutableSetOf<String>()
        val keys = passwords.keys()
        while (keys.hasNext()) {
            val client = passwords.optJSONObject(keys.next()) ?: error("Invalid client")
            client.optString("device_id").trim().takeIf { it.isNotEmpty() }?.let(deviceIds::add)
            val history = client.optJSONArray("bind_history")
            if (history != null) {
                for (index in 0 until history.length()) {
                    val entry = history.optJSONObject(index) ?: error("Invalid binding history")
                    val id = entry.optString("device_id").trim()
                    val status = entry.optString("status")
                    val boundAt = entry.optLong("bound_at", 0L)
                    if (id.isNotEmpty() && status != "denied_mismatch" &&
                        (boundAt > 0L || status == "active" || status == "unbound")) {
                        deviceIds += id
                    }
                }
            }
        }
        require(deviceIds.size == expectedDevices)
    }

    private fun decodeCanonicalBase64(value: String, expectedSize: Int): ByteArray {
        val decoded = Base64.getDecoder().decode(value)
        try {
            require(decoded.size == expectedSize && Base64.getEncoder().encodeToString(decoded) == value)
            return decoded
        } catch (failure: Exception) {
            decoded.fill(0)
            throw failure
        }
    }

    private fun readGzipBounded(compressed: ByteArray, maxBytes: Int): ByteArray {
        val output = WipingOutputStream()
        val buffer = ByteArray(8192)
        try {
            GZIPInputStream(ByteArrayInputStream(compressed)).use { input ->
                var total = 0
                while (true) {
                    val count = input.read(buffer)
                    if (count < 0) break
                    if (count == 0) continue
                    total += count
                    require(total <= maxBytes)
                    output.write(buffer, 0, count)
                }
            }
            require(output.size() > 0)
            return output.toByteArray()
        } finally {
            buffer.fill(0)
            output.wipe()
        }
    }

    private fun strictUtf8(bytes: ByteArray): String =
        Charsets.UTF_8.newDecoder()
            .onMalformedInput(CodingErrorAction.REPORT)
            .onUnmappableCharacter(CodingErrorAction.REPORT)
            .decode(ByteBuffer.wrap(bytes))
            .toString()

    private fun validHost(value: String): Boolean {
        val host = value.trim().removeSuffix(".")
        if (host.isEmpty() || host.length > 253 || host.any { it.isWhitespace() || it in "/\\\\\u0000" }) return false
        if (host.matches(Regex("[0-9.]+"))) {
            val octets = host.split('.').map { it.toIntOrNull() ?: return false }
            return octets.size == 4 && octets.all { it in 0..255 }
        }
        return host.split('.').all { label ->
            label.length in 1..63 &&
                label.first().let { it in 'A'..'Z' || it in 'a'..'z' || it in '0'..'9' } &&
                label.last().let { it in 'A'..'Z' || it in 'a'..'z' || it in '0'..'9' } &&
                label.all { it in 'A'..'Z' || it in 'a'..'z' || it in '0'..'9' || it == '-' }
        }
    }
}
