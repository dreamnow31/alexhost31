package com.wdtt.plus.account

import android.content.Context
import android.util.Base64
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import android.security.keystore.KeyPermanentlyInvalidatedException
import java.security.InvalidKeyException
import java.security.KeyStore
import java.security.UnrecoverableKeyException
import javax.crypto.Cipher
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class AccountSessionStoreInstrumentedTest {
    private lateinit var context: Context
    private lateinit var store: AccountSessionStore
    private lateinit var preferences: android.content.SharedPreferences

    @Before
    fun setUp() {
        context = ApplicationProvider.getApplicationContext()
        store = AccountSessionStore(context)
        preferences = context.getSharedPreferences(
            "alexhost31_account_session",
            Context.MODE_PRIVATE,
        )
        store.clear()
    }

    @After
    fun tearDown() {
        store.clear()
    }

    @Test
    fun encryptedCredentialsSurviveStoreRecreationWithoutPlaintextPersistence() {
        val token = "session-token-that-must-not-be-stored-in-plaintext"
        val deviceId = "11111111-1111-4111-8111-111111111111"

        store.writeAccessToken(token)
        store.writeDeviceId(deviceId)

        val persistedValues = preferences.all.values.filterIsInstance<String>()
        assertEquals(2, persistedValues.size)
        assertFalse(persistedValues.any { it == token || it == deviceId })
        assertTrue(persistedValues.all { it.isNotBlank() })

        val restoredStore = AccountSessionStore(context)
        assertEquals(token, restoredStore.readAccessToken())
        assertEquals(deviceId, restoredStore.readDeviceId())
    }

    @Test
    fun clearingDeviceRegistrationPreservesTheAccountSession() {
        val token = "still-valid-account-session"
        store.writeAccessToken(token)
        store.writeDeviceId("22222222-2222-4222-8222-222222222222")

        store.clearDeviceId()

        assertEquals(token, store.readAccessToken())
        assertNull(store.readDeviceId())
    }

    @Test
    fun clearingSessionRemovesBothTokenAndRegisteredDevice() {
        store.writeAccessToken("session-to-clear")
        store.writeDeviceId("33333333-3333-4333-8333-333333333333")

        store.clear()

        assertTrue(preferences.all.isEmpty())
        assertNull(store.readAccessToken())
        assertNull(store.readDeviceId())
    }

    @Test
    fun writesRejectOversizedTokensAndNonCanonicalDeviceIds() {
        var oversizedTokenRejected = false
        try {
            store.writeAccessToken("x".repeat(8_193))
        } catch (_: IllegalArgumentException) {
            oversizedTokenRejected = true
        }
        assertTrue(oversizedTokenRejected)

        var malformedDeviceIdRejected = false
        try {
            store.writeDeviceId("12345678-1234-1234-1234-12345678901g")
        } catch (_: IllegalArgumentException) {
            malformedDeviceIdRejected = true
        }
        assertTrue(malformedDeviceIdRejected)
        assertTrue(preferences.all.isEmpty())
    }

    @Test
    fun malformedEncryptedTokenInvalidatesTheWholeStoredSession() {
        store.writeAccessToken("valid-before-corruption")
        store.writeDeviceId("44444444-4444-4444-8444-444444444444")
        preferences.edit()
            .putString(
                "encrypted_access_token",
                Base64.encodeToString(byteArrayOf(1, 2), Base64.NO_WRAP),
            )
            .commit()

        assertNull(store.readAccessToken())
        assertTrue(preferences.all.isEmpty())
        assertNull(store.readDeviceId())
    }

    @Test
    fun corruptedCiphertextDoesNotReturnAnUnverifiedCredential() {
        store.writeAccessToken("credential-before-tampering")
        val keyStore = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        assertTrue(keyStore.containsAlias("alexhost31.account.session.v1"))
        val encoded = preferences.getString("encrypted_access_token", null)
        assertNotNull(encoded)
        val bytes = Base64.decode(encoded, Base64.NO_WRAP)
        bytes[bytes.lastIndex] = (bytes.last().toInt() xor 0x01).toByte()
        preferences.edit()
            .putString(
                "encrypted_access_token",
                Base64.encodeToString(bytes, Base64.NO_WRAP),
            )
            .commit()

        assertNull(store.readAccessToken())
        assertTrue(preferences.all.isEmpty())
        // Tampering clears untrusted data but leaves a healthy Keystore key intact.
        assertTrue(keyStore.containsAlias("alexhost31.account.session.v1"))
    }
    @Test
    fun malformedUtf8AndInvalidCredentialShapesInvalidateTheWholeSession() {
        store.writeAccessToken("valid-session-before-invalid-utf8")
        store.writeDeviceId("66666666-6666-4666-8666-666666666666")
        putEncryptedValue("encrypted_access_token", byteArrayOf(0xC3.toByte(), 0x28))
        assertNull(store.readAccessToken())
        assertTrue(preferences.all.isEmpty())
        assertNull(store.readDeviceId())

        store.writeAccessToken("valid-session-before-invalid-device-id")
        store.writeDeviceId("77777777-7777-4777-8777-777777777777")
        putEncryptedValue("encrypted_registered_device_id", "not-a-uuid-000000000000000000000000".toByteArray(Charsets.UTF_8))
        assertNull(store.readDeviceId())
        assertTrue(preferences.all.isEmpty())
        assertNull(store.readAccessToken())
    }

    private fun putEncryptedValue(preferenceKey: String, plaintext: ByteArray) {
        val keyStore = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        val secretKey = keyStore.getKey("alexhost31.account.session.v1", null) as java.security.Key
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, secretKey)
        val encrypted = cipher.doFinal(plaintext)
        val stored = cipher.iv + encrypted
        assertTrue(preferences.edit().putString(
            preferenceKey,
            Base64.encodeToString(stored, Base64.NO_WRAP),
        ).commit())
        plaintext.fill(0)
        encrypted.fill(0)
        stored.fill(0)
    }

    @Test
    fun permanentlyInvalidatedOrUnrecoverableKeyIsDeletedBeforeFreshLogin() {
        val keyStore = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        val failures = listOf(
            KeyPermanentlyInvalidatedException("simulated invalidation"),
            UnrecoverableKeyException("simulated unrecoverable key"),
        )

        failures.forEachIndexed { index, failure ->
            store.writeAccessToken("old-session-$index")
            store.writeDeviceId("55555555-5555-4555-8555-555555555555")
            assertTrue(keyStore.containsAlias("alexhost31.account.session.v1"))

            store.resetAfterReadFailure(failure)

            assertFalse(keyStore.containsAlias("alexhost31.account.session.v1"))
            assertTrue(preferences.all.isEmpty())
            assertNull(store.readAccessToken())
            assertNull(store.readDeviceId())

            store.writeAccessToken("fresh-session-$index")
            assertEquals("fresh-session-$index", store.readAccessToken())
        }
    }

    @Test
    fun wrappedPermanentlyInvalidatedKeyFailureAlsoDeletesAlias() {
        val keyStore = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        store.writeAccessToken("session-before-wrapped-invalidation")
        assertTrue(keyStore.containsAlias("alexhost31.account.session.v1"))

        val wrappedFailure = InvalidKeyException("cipher initialization failed").apply {
            initCause(KeyPermanentlyInvalidatedException("simulated nested invalidation"))
        }
        store.resetAfterReadFailure(wrappedFailure)

        assertFalse(keyStore.containsAlias("alexhost31.account.session.v1"))
        assertTrue(preferences.all.isEmpty())
        assertNull(store.readAccessToken())
    }

    @Test
    fun lostKeystoreKeyInvalidatesOldSessionAndAllowsFreshLogin() {
        store.writeAccessToken("session-encrypted-with-old-key")
        store.writeDeviceId("55555555-5555-4555-8555-555555555555")

        KeyStore.getInstance("AndroidKeyStore").apply {
            load(null)
            deleteEntry("alexhost31.account.session.v1")
        }

        // Reading must fail closed: do not return stale credentials or keep a
        // device registration that can no longer be tied to the encrypted session.
        assertNull(store.readAccessToken())
        assertTrue(preferences.all.isEmpty())
        assertNull(store.readDeviceId())

        // A subsequent interactive login must be able to create a fresh key.
        store.writeAccessToken("session-encrypted-with-new-key")
        assertEquals("session-encrypted-with-new-key", store.readAccessToken())
    }

}
