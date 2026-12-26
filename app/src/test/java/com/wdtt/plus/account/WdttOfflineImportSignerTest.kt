package com.wdtt.plus.account

import org.junit.Assert.assertEquals
import org.junit.Test
import java.time.Instant
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec

class WdttOfflineImportSignerTest {
    @Test
    fun payloadMatchesGoFieldOrderLengthPrefixesAndSortedDeviceIds() {
        val record = WdttOfflineImportRecord(
            sourceKey = "a".repeat(64),
            username = "wdtt_aaaaaaaaaaaaaaaaaaaa",
            displayName = "Клиент",
            active = true,
            activeKnown = true,
            expiryNeedsReview = false,
            boundDevices = 2,
            billableDevices = 0,
            extraDeviceMonthlyKopecks = 0L,
            sourceDeviceLimit = 5,
            targetDeviceLimit = 5,
            quotaBytes = 1_000L,
            trafficUsedBytes = 250L,
            trafficUsedKnown = true,
            trafficUsedLabel = "250 B",
            maxDownMbps = 12.5,
            maxUpMbps = 3.0,
            requiresPasswordReset = true,
            duplicate = false,
            importable = true,
            expiresAt = Instant.ofEpochSecond(1_800_000_000L),
            // Go sorts UTF-8 bytes; this order differs from Kotlin UTF-16 for U+10000 and U+E000.
            deviceIds = listOf("\uD800\uDC00", "\uE000"),
        )
        val namespace = "offline-" + "b".repeat(32)
        val fields = listOf(
            namespace,
            "a".repeat(64),
            "wdtt_aaaaaaaaaaaaaaaaaaaa",
            "Клиент",
            "true",
            "true",
            "false",
            "2",
            "0",
            "0",
            "5",
            "5",
            "1000",
            "250",
            "true",
            "250 B",
            java.lang.Long.toHexString(java.lang.Double.doubleToRawLongBits(12.5)),
            java.lang.Long.toHexString(java.lang.Double.doubleToRawLongBits(3.0)),
            "true",
            "false",
            "true",
            "1800000000",
            "2",
            "\uE000",
            "\uD800\uDC00",
        )
        val expected = fields.joinToString("") { "${it.toByteArray(Charsets.UTF_8).size}:$it" }
        val payload = WdttOfflineImportSigner.signaturePayload(namespace, record)
        assertEquals(expected, String(payload, Charsets.UTF_8))
        payload.fill(0)
    }

    @Test
    fun signatureIsHmacSha256OverTheExactGoCompatiblePayload() {
        val namespace = "offline-" + "c".repeat(32)
        val keyBytes = ByteArray(32) { (it + 11).toByte() }
        val key = SecretKeySpec(keyBytes, "HmacSHA256")
        val record = WdttOfflineImportRecord(
            sourceKey = "d".repeat(64),
            username = "wdtt_dddddddddddddddddddd",
            displayName = "Family",
            active = true,
            activeKnown = true,
            expiryNeedsReview = false,
            boundDevices = 1,
            billableDevices = 0,
            extraDeviceMonthlyKopecks = 0,
            sourceDeviceLimit = 5,
            targetDeviceLimit = 5,
            quotaBytes = 0,
            trafficUsedBytes = 0,
            trafficUsedKnown = false,
            trafficUsedLabel = "",
            maxDownMbps = 0.0,
            maxUpMbps = 0.0,
            requiresPasswordReset = true,
            duplicate = false,
            importable = true,
            expiresAt = null,
            deviceIds = emptyList(),
        )
        val payload = WdttOfflineImportSigner.signaturePayload(namespace, record)
        val mac = Mac.getInstance("HmacSHA256")
        mac.init(key)
        val expected = mac.doFinal(payload).joinToString("") {
            (it.toInt() and 0xff).toString(16).padStart(2, '0')
        }
        assertEquals(expected, WdttOfflineImportSigner.sign(key, namespace, record))
        payload.fill(0)
        keyBytes.fill(0)
    }

    @Test
    fun rejectsNonFiniteRateValuesAndInvalidNamespaces() {
        val key = SecretKeySpec(ByteArray(32) { 1 }, "HmacSHA256")
        val valid = WdttOfflineImportRecord(
            sourceKey = "e".repeat(64),
            username = "wdtt_eeeeeeeeeeeeeeeeeeee",
            displayName = "Account",
            active = true,
            activeKnown = true,
            expiryNeedsReview = false,
            boundDevices = 0,
            billableDevices = 0,
            extraDeviceMonthlyKopecks = 0,
            sourceDeviceLimit = 1,
            targetDeviceLimit = 1,
            quotaBytes = 0,
            trafficUsedBytes = 0,
            trafficUsedKnown = false,
            trafficUsedLabel = "",
            maxDownMbps = 0.0,
            maxUpMbps = 0.0,
            requiresPasswordReset = true,
            duplicate = false,
            importable = true,
            expiresAt = null,
            deviceIds = emptyList(),
        )
        try {
            WdttOfflineImportSigner.sign(key, "offline-invalid", valid)
            throw AssertionError("invalid namespaces must be rejected")
        } catch (_: IllegalArgumentException) {
        }
        try {
            WdttOfflineImportSigner.signaturePayload(
                "offline-" + "f".repeat(32),
                valid.copy(maxDownMbps = Double.NaN),
            )
            throw AssertionError("non-finite rate values must be rejected")
        } catch (_: IllegalArgumentException) {
        }
    }
}
