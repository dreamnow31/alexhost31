package com.wdtt.plus.account

import androidx.test.ext.junit.runners.AndroidJUnit4
import java.security.KeyStore
import javax.crypto.Mac
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class WdttIdentityKeyInstrumentedTest {
    @Test
    fun identityKeyRemainsStableAndNonExportableAcrossLookups() {
        val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        val first = WdttIdentityKey.getOrCreate()
        val second = WdttIdentityKey.getOrCreate()

        assertTrue(store.containsAlias(WdttIdentityKey.ALIAS))
        assertEquals("HmacSHA256", first.algorithm)
        assertEquals(first.algorithm, second.algorithm)
        assertNull(first.encoded)
        assertNull(second.encoded)

        val payload = "alexhost31-wdtt-identity-test".toByteArray(Charsets.UTF_8)
        val firstMac = Mac.getInstance("HmacSHA256").run {
            init(first)
            doFinal(payload)
        }
        val secondMac = Mac.getInstance("HmacSHA256").run {
            init(second)
            doFinal(payload)
        }
        assertArrayEquals(firstMac, secondMac)
    }
}
