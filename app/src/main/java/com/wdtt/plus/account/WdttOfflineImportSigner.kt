package com.wdtt.plus.account

import java.io.ByteArrayOutputStream
import java.time.Instant
import javax.crypto.Mac
import javax.crypto.SecretKey
import javax.crypto.spec.SecretKeySpec

/**
 * Exact Android counterpart of accountapi.wdttOfflineRecordSignaturePayload.
 * Keep field order and UTF-8 byte-length framing in lockstep with the Go API.
 */
internal data class WdttOfflineImportRecord(
    val sourceKey: String,
    val username: String,
    val displayName: String,
    val active: Boolean,
    val activeKnown: Boolean,
    val expiryNeedsReview: Boolean,
    val boundDevices: Int,
    val billableDevices: Int,
    val extraDeviceMonthlyKopecks: Long,
    val sourceDeviceLimit: Int,
    val targetDeviceLimit: Int,
    val quotaBytes: Long,
    val trafficUsedBytes: Long,
    val trafficUsedKnown: Boolean,
    val trafficUsedLabel: String,
    val maxDownMbps: Double,
    val maxUpMbps: Double,
    val requiresPasswordReset: Boolean,
    val duplicate: Boolean,
    val importable: Boolean,
    val expiresAt: Instant?,
    val deviceIds: List<String>,
)

internal object WdttOfflineImportSigner {
    fun sign(
        identityKey: SecretKey,
        sourceNamespace: String,
        record: WdttOfflineImportRecord,
    ): String {
        require(identityKey.algorithm.equals("HmacSHA256", ignoreCase = true))
        require(sourceNamespace.matches(Regex("offline-[0-9a-f]{32}")))
        val payload = signaturePayload(sourceNamespace, record)
        val encodedKey = identityKey.encoded
            ?: throw IllegalArgumentException("offline WDTT identity key is not exportable")
        val mac = Mac.getInstance("HmacSHA256")
        var signature: ByteArray? = null
        try {
            mac.init(SecretKeySpec(encodedKey, "HmacSHA256"))
            signature = mac.doFinal(payload)
            return signature.joinToString("") {
                (it.toInt() and 0xff).toString(16).padStart(2, '0')
            }
        } finally {
            payload.fill(0)
            encodedKey.fill(0)
            signature?.fill(0)
            mac.reset()
        }
    }

    internal fun signaturePayload(
        sourceNamespace: String,
        record: WdttOfflineImportRecord,
    ): ByteArray {
        require(record.maxDownMbps.isFinite() && record.maxUpMbps.isFinite())
        val fields = buildList {
            add(sourceNamespace)
            add(record.sourceKey)
            add(record.username)
            add(record.displayName)
            add(record.active.toString())
            add(record.activeKnown.toString())
            add(record.expiryNeedsReview.toString())
            add(record.boundDevices.toString())
            add(record.billableDevices.toString())
            add(record.extraDeviceMonthlyKopecks.toString())
            add(record.sourceDeviceLimit.toString())
            add(record.targetDeviceLimit.toString())
            add(record.quotaBytes.toString())
            add(record.trafficUsedBytes.toString())
            add(record.trafficUsedKnown.toString())
            add(record.trafficUsedLabel)
            add(java.lang.Long.toHexString(java.lang.Double.doubleToRawLongBits(record.maxDownMbps)))
            add(java.lang.Long.toHexString(java.lang.Double.doubleToRawLongBits(record.maxUpMbps)))
            add(record.requiresPasswordReset.toString())
            add(record.duplicate.toString())
            add(record.importable.toString())
            add(record.expiresAt?.epochSecond?.toString().orEmpty())
            // Go sort.Strings compares UTF-8 bytes; Kotlin String.compareTo compares UTF-16.
            // Sort encoded bytes explicitly so non-BMP identifiers produce identical signatures.
            val sortedDeviceIds = record.deviceIds.sortedWith(::compareUtf8Bytes)
            add(sortedDeviceIds.size.toString())
            addAll(sortedDeviceIds)
        }
        val output = ByteArrayOutputStream()
        fields.forEach { field ->
            val bytes = field.toByteArray(Charsets.UTF_8)
            output.write(bytes.size.toString().toByteArray(Charsets.US_ASCII))
            output.write(':'.code)
            output.write(bytes)
            bytes.fill(0)
        }
        return output.toByteArray()
    }

    private fun compareUtf8Bytes(left: String, right: String): Int {
        val leftBytes = left.toByteArray(Charsets.UTF_8)
        val rightBytes = right.toByteArray(Charsets.UTF_8)
        try {
            val commonLength = minOf(leftBytes.size, rightBytes.size)
            for (index in 0 until commonLength) {
                val difference = (leftBytes[index].toInt() and 0xff) - (rightBytes[index].toInt() and 0xff)
                if (difference != 0) return difference
            }
            return leftBytes.size.compareTo(rightBytes.size)
        } finally {
            leftBytes.fill(0)
            rightBytes.fill(0)
        }
    }
}
