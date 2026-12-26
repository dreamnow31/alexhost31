package com.wdtt.plus

import java.nio.charset.StandardCharsets
import java.security.MessageDigest
import java.time.Instant

/**
 * Stable digest of the exact non-secret TARVIS staging payload.
 *
 * The digest is used only as a local lookup key for a durable idempotency token;
 * it contains no raw source credentials or legacy client identifiers.
 */
internal fun tarvisImportRequestFingerprint(
    targetRegionId: String,
    targetPlanId: String,
    durationDays: Int,
    preview: TarvisImportPreview,
): String {
    require(targetRegionId.isNotBlank())
    require(targetPlanId.isNotBlank())
    require(durationDays in 1..3650)

    val canonical = buildString {
        appendPart(targetRegionId)
        appendPart(targetPlanId)
        appendPart(durationDays.toString())
        appendPart(preview.sourceFormatVersion.toString())
        appendPart(preview.clients.size.toString())
        preview.clients.forEach { client ->
            appendPart(client.sourceRecordSha256)
            appendPart(client.label)
            appendPart(client.accessStatus)
            appendPart(client.expiresAtUnix?.let { Instant.ofEpochSecond(it).toString() })
            appendPart(client.downBytes.toString())
            appendPart(client.upBytes.toString())
            appendPart(client.downloadKbps.toString())
            appendPart(client.uploadKbps.toString())
            appendPart(client.quotaMode)
            appendPart(client.quotaBytes?.toString())
            appendPart(client.downloadQuotaBytes?.toString())
            appendPart(client.uploadQuotaBytes?.toString())
        }
    }
    return MessageDigest.getInstance("SHA-256")
        .digest(canonical.toByteArray(StandardCharsets.UTF_8))
        .joinToString("") { byte -> "%02x".format(byte.toInt() and 0xff) }
}

private fun StringBuilder.appendPart(value: String?) {
    if (value == null) {
        append("-1:")
    } else {
        append(value.length).append(':').append(value)
    }
}
