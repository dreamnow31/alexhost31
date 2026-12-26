package com.wdtt.plus.account

import java.io.ByteArrayOutputStream
import java.io.NotSerializableException
import java.io.ObjectOutputStream
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class WdttOfflineIdentityKeyTest {
    @Test
    fun keyCanBeDestroyedAndNoLongerExportsMaterial() {
        val bytes = ByteArray(32) { (it + 1).toByte() }
        val key = WdttOfflineIdentityKey(bytes)
        assertFalse(key.isDestroyed)
        assertArrayEquals(bytes, key.encoded)
        key.destroy()
        assertTrue(key.isDestroyed)
        assertThrows(IllegalStateException::class.java) { key.encoded }
        bytes.fill(0)
    }

    @Test
    fun rejectsIncorrectKeyLength() {
        assertThrows(IllegalArgumentException::class.java) {
            WdttOfflineIdentityKey(ByteArray(31))
        }
    }

    @Test
    fun keyCannotBeSerializedThroughSecretKeySerializableContract() {
        val key = WdttOfflineIdentityKey(ByteArray(32) { 7 })
        try {
            val output = ObjectOutputStream(ByteArrayOutputStream())
            assertThrows(NotSerializableException::class.java) {
                output.writeObject(key)
            }
        } finally {
            key.destroy()
        }
    }
}