package com.wdtt.plus.account

import java.security.MessageDigest
import java.util.Locale

/**
 * Stable across different backup exports from the same validated source host.
 * Plain JSON exports without source_host fall back to the exact document digest.
 */
internal fun stableWdttOfflineSourceId(document: ByteArray, sourceHost: String? = null): String {
    require(document.isNotEmpty() && document.size <= WdttOfflineBackupDecryptor.MAX_DOCUMENT_BYTES)
    val normalizedHost = sourceHost
        ?.trim()
        ?.removeSuffix(".")
        ?.lowercase(Locale.ROOT)
        ?.takeIf { it.isNotBlank() && it.length <= 253 }
        ?.let(::canonicalizeWdttSourceHost)
    val material = normalizedHost?.let { "host:$it".toByteArray(Charsets.UTF_8) } ?: document
    val digest = MessageDigest.getInstance("SHA-256").digest(material)
    try {
        return "offline-" + digest.take(16).joinToString("") { "%02x".format(it.toInt() and 0xff) }
    } finally {
        digest.fill(0)
        if (material !== document) material.fill(0)
    }
}


private fun canonicalizeWdttSourceHost(host: String): String {
    if (host.contains(':')) {
        val canonicalAddress = requireNotNull(java.net.InetAddress.getByName(host).hostAddress)
        return canonicalAddress.lowercase(Locale.ROOT)
    }
    if (host.matches(Regex("^[0-9.]+$"))) {
        return host.split('.').joinToString(".") { it.toInt().toString() }
    }
    return host
}
