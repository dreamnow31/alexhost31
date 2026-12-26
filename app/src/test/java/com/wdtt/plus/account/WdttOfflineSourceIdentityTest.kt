package com.wdtt.plus.account

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Test

class WdttOfflineSourceIdentityTest {
    @Test
    fun identicalEncryptedDocumentsProduceTheSameSourceNamespace() {
        val document = ByteArray(4096) { (it % 251).toByte() }
        assertEquals(stableWdttOfflineSourceId(document), stableWdttOfflineSourceId(document.copyOf()))
    }

    @Test
    fun differentBackupGenerationsFromTheSameHostShareOneSourceNamespace() {
        val firstExport = ByteArray(128) { (it + 1).toByte() }
        val secondExport = ByteArray(256) { (it + 3).toByte() }
        assertEquals(
            stableWdttOfflineSourceId(firstExport, "Legacy.Example.com."),
            stableWdttOfflineSourceId(secondExport, "legacy.example.com"),
        )
    }

    @Test
    fun equivalentIpHostSpellingsShareOneNamespace() {
        val export = ByteArray(128) { (it + 1).toByte() }
        assertEquals(
            stableWdttOfflineSourceId(export, "192.168.001.010"),
            stableWdttOfflineSourceId(export, "192.168.1.10"),
        )
        assertEquals(
            stableWdttOfflineSourceId(export, "2001:0db8:0:0:0:0:0:1"),
            stableWdttOfflineSourceId(export, "2001:db8::1"),
        )
    }

    @Test
    fun differentSourceHostsProduceDifferentNamespaces() {
        val export = ByteArray(128) { it.toByte() }
        assertNotEquals(
            stableWdttOfflineSourceId(export, "legacy-a.example.com"),
            stableWdttOfflineSourceId(export, "legacy-b.example.com"),
        )
    }

    @Test
    fun changedEncryptedDocumentProducesANewSourceNamespace() {
        val first = ByteArray(128) { it.toByte() }
        val second = first.copyOf().also { it[it.lastIndex] = (it.last().toInt() xor 1).toByte() }
        assertNotEquals(stableWdttOfflineSourceId(first), stableWdttOfflineSourceId(second))
    }

    @Test
    fun sourceNamespaceDoesNotExposeRawDocumentContent() {
        val document = "legacy-client-secret".toByteArray()
        val sourceId = stableWdttOfflineSourceId(document)
        assertEquals(40, sourceId.length)
        assertEquals("offline-", sourceId.take(8))
        assertEquals(-1, sourceId.indexOf("legacy-client-secret"))
    }
}
