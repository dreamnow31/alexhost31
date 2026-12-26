package com.wdtt.plus.account

import javax.crypto.SecretKey

/**
 * Short-lived HMAC key material returned by the authenticated Account API.
 * The backing bytes are cleared immediately after preview construction.
 */
internal class WipingHmacKey(private val material: ByteArray) : SecretKey {
    @Volatile
    private var cleared = false

    override fun getAlgorithm(): String = "HmacSHA256"
    override fun getFormat(): String = "RAW"
    override fun getEncoded(): ByteArray? = if (cleared) null else material

    fun clear() {
        cleared = true
        material.fill(0)
    }
}
