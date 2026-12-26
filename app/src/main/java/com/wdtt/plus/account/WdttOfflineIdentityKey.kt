package com.wdtt.plus.account

import javax.crypto.SecretKey
import javax.security.auth.Destroyable

/**
 * Short-lived server-issued WDTT import key.
 *
 * SecretKeySpec has no destruction API. This wrapper owns its key material and
 * can be explicitly destroyed after the signed commit attempt.
 */
internal class WdttOfflineIdentityKey(keyBytes: ByteArray) : SecretKey, Destroyable, AutoCloseable {
    private var material: ByteArray = keyBytes.copyOf()

    override fun getAlgorithm(): String = "HmacSHA256"

    override fun getFormat(): String = "RAW"

    @Synchronized
    override fun getEncoded(): ByteArray {
        check(material.isNotEmpty()) { "offline WDTT identity key has been destroyed" }
        return material.copyOf()
    }

    @Synchronized
    override fun destroy() {
        material.fill(0)
        material = ByteArray(0)
    }

    @Synchronized
    override fun isDestroyed(): Boolean = material.isEmpty()

    override fun close() = destroy()
}
