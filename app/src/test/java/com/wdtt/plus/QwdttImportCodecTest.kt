package com.wdtt.plus

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.Base64

class QwdttImportCodecTest {
    @Test
    fun parsesQwdttDeepLinkAndUsesWdttDefaultPorts() {
        val result = QwdttImportCodec.parse(
            "qwdtt://config?name=Home&peer=203.0.113.8%3A56010&hashes=8UkewARpV0aJoWheFZlR942el6unTZvhneulo-eU8gA&workers=18&port=9100&pass=secret"
        )
        assertNotNull(result)
        assertTrue(result!!.recognized)
        val parts = WdttDeepLink.parse(result.connectionLink.orEmpty())
        assertNotNull(parts)
        assertEquals("203.0.113.8", parts!!.host)
        assertEquals(56010, parts.dtlsPort)
        assertEquals(56001, parts.wgPort)
        assertEquals(9100, parts.localPort)
        assertEquals("secret", parts.password)
        assertEquals("8UkewARpV0aJoWheFZlR942el6unTZvhneulo-eU8gA", parts.hashes)
        assertEquals("Home", parts.profileName)
    }

    @Test
    fun extractsQwdttLinkFromSharedMessageText() {
        val result = QwdttImportCodec.parse(
            "Новая конфигурация: qwdtt://config?peer=203.0.113.8%3A56000&pass=secret"
        )
        assertNotNull(result)
        assertNotNull(WdttDeepLink.parse(result!!.connectionLink.orEmpty(), allowMissingHashes = true))
    }

    @Test
    fun parsesQwdttJsonAliasesAndOptionalExplicitWireguardPort() {
        val result = QwdttImportCodec.parse(
            """{"name":"Office","peer":"vpn.example.net:56020","vkHashes":"8UkewARpV0aJoWheFZlR942el6unTZvhneulo-eU8gA,8UkewARpV0aJoWheFZlR942el6unTZvhneulo-eU8gA","workersPerHash":18,"listenPort":9200,"pass":"secret2","wgPort":56031}"""
        )
        assertNotNull(result)
        val parts = WdttDeepLink.parse(result!!.connectionLink.orEmpty())
        assertNotNull(parts)
        assertEquals("vpn.example.net", parts!!.host)
        assertEquals(56020, parts.dtlsPort)
        assertEquals(56031, parts.wgPort)
        assertEquals(9200, parts.localPort)
        assertEquals("8UkewARpV0aJoWheFZlR942el6unTZvhneulo-eU8gA", parts.hashes)
        assertEquals("secret2", parts.password)
    }

    @Test
    fun parsesBase64EncodedQwdttJson() {
        val json = """{"name":"Base64","peer":"192.0.2.5:56000","hashes":"8UkewARpV0aJoWheFZlR942el6unTZvhneulo-eU8gA","workers":9,"port":9000,"password":"secret"}"""
        val encoded = Base64.getEncoder().encodeToString(json.toByteArray())
        val result = QwdttImportCodec.parse(encoded)
        assertNotNull(result)
        assertNotNull(WdttDeepLink.parse(result!!.connectionLink.orEmpty()))
    }

    @Test
    fun rejectsMultiProfileSubscriptionInsteadOfSilentlyDroppingProfiles() {
        val result = QwdttImportCodec.parse(
            """{"subscriptionName":"Fleet","profiles":[{"peer":"192.0.2.1:56000","password":"one"},{"peer":"192.0.2.2:56000","password":"two"}]}"""
        )
        assertNotNull(result)
        assertNull(result!!.connectionLink)
        assertTrue(result.error.orEmpty().contains("несколькими профилями"))
    }

    @Test
    fun rejectsMissingPasswordAndUnsafePeer() {
        val missingPassword = QwdttImportCodec.parse(
            """{"name":"Bad","peer":"192.0.2.1:56000","hashes":"h"}"""
        )
        assertNull(missingPassword!!.connectionLink)
        val unsafePeer = QwdttImportCodec.parse(
            """{"name":"Bad","peer":"user:pass@192.0.2.1:56000","password":"secret"}"""
        )
        assertNull(unsafePeer!!.connectionLink)
    }

    @Test
    fun ignoresUnrelatedJson() {
        assertNull(QwdttImportCodec.parse("""{"hello":"world"}"""))
    }
}
