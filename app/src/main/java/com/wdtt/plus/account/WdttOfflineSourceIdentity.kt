package com.wdtt.plus.account

import java.security.MessageDigest

/** Stable for repeat selections of the same encrypted export; contains no source credentials. */
internal fun stableWdttOfflineSourceId(document: ByteArray): String {
    require(document.isNotEmpty() && document.size <= MAX_WDTT_OFFLINE_DOCUMENT_BYTES)
    val digest = MessageDigest.getInstance("SHA-256").digest(document)
    return try {
        "offline-" + digest.take(16).joinToString("") { "%02x".format(it.toInt() and 0xff) }
    } finally {
        digest.fill(0)
    }
}
