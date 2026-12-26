package com.wdtt.plus.account

import org.json.JSONObject
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.ByteArrayOutputStream
import java.security.MessageDigest
import java.util.Base64
import java.util.zip.GZIPOutputStream
import javax.crypto.Cipher
import javax.crypto.SecretKeyFactory
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.PBEKeySpec
import javax.crypto.spec.SecretKeySpec

class WdttOfflineBackupTest {
    @Test
    fun decryptsOnlyVerifiedDatabaseFromValidServerBackup() {
        val database = """{"main_password":"redacted","passwords":{"client-a":{"device_id":"","bind_history":[]}},"devices":{}}""".toByteArray()
        val password = "test-backup-password".toCharArray()
        val decoded = WdttOfflineBackup.decryptServerBackup(encryptedFixture(database), password)
        try {
            assertTrue(password.all { it == '\u0000' })
            assertArrayEquals(database, decoded)
            assertFalse(decoded.toString(Charsets.UTF_8).contains("wireguard"))
        } finally {
            decoded.fill(0)
            database.fill(0)
        }
    }

    @Test
    fun wrongPasswordAndAuthenticatedCiphertextTamperingFailClosed() {
        val fixture = encryptedFixture("""{"main_password":"redacted","passwords":{},"devices":{}}""".toByteArray())
        val wrongPassword = "wrong-password".toCharArray()
        assertThrows(IllegalArgumentException::class.java) {
            WdttOfflineBackup.decryptServerBackup(fixture, wrongPassword)
        }
        assertTrue(wrongPassword.all { it == '\u0000' })
        val tampered = fixture.copyOf()
        val envelope = JSONObject(tampered.toString(Charsets.UTF_8))
        val encrypted = Base64.getDecoder().decode(envelope.getString("data"))
        encrypted[encrypted.lastIndex] = (encrypted.last().toInt() xor 1).toByte()
        envelope.put("data", Base64.getEncoder().encodeToString(encrypted))
        encrypted.fill(0)
        val changed = envelope.toString().toByteArray()
        assertThrows(IllegalArgumentException::class.java) {
            WdttOfflineBackup.decryptServerBackup(changed, "test-backup-password".toCharArray())
        }
        fixture.fill(0)
        tampered.fill(0)
        changed.fill(0)
    }

    @Test
    fun rejectsMalformedWrappersAndOversizedDocumentsBeforeDecryption() {
        assertFalse(WdttOfflineBackup.isEncryptedServerBackup("{}".toByteArray()))
        assertThrows(IllegalArgumentException::class.java) {
            WdttOfflineBackup.decryptServerBackup(ByteArray(MAX_WDTT_BACKUP_DOCUMENT_BYTES + 1), "x".toCharArray())
        }
        assertThrows(IllegalArgumentException::class.java) {
            WdttOfflineBackup.decryptServerBackup("""{"format":"wdtt-plus-transfer","version":1,"kind":"server-backup","kdf":"PBKDF2-HMAC-SHA256","iterations":1,"salt":"AA==","iv":"AA==","data":"AA=="}""".toByteArray(), "x".toCharArray())
        }
    }

    @Test
    fun rejectsMissingRequiredDatabaseFieldsAndManifestCountMismatch() {
        val missingDevices = """{"main_password":"redacted","passwords":{}}""".toByteArray()
        val missingDevicesFixture = encryptedFixture(missingDevices)
        assertThrows(IllegalArgumentException::class.java) {
            WdttOfflineBackup.decryptServerBackup(missingDevicesFixture, "test-backup-password".toCharArray())
        }
        val mismatch = """{"main_password":"redacted","passwords":{},"devices":{}}""".toByteArray()
        val mismatchFixture = encryptedFixture(mismatch)
        assertThrows(IllegalArgumentException::class.java) {
            WdttOfflineBackup.decryptServerBackup(mismatchFixture, "test-backup-password".toCharArray())
        }
        missingDevices.fill(0)
        missingDevicesFixture.fill(0)
        mismatch.fill(0)
        mismatchFixture.fill(0)
    }

    private fun encryptedFixture(database: ByteArray): ByteArray {
        val digest = MessageDigest.getInstance("SHA-256")
        fun encodedFile(bytes: ByteArray) = Base64.getEncoder().encodeToString(bytes)
        fun hash(bytes: ByteArray) = digest.digest(bytes).joinToString("") { "%02x".format(it) }
        val wg = (1..4).joinToString("\n") { Base64.getEncoder().encodeToString(ByteArray(32) { it.toByte() }) }
            .toByteArray()
        val policy = """{"enabled":true}""".toByteArray()
        val backup = JSONObject()
            .put("format", "wdtt-server-backup")
            .put("version", 3)
            .put("created_at", "2026-12-26T12:00:00Z")
            .put("source_host", "legacy.example.com")
            .put("password_count", 1)
            .put("device_count", 0)
            .put("owner_profile_source", "server")
            .put("passwords_json_b64", encodedFile(database))
            .put("passwords_json_sha256", hash(database))
            .put("wg_keys_dat_b64", encodedFile(wg))
            .put("wg_keys_dat_sha256", hash(wg))
            .put("backup_policy_json_b64", encodedFile(policy))
            .put("backup_policy_json_sha256", hash(policy))
        val plain = backup.toString().toByteArray()
        val compressedOutput = ByteArrayOutputStream()
        GZIPOutputStream(compressedOutput).use { it.write(plain) }
        val compressed = compressedOutput.toByteArray()
        val salt = ByteArray(16) { (it + 1).toByte() }
        val nonce = ByteArray(12) { (it + 2).toByte() }
        val password = "test-backup-password".toCharArray()
        val spec = PBEKeySpec(password, salt, 100_000, 256)
        val key = try {
            SecretKeyFactory.getInstance("PBKDF2WithHmacSHA256").generateSecret(spec).encoded
        } finally {
            spec.clearPassword()
            password.fill('\u0000')
        }
        try {
            val cipher = Cipher.getInstance("AES/GCM/NoPadding")
            cipher.init(Cipher.ENCRYPT_MODE, SecretKeySpec(key, "AES"), GCMParameterSpec(128, nonce))
            val ciphertext = cipher.doFinal(compressed)
            return JSONObject()
                .put("format", "wdtt-plus-transfer")
                .put("version", 1)
                .put("kind", "server-backup")
                .put("kdf", "PBKDF2-HMAC-SHA256")
                .put("iterations", 100_000)
                .put("salt", Base64.getEncoder().encodeToString(salt))
                .put("iv", Base64.getEncoder().encodeToString(nonce))
                .put("data", Base64.getEncoder().encodeToString(ciphertext))
                .toString().toByteArray()
                .also { ciphertext.fill(0) }
        } finally {
            key.fill(0)
            salt.fill(0)
            nonce.fill(0)
            compressed.fill(0)
            compressedOutput.reset()
            plain.fill(0)
            wg.fill(0)
            policy.fill(0)
        }
    }
}
