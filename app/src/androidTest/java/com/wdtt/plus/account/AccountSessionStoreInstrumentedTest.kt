package com.wdtt.plus.account

import android.content.Context
import android.util.Base64
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import android.security.keystore.KeyPermanentlyInvalidatedException
import java.security.InvalidKeyException
import java.security.KeyStore
import java.security.UnrecoverableKeyException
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
        // Ciphertext tampering must clear untrusted session data without
        // deleting a healthy key; only an invalidated/unrecoverable key is reset.
        assertTrue(keyStore.containsAlias("alexhost31.account.session.v1"))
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
