package com.wdtt.plus.account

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
}
