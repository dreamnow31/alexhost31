package com.wdtt.plus.account

import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyPermanentlyInvalidatedException
import android.security.keystore.KeyProperties
import java.security.KeyStore
import java.security.UnrecoverableKeyException
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey

/** A stable, non-exportable per-install HMAC key for local WDTT source fingerprints. */
internal object WdttIdentityKey {
    internal const val ALIAS = "alexhost31.wdtt.offline.identity.v1"

    @Synchronized
    fun getOrCreate(): SecretKey {
        val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        val existing = try {
            store.getKey(ALIAS, null) as? SecretKey
        } catch (_: KeyPermanentlyInvalidatedException) {
            store.deleteEntry(ALIAS)
            null
        } catch (_: UnrecoverableKeyException) {
            store.deleteEntry(ALIAS)
            null
        }
        if (existing != null) return existing

        // Do not swallow arbitrary Keystore errors: a transient failure must not silently
        // rotate the installation identity and invalidate previously generated fingerprints.
        if (store.containsAlias(ALIAS)) store.deleteEntry(ALIAS)

        val generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_HMAC_SHA256, "AndroidKeyStore")
        generator.init(
            KeyGenParameterSpec.Builder(
                ALIAS,
                KeyProperties.PURPOSE_SIGN or KeyProperties.PURPOSE_VERIFY,
            )
                .setDigests(KeyProperties.DIGEST_SHA256)
                .build(),
        )
        return generator.generateKey()
    }
}
