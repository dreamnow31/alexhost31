package com.wdtt.plus.account

import org.json.JSONObject
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.io.ByteArrayOutputStream
import java.util.Base64
import java.util.zip.GZIPOutputStream
import javax.crypto.Cipher
import javax.crypto.SecretKeyFactory
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.PBEKeySpec
import javax.crypto.spec.SecretKeySpec
import java.security.MessageDigest

class WdttOfflineBackupDecryptorTest {
    @Test
    fun decryptsValidBackupAndReturnsOnlyVerifiedDatabase() {
        val document = encryptedFixture("correct horse".toCharArray())
        assertTrue(WdttOfflineBackupDecryptor.isEncryptedServerBackup(document))
        val password = "correct horse".toCharArray()
        val database = WdttOfflineBackupDecryptor.decrypt(document, password)
        try {
            assertEquals("""{"main_password":"legacy-secret","passwords":{},"devices":{}}""", database.toString(Charsets.UTF_8))
            assertTrue(password.all { it == '\u0000' })
        } finally {
            database.fill(0)
        }
    }

    @Test
    fun encryptedBackupReturnsOnlyValidatedSourceNamespaceMetadata() {
        val document = encryptedFixture("correct horse".toCharArray())
        val password = "correct horse".toCharArray()
        val decoded = WdttOfflineBackupDecryptor.decodeSelectedDocumentWithMetadata(
            document,
            "backup.wdtt",
            password,
        )
        try {
            assertEquals("legacy.example", decoded.sourceHost)
            assertEquals(3, decoded.backupVersion)
            assertTrue(password.all { it == '\u0000' })
            assertTrue(decoded.database.toString(Charsets.UTF_8).contains("\"passwords\":{}"))
        } finally {
            decoded.database.fill(0)
        }
    }

    @Test
    fun ignoresUntrustedSourceHostInPlainJsonExport() {
        val document = """{"main_password":"x","passwords":{},"devices":{},"source_host":"https://attacker.example/path"}"""
            .toByteArray()
        val decoded = WdttOfflineBackupDecryptor.decodeSelectedDocumentWithMetadata(
            document,
            "backup.json",
            charArrayOf(),
        )
        try {
            assertEquals(null, decoded.sourceHost)
            assertEquals(null, decoded.backupVersion)
        } finally {
            decoded.database.fill(0)
        }
    }

    @Test
    fun ignoresValidButUntrustedSourceHostInPlainJsonExport() {
        val document = """{"main_password":"x","passwords":{},"devices":{},"source_host":"legacy.example"}"""
            .toByteArray()
        val decoded = WdttOfflineBackupDecryptor.decodeSelectedDocumentWithMetadata(
            document,
            "backup.json",
            charArrayOf(),
        )
        try {
            assertEquals(null, decoded.sourceHost)
            assertEquals(null, decoded.backupVersion)
        } finally {
            decoded.database.fill(0)
        }
    }

    @Test
    fun acceptsSupportedPlainJsonExportWithoutBackupPassword() {
        val document = """{"main_password":"legacy-secret","passwords":{},"devices":{}}""".toByteArray()
        val decoded = WdttOfflineBackupDecryptor.decodeSelectedDocument(
            document,
            "passwords.json",
            CharArray(0),
        )
        try {
            assertArrayEquals(document, decoded)
            assertFalse(document === decoded)
        } finally {
            decoded.fill(0)
            document.fill(0)
        }
    }

    @Test
    fun rejectsPlaintextJsonWithWdttExtensionAndOversizedJson() {
        val plaintext = """{"main_password":"x","passwords":{},"devices":{}}""".toByteArray()
        try {
            WdttOfflineBackupDecryptor.decodeSelectedDocument(plaintext, "backup.wdtt", CharArray(0))
            fail("unencrypted content must not be accepted as a .wdtt backup")
        } catch (_: IllegalArgumentException) {
            // Expected.
        }
        val oversized = ByteArray(WdttOfflineBackupDecryptor.MAX_DATABASE_BYTES + 1)
        try {
            WdttOfflineBackupDecryptor.decodeSelectedDocument(oversized, "backup.json", CharArray(0))
            fail("oversized plaintext JSON must be rejected")
        } catch (_: IllegalArgumentException) {
            // Expected.
        } finally {
            plaintext.fill(0)
            oversized.fill(0)
        }
    }

    @Test
    fun rejectsMalformedJsonExportWithoutRevealingSourceContents() {
        val malformed = byteArrayOf(0xC3.toByte(), 0x28)
        try {
            WdttOfflineBackupDecryptor.decodeSelectedDocument(malformed, "backup.json", CharArray(0))
            fail("malformed UTF-8 JSON must be rejected")
        } catch (_: IllegalArgumentException) {
            // Expected.
        } finally {
            malformed.fill(0)
        }
    }

    @Test
    fun rejectsMalformedUtf8EnvelopeAndWipesPassword() {
        val validEnvelope = """{"format":"wdtt-plus-transfer","kind":"server-backup"}""".toByteArray()
        val malformed = byteArrayOf(0xC3.toByte(), 0x28) + validEnvelope
        assertFalse(WdttOfflineBackupDecryptor.isEncryptedServerBackup(malformed))
        val password = "secret".toCharArray()
        try {
            WdttOfflineBackupDecryptor.decrypt(malformed, password)
            fail("malformed UTF-8 envelope must be rejected")
        } catch (_: IllegalArgumentException) {
            assertTrue(password.all { it == '\u0000' })
        }
    }

    @Test
    fun rejectsWrongPasswordAndWipesPasswordBuffer() {
        val document = encryptedFixture("correct horse".toCharArray())
        val password = "incorrect".toCharArray()
        try {
            WdttOfflineBackupDecryptor.decrypt(document, password)
            fail("wrong password must not decrypt")
        } catch (_: IllegalArgumentException) {
            assertTrue(password.all { it == '\u0000' })
        }
    }

    @Test
    fun rejectsTamperedAuthenticatedCiphertext() {
        val document = JSONObject(encryptedFixture("secret".toCharArray()).toString(Charsets.UTF_8))
        val ciphertext = Base64.getDecoder().decode(document.getString("data"))
        ciphertext[ciphertext.lastIndex] = (ciphertext.last().toInt() xor 1).toByte()
        document.put("data", Base64.getEncoder().encodeToString(ciphertext))
        ciphertext.fill(0)
        try {
            WdttOfflineBackupDecryptor.decrypt(document.toString().toByteArray(), "secret".toCharArray())
            fail("tampered ciphertext must be rejected")
        } catch (_: IllegalArgumentException) {
            // Expected: GCM authentication fails closed.
        }
    }

    @Test
    fun rejectsExcessivelyNestedJsonBeforeObjectMaterializationAndWipesPassword() {
        val nested = "[".repeat(65) + "0" + "]".repeat(65)
        val document = """{"format":"wdtt-plus-transfer","kind":"server-backup","padding":$nested}""".toByteArray()
        assertFalse(WdttOfflineBackupDecryptor.isEncryptedServerBackup(document))
        val password = "secret".toCharArray()
        try {
            WdttOfflineBackupDecryptor.decrypt(document, password)
            fail("excessively nested JSON must be rejected")
        } catch (_: IllegalArgumentException) {
            assertTrue(password.all { it == '\u0000' })
        }
    }

    @Test
    fun rejectsOutOfRangePbkdf2IterationsAndWipesPassword() {
        listOf(99_999, 1_000_001).forEach { iterations ->
            val envelope = JSONObject(
                encryptedFixture("correct horse".toCharArray()).toString(Charsets.UTF_8)
            ).put("iterations", iterations)
            val password = "correct horse".toCharArray()
            try {
                WdttOfflineBackupDecryptor.decrypt(envelope.toString().toByteArray(), password)
                fail("PBKDF2 iteration count outside the supported range must be rejected")
            } catch (_: IllegalArgumentException) {
                assertTrue(password.all { it == '\u0000' })
            }
        }
    }

    @Test
    fun rejectsOversizedDocumentsBeforeDerivingKey() {
        val oversized = ByteArray(WdttOfflineBackupDecryptor.MAX_DOCUMENT_BYTES + 1)
        assertFalse(WdttOfflineBackupDecryptor.isEncryptedServerBackup(oversized))
        val password = "secret".toCharArray()
        try {
            WdttOfflineBackupDecryptor.decrypt(oversized, password)
            fail("oversized document must be rejected")
        } catch (_: IllegalArgumentException) {
            assertTrue(password.all { it == '\u0000' })
        }
    }

    private fun encryptedFixture(password: CharArray): ByteArray {
        val database = """{"main_password":"legacy-secret","passwords":{},"devices":{}}""".toByteArray()
        val wgKeys = (0 until 4).joinToString("\n") { index ->
            Base64.getEncoder().encodeToString(ByteArray(32) { (index + 1).toByte() })
        }.toByteArray()
        val policy = "{}".toByteArray()
        val backup = JSONObject()
            .put("format", "wdtt-server-backup")
            .put("version", 3)
            .put("created_at", "2026-12-26T00:00:00Z")
            .put("source_host", "legacy.example")
            .put("password_count", 0)
            .put("device_count", 0)
            .put("owner_profile_source", "server")
            .put("passwords_json_b64", encode(database))
            .put("passwords_json_sha256", sha256(database))
            .put("wg_keys_dat_b64", encode(wgKeys))
            .put("wg_keys_dat_sha256", sha256(wgKeys))
            .put("backup_policy_json_b64", encode(policy))
            .put("backup_policy_json_sha256", sha256(policy))
        val plain = backup.toString().toByteArray()
        val gzipBuffer = ByteArrayOutputStream()
        GZIPOutputStream(gzipBuffer).use { it.write(plain) }
        val compressed = gzipBuffer.toByteArray()
        val salt = ByteArray(16) { (it + 1).toByte() }
        val nonce = ByteArray(12) { (it + 2).toByte() }
        val iterations = 100_000
        val spec = PBEKeySpec(password, salt, iterations, 256)
        val key = try {
            SecretKeyFactory.getInstance("PBKDF2WithHmacSHA256").generateSecret(spec).encoded
        } finally {
            spec.clearPassword()
            password.fill('\u0000')
        }
        val encrypted = try {
            Cipher.getInstance("AES/GCM/NoPadding").run {
                init(Cipher.ENCRYPT_MODE, SecretKeySpec(key, "AES"), GCMParameterSpec(128, nonce))
                doFinal(compressed)
            }
        } finally {
            key.fill(0)
            compressed.fill(0)
            plain.fill(0)
        }
        val envelope = JSONObject()
            .put("format", "wdtt-plus-transfer")
            .put("version", 1)
            .put("kind", "server-backup")
            .put("kdf", "PBKDF2-HMAC-SHA256")
            .put("iterations", iterations)
            .put("salt", encode(salt))
            .put("iv", encode(nonce))
            .put("data", encode(encrypted))
            .put("createdAt", 1_766_700_000L)
            .put("sourceVersion", "test")
        encrypted.fill(0)
        salt.fill(0)
        nonce.fill(0)
        database.fill(0)
        wgKeys.fill(0)
        policy.fill(0)
        return envelope.toString().toByteArray()
    }

    private fun encode(value: ByteArray): String = Base64.getEncoder().encodeToString(value)

    private fun sha256(value: ByteArray): String =
        MessageDigest.getInstance("SHA-256").digest(value).joinToString("") { "%02x".format(it) }
}
