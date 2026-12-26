package com.wdtt.plus.account

import java.io.NotSerializableException
import java.io.ObjectOutputStream
import javax.crypto.SecretKey
import javax.security.auth.Destroyable

/**
 * Short-lived server-issued WDTT import key.
 *
 * SecretKey extends Serializable, so explicitly reject Java serialization:
 * key material must remain transient and must never enter saved state or files.
 */
internal class WdttOfflineIdentityKey(keyBytes: ByteArray) : SecretKey, Destroyable, AutoCloseable {
    private var material: ByteArray

    init {
        require(keyBytes.size == KEY_BYTES) { "offline WDTT identity key must be 256 bits" }
        material = keyBytes.copyOf()
    }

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

    @Suppress("unused")
    private fun writeObject(output: ObjectOutputStream) {
        throw NotSerializableException("offline WDTT identity keys cannot be serialized")
    }

    companion object {
        private const val KEY_BYTES = 32
    }
}