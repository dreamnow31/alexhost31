package com.wdtt.plus.account

import org.json.JSONArray
import org.json.JSONObject
import javax.crypto.Mac
import javax.crypto.SecretKey
import javax.crypto.spec.SecretKeySpec
import java.time.Instant
import java.time.LocalDate

internal data class WdttOfflinePreview(
    val totalClients: Int,
    val activeClients: Int,
    val expiredClients: Int,
    val disabledClients: Int,
    val reviewClients: Int,
    val boundDevices: Int,
    val deviceRecords: Int,
    val clients: List<WdttOfflinePreviewClient>,
)

internal data class WdttOfflinePreviewClient(
    val sourceFingerprint: String,
    val label: String,
    val accessStatus: String,
    val expiresAtEpochSeconds: Long?,
    val neverExpires: Boolean,
    val hasBoundDevice: Boolean,
    val deviceFingerprint: String?,
    val deviceFound: Boolean,
    val deviceName: String,
    val deviceModel: String,
    val downBytes: Long,
    val upBytes: Long,
    val quotaMode: String,
    val quotaBytes: Long,
    val downloadQuotaBytes: Long,
    val uploadQuotaBytes: Long,
    val usedBytes: Long,
    val downloadUsedBytes: Long,
    val uploadUsedBytes: Long,
    val downloadKbps: Long,
    val uploadKbps: Long,
    val quotaHeld: Boolean,
    val trafficDays: Int,
    val activeKnown: Boolean,
    val expiryNeedsReview: Boolean,
    val deviceIds: List<String>,
    val boundDevices: Int,
    val sourceDeviceLimit: Int,
    val quotaBytesForImport: Long,
    val quotaMetadataConsistent: Boolean,
    val trafficUsedBytes: Long,
    val trafficMetadataConsistent: Boolean,
    val trafficUsedKnown: Boolean,
    val trafficUsedLabel: String,
    val maxDownMbps: Double,
    val maxUpMbps: Double,
    val speedMetadataConsistent: Boolean,
    val importable: Boolean,
)

internal object WdttOfflineBackupPreviewBuilder {
    private const val MAX_CLIENTS = 500
    private const val MAX_DEVICE_RECORDS = 2048
    private const val MAX_TRAFFIC_DAYS = 3660
    private const val MAX_QUOTA_BYTES = 1_000_000_000_000_000L
    private const val MAX_RATE_KBPS = 10_000_000L
    private const val MAX_COUNTER_BYTES = Long.MAX_VALUE / 4
    private const val MAX_UNIX_SECONDS = 253_402_300_799L

    /** Parses an allowlist only. Passwords, hashes, tokens, IPs and VPN keys never enter the result. */
    fun build(
        database: ByteArray,
        sourceId: String,
        identityKey: SecretKey,
        asOfEpochSeconds: Long = Instant.now().epochSecond,
    ): WdttOfflinePreview {
        require(database.isNotEmpty() && database.size <= 5_000_000)
            require(sourceId.matches(Regex("[a-z0-9][a-z0-9._-]{1,63}")))
            require(identityKey.algorithm.equals("HmacSHA256", ignoreCase = true))
            require(asOfEpochSeconds >= 0L && asOfEpochSeconds <= MAX_UNIX_SECONDS)

            val root = JSONObject(decodeWdttJsonUtf8(database))
            // The legacy main password is only type-checked; its value is never read or returned.
            require(root.opt("main_password") is String)
            val passwords = root.opt("passwords") as? JSONObject ?: throw IllegalArgumentException()
            val devices = root.opt("devices") as? JSONObject ?: throw IllegalArgumentException()
            require(passwords.length() <= MAX_CLIENTS && devices.length() <= MAX_DEVICE_RECORDS)

            val deviceKeys = devices.keys()
            while (deviceKeys.hasNext()) {
                val id = deviceKeys.next()
                require(id.isNotBlank())
                require(devices.opt(id) is JSONObject)
            }

            val sourceKeys = mutableListOf<String>()
            val keys = passwords.keys()
            while (keys.hasNext()) sourceKeys += keys.next()
            require(sourceKeys.all { sourceKey ->
                val encoded = sourceKey.toByteArray(Charsets.UTF_8)
                try {
                    encoded.size in 1..256
                } finally {
                    encoded.fill(0)
                }
            })
            sourceKeys.sort()

            val boundDeviceFingerprints = HashSet<String>()
            var active = 0
            var expired = 0
            var disabled = 0
            var review = 0
            val result = ArrayList<WdttOfflinePreviewClient>(sourceKeys.size)

            for (sourceKey in sourceKeys) {
                val record = passwords.opt(sourceKey) as? JSONObject ?: throw IllegalArgumentException()
                val rawLimits = record.opt("limits")
                val limits = when (rawLimits) {
                    null, JSONObject.NULL -> JSONObject()
                    is JSONObject -> rawLimits
                    else -> throw IllegalArgumentException()
                }
                val expiryKnown = record.has("expires_at")
                val expiresAt = exactLong(record, "expires_at", 0L)
                require(expiresAt in 0L..MAX_UNIX_SECONDS)
                val downBytes = exactLong(record, "down_bytes", 0L)
                val upBytes = exactLong(record, "up_bytes", 0L)
                require(downBytes in 0L..MAX_COUNTER_BYTES && upBytes in 0L..MAX_COUNTER_BYTES)

                val quotaMode = exactString(limits, "quota_mode", "")
                require(quotaMode.isEmpty() || quotaMode == "total" || quotaMode == "split")
                val quotaHeld = exactBoolean(limits, "quota_held", false)
                val quotaBytes = exactLong(limits, "quota_bytes", 0L)
                val downloadQuota = exactLong(limits, "download_quota_bytes", 0L)
                val uploadQuota = exactLong(limits, "upload_quota_bytes", 0L)
                val usedBytes = exactLong(limits, "used_bytes", 0L)
                val downloadUsed = exactLong(limits, "download_used_bytes", 0L)
                val uploadUsed = exactLong(limits, "upload_used_bytes", 0L)
                val downloadKbps = exactLong(limits, "download_kbps", 0L)
                val uploadKbps = exactLong(limits, "upload_kbps", 0L)
                require(quotaBytes in 0L..MAX_QUOTA_BYTES)
                require(downloadQuota in 0L..MAX_QUOTA_BYTES && uploadQuota in 0L..MAX_QUOTA_BYTES)
                require(usedBytes in 0L..MAX_COUNTER_BYTES)
                require(downloadUsed >= 0L && uploadUsed >= 0L &&
                    downloadUsed <= usedBytes && uploadUsed <= usedBytes - downloadUsed)
                require(downloadKbps in 0L..MAX_RATE_KBPS && uploadKbps in 0L..MAX_RATE_KBPS)

                val traffic = record.opt("traffic")
                val trafficArray = when (traffic) {
                    null, JSONObject.NULL -> JSONArray()
                    is JSONArray -> traffic
                    else -> throw IllegalArgumentException()
                }
                require(trafficArray.length() <= MAX_TRAFFIC_DAYS)
                for (index in 0 until trafficArray.length()) {
                    val day = trafficArray.optJSONObject(index) ?: throw IllegalArgumentException()
                    val date = exactString(day, "date", "")
                    LocalDate.parse(date)
                    val dayDown = exactLong(day, "down_bytes", 0L)
                    val dayUp = exactLong(day, "up_bytes", 0L)
                    require(dayDown in 0L..MAX_COUNTER_BYTES && dayUp in 0L..MAX_COUNTER_BYTES)
                }

                val rawDeviceId = exactString(record, "device_id", "").trim()
                val deviceIds = parseDeviceIds(record, rawDeviceId)
                val hasDevice = deviceIds.isNotEmpty()
                val deviceFingerprint = deviceIds.firstOrNull()?.let { id ->
                    keyedFingerprint(identityKey, sourceId, "device", id)
                }
                deviceIds.forEach { id ->
                    boundDeviceFingerprints += keyedFingerprint(identityKey, sourceId, "device", id)
                }
                val declaredBoundDevices = exactLong(record, "devices_bound", deviceIds.size.toLong())
                require(declaredBoundDevices in 0L..10_000L)
                val boundDevices = maxOf(deviceIds.size.toLong(), declaredBoundDevices).toInt()
                val sourceDeviceLimitValue = exactLong(record, "max_devices", 0L)
                require(sourceDeviceLimitValue in 0L..10_000L)
                val sourceDeviceLimit = sourceDeviceLimitValue.toInt()
                val totalBytes = exactLong(record, "total_bytes", 0L)
                val totalGb = exactDouble(record, "total_gb", 0.0)
                require(totalBytes in 0L..MAX_QUOTA_BYTES && totalGb in 0.0..1_000_000.0)
                val totalGbBytes = if (totalGb > 0.0) {
                    java.math.BigDecimal.valueOf(totalGb)
                        .multiply(java.math.BigDecimal("1000000000"))
                        .setScale(0, java.math.RoundingMode.HALF_UP)
                        .longValueExact()
                } else 0L
                val quotaCandidates = buildList {
                    if (totalBytes > 0L) add(totalBytes)
                    if (totalGbBytes > 0L) add(totalGbBytes)
                    if (quotaMode == "total" && quotaBytes > 0L) add(quotaBytes)
                }
                val quotaMetadataConsistent = quotaCandidates.distinct().size <= 1
                val quotaBytesForImport = quotaCandidates.firstOrNull() ?: 0L
                require(quotaBytesForImport in 0L..MAX_QUOTA_BYTES)
                val quotaSemanticsSupported = quotaMode != "split" &&
                    !quotaHeld &&
                    quotaMetadataConsistent &&
                    !(quotaMode.isEmpty() && quotaBytes > 0L && totalBytes == 0L && totalGbBytes == 0L)
                val trafficUsedField = exactLong(record, "traffic_used_bytes", 0L)
                val trafficUsedLegacyField = exactLong(record, "traffic_used", 0L)
                val hasTrafficUsedField = record.has("traffic_used_bytes") && !record.isNull("traffic_used_bytes")
                val hasTrafficUsedLegacyField = record.has("traffic_used") && !record.isNull("traffic_used")
                val hasLimitsUsedField = limits.has("used_bytes") && !limits.isNull("used_bytes")
                val trafficCandidates = buildList {
                    if (hasTrafficUsedField) add(trafficUsedField)
                    if (hasTrafficUsedLegacyField) add(trafficUsedLegacyField)
                    if (hasLimitsUsedField) add(usedBytes)
                    if (record.has("down_bytes") && !record.isNull("down_bytes") &&
                        record.has("up_bytes") && !record.isNull("up_bytes")
                    ) add(Math.addExact(downBytes, upBytes))
                }
                val trafficMetadataConsistent = trafficCandidates.distinct().size <= 1
                val hasDownBytes = record.has("down_bytes") && !record.isNull("down_bytes")
                val hasUpBytes = record.has("up_bytes") && !record.isNull("up_bytes")
                val directionalTrafficKnown = hasDownBytes && hasUpBytes
                val trafficUsedBytes = when {
                    hasTrafficUsedField -> trafficUsedField
                    hasTrafficUsedLegacyField -> trafficUsedLegacyField
                    hasLimitsUsedField -> usedBytes
                    directionalTrafficKnown -> Math.addExact(downBytes, upBytes)
                    else -> 0L
                }
                require(trafficUsedBytes in 0L..((1L shl 61) - 1))
                val trafficUsedKnown = hasTrafficUsedField || hasTrafficUsedLegacyField ||
                    hasLimitsUsedField || directionalTrafficKnown
                val trafficUsedLabel = safeTrafficLabel(exactString(record, "traffic_used_fmt", ""))
                val hasMaxDownMbps = record.has("max_down_mbps") && !record.isNull("max_down_mbps")
                val hasMaxUpMbps = record.has("max_up_mbps") && !record.isNull("max_up_mbps")
                val nestedDownMbps = downloadKbps / 1000.0
                val nestedUpMbps = uploadKbps / 1000.0
                val declaredMaxDownMbps = exactDouble(record, "max_down_mbps", nestedDownMbps)
                val declaredMaxUpMbps = exactDouble(record, "max_up_mbps", nestedUpMbps)
                val speedMetadataConsistent =
                    (!hasMaxDownMbps || !limits.has("download_kbps") || limits.isNull("download_kbps") ||
                        kotlin.math.abs(declaredMaxDownMbps - nestedDownMbps) <= 0.000000001) &&
                    (!hasMaxUpMbps || !limits.has("upload_kbps") || limits.isNull("upload_kbps") ||
                        kotlin.math.abs(declaredMaxUpMbps - nestedUpMbps) <= 0.000000001)
                val maxDownMbps = declaredMaxDownMbps
                val maxUpMbps = declaredMaxUpMbps
                require(maxDownMbps in 0.0..10_000.0 && maxUpMbps in 0.0..10_000.0)
                var deviceFound = false
                var deviceName = ""
                var deviceModel = ""
                if (hasDevice && devices.has(rawDeviceId)) {
                    val device = devices.opt(rawDeviceId) as? JSONObject ?: throw IllegalArgumentException()
                    deviceFound = true
                    deviceName = safeLabel(exactString(device, "name", ""))
                    deviceModel = safeLabel(exactString(device, "model", ""))
                }

                // Missing status/expiry is not proof of an active, perpetual account.
                // Explicit null expiry is the legacy representation of no expiry.
                val statusKnown = record.has("is_deactivated") && !record.isNull("is_deactivated")
                val isDeactivated = exactBoolean(record, "is_deactivated", false)
                val neverExpires = expiryKnown && (record.isNull("expires_at") || expiresAt == 0L)
                val status = when {
                    statusKnown && isDeactivated -> "disabled"
                    expiryKnown && expiresAt > 0L && asOfEpochSeconds >= expiresAt -> "expired"
                    !statusKnown || !expiryKnown -> "unknown"
                    else -> "active"
                }
                val importable = status == "active" &&
                    sourceDeviceLimit in 1..20 &&
                    boundDevices <= sourceDeviceLimit &&
                    boundDevices <= 20 &&
                    deviceIds.size <= 20 &&
                    quotaSemanticsSupported &&
                    trafficMetadataConsistent &&
                    speedMetadataConsistent
                when (status) {
                    "active" -> active++
                    "expired" -> expired++
                    "disabled" -> disabled++
                    else -> review++
                }
                result += WdttOfflinePreviewClient(
                    sourceFingerprint = keyedSourceFingerprint(identityKey, sourceId, sourceKey),
                    label = safeLabel(exactString(record, "label", "")),
                    accessStatus = status,
                    expiresAtEpochSeconds = expiresAt.takeIf { it > 0L },
                    neverExpires = neverExpires,
                    hasBoundDevice = hasDevice,
                    deviceFingerprint = deviceFingerprint,
                    deviceFound = deviceFound,
                    deviceName = deviceName,
                    deviceModel = deviceModel,
                    downBytes = downBytes,
                    upBytes = upBytes,
                    quotaMode = quotaMode,
                    quotaBytes = quotaBytes,
                    downloadQuotaBytes = downloadQuota,
                    uploadQuotaBytes = uploadQuota,
                    usedBytes = usedBytes,
                    downloadUsedBytes = downloadUsed,
                    uploadUsedBytes = uploadUsed,
                    downloadKbps = downloadKbps,
                    uploadKbps = uploadKbps,
                    quotaHeld = quotaHeld,
                    trafficDays = trafficArray.length(),
                    activeKnown = statusKnown,
                    expiryNeedsReview = !expiryKnown,
                    deviceIds = deviceIds,
                    boundDevices = boundDevices,
                    sourceDeviceLimit = sourceDeviceLimit,
                    quotaBytesForImport = quotaBytesForImport,
                    quotaMetadataConsistent = quotaMetadataConsistent,
                    trafficUsedBytes = trafficUsedBytes,
                    trafficMetadataConsistent = trafficMetadataConsistent,
                    trafficUsedKnown = trafficUsedKnown,
                    trafficUsedLabel = trafficUsedLabel,
                    maxDownMbps = maxDownMbps,
                    maxUpMbps = maxUpMbps,
                    speedMetadataConsistent = speedMetadataConsistent,
                    importable = importable,
                )
            }

        return WdttOfflinePreview(
            totalClients = result.size,
            activeClients = active,
            expiredClients = expired,
            disabledClients = disabled,
            reviewClients = review,
            boundDevices = boundDeviceFingerprints.size,
            deviceRecords = devices.length(),
            clients = result,
        )
    }

    private fun exactString(obj: JSONObject, key: String, default: String): String {
        if (!obj.has(key) || obj.isNull(key)) return default
        return obj.opt(key) as? String ?: throw IllegalArgumentException()
    }

    private fun exactBoolean(obj: JSONObject, key: String, default: Boolean): Boolean {
        if (!obj.has(key) || obj.isNull(key)) return default
        return obj.opt(key) as? Boolean ?: throw IllegalArgumentException()
    }

    private fun exactDouble(obj: JSONObject, key: String, default: Double): Double {
        if (!obj.has(key) || obj.isNull(key)) return default
        val value = obj.opt(key) as? Number ?: throw IllegalArgumentException()
        val parsed = value.toDouble()
        require(parsed.isFinite())
        return parsed
    }

    private fun parseDeviceIds(record: JSONObject, legacyDeviceId: String): List<String> {
        val result = LinkedHashSet<String>()
        val raw = record.opt("device_ids")
        if (raw != null && raw != JSONObject.NULL) {
            val array = raw as? JSONArray ?: throw IllegalArgumentException()
            require(array.length() <= 64)
            for (index in 0 until array.length()) {
                val id = array.opt(index) as? String ?: throw IllegalArgumentException()
                addValidatedDeviceId(result, id)
            }
        }
        if (legacyDeviceId.isNotEmpty()) addValidatedDeviceId(result, legacyDeviceId)
        return result.toList()
    }

    private fun addValidatedDeviceId(target: MutableSet<String>, value: String) {
        val id = value.trim()
        val encoded = id.toByteArray(Charsets.UTF_8)
        try {
            require(id.isNotEmpty() && encoded.size <= 128)
        } finally {
            encoded.fill(0)
        }
        target += id
        // Preserve larger legacy device lists in the local review; the commit gate rejects >20.
    }

    private fun safeTrafficLabel(value: String): String {
        val filtered = value.filterNot { it.isISOControl() }.trim()
        val bytes = filtered.toByteArray(Charsets.UTF_8)
        try {
            if (bytes.size <= 64) return filtered
        } finally {
            bytes.fill(0)
        }
        val output = StringBuilder()
        var size = 0
        for (codePoint in filtered.codePoints().toArray()) {
            val chars = String(Character.toChars(codePoint))
            val encoded = chars.toByteArray(Charsets.UTF_8)
            try {
                if (size + encoded.size > 64) break
                output.append(chars)
                size += encoded.size
            } finally {
                encoded.fill(0)
            }
        }
        return output.toString()
    }

    private fun exactLong(obj: JSONObject, key: String, default: Long): Long {
        if (!obj.has(key) || obj.isNull(key)) return default
        val value = obj.opt(key) as? Number ?: throw IllegalArgumentException()
        if (value is Double || value is Float) throw IllegalArgumentException()
        return try {
            java.math.BigDecimal(value.toString()).longValueExact()
        } catch (_: ArithmeticException) {
            throw IllegalArgumentException()
        } catch (_: NumberFormatException) {
            throw IllegalArgumentException()
        }
    }

    /**
     * Matches wdttimport.sourceKey on the API: HMAC-SHA256(key, namespace || NUL || raw value).
     * This is the exact fingerprint verified by the offline import transaction.
     */
    private fun keyedSourceFingerprint(key: SecretKey, sourceNamespace: String, rawSourceKey: String): String {
        val namespaceBytes = sourceNamespace.toByteArray(Charsets.UTF_8)
        val valueBytes = rawSourceKey.toByteArray(Charsets.UTF_8)
        var digest: ByteArray? = null
        val encodedKey = key.encoded ?: throw IllegalArgumentException("WDTT identity key is not exportable")
        val mac = Mac.getInstance("HmacSHA256")
        try {
            mac.init(SecretKeySpec(encodedKey, "HmacSHA256"))
            mac.update(namespaceBytes)
            mac.update(0)
            digest = mac.doFinal(valueBytes)
            return digest.joinToString("") { (it.toInt() and 0xff).toString(16).padStart(2, '0') }
        } finally {
            namespaceBytes.fill(0)
            valueBytes.fill(0)
            encodedKey.fill(0)
            digest?.fill(0)
            mac.reset()
        }
    }

    private fun keyedFingerprint(key: SecretKey, sourceId: String, kind: String, value: String): String {
        val sourceBytes = sourceId.toByteArray(Charsets.UTF_8)
        val kindBytes = kind.toByteArray(Charsets.UTF_8)
        val valueBytes = value.toByteArray(Charsets.UTF_8)
        var digest: ByteArray? = null
        val encodedKey = key.encoded ?: throw IllegalArgumentException("WDTT identity key is not exportable")
        val mac = Mac.getInstance("HmacSHA256")
        try {
            mac.init(SecretKeySpec(encodedKey, "HmacSHA256"))
            mac.update(sourceBytes)
            mac.update(0)
            mac.update(kindBytes)
            mac.update(0)
            digest = mac.doFinal(valueBytes)
            return digest.joinToString("") { (it.toInt() and 0xff).toString(16).padStart(2, '0') }
        } finally {
            sourceBytes.fill(0)
            encodedKey.fill(0)
            kindBytes.fill(0)
            valueBytes.fill(0)
            digest?.fill(0)
            mac.reset()
        }
    }

    private fun safeLabel(value: String): String {
        val filtered = value.filterNot { it.isISOControl() }.trim()
        val output = StringBuilder()
        var index = 0
        var byteCount = 0
        while (index < filtered.length) {
            val first = filtered[index]
            if (Character.isHighSurrogate(first) &&
                (index + 1 >= filtered.length || !Character.isLowSurrogate(filtered[index + 1]))
            ) {
                index++
                continue
            }
            if (Character.isLowSurrogate(first)) {
                index++
                continue
            }
            val codePoint = filtered.codePointAt(index)
            val encodedLength = when {
                codePoint <= 0x7f -> 1
                codePoint <= 0x7ff -> 2
                codePoint <= 0xffff -> 3
                else -> 4
            }
            if (byteCount + encodedLength > 100) break
            output.appendCodePoint(codePoint)
            byteCount += encodedLength
            index += Character.charCount(codePoint)
        }
        return output.toString()
    }
}

/** Only records with confirmed active status, known expiry, and fully supported metadata can be selected. */
internal fun isWdttOfflinePreviewClientSelectable(client: WdttOfflinePreviewClient): Boolean =
    client.importable && client.accessStatus == "active" && client.activeKnown && !client.expiryNeedsReview

/** Filters only sanitized local-preview fields; source fingerprints are never searchable or displayed. */
internal fun filterWdttOfflinePreviewClients(
    clients: List<WdttOfflinePreviewClient>,
    query: String,
    statusFilter: String,
): List<WdttOfflinePreviewClient> {
    val normalizedQuery = query.trim().lowercase(java.util.Locale.ROOT)
    val normalizedStatus = statusFilter.takeIf { it in setOf("all", "active", "expired", "disabled", "unknown") } ?: "all"
    return clients.filter { client ->
        val matchesStatus = normalizedStatus == "all" || client.accessStatus == normalizedStatus
        val matchesQuery = normalizedQuery.isEmpty() || listOf(
            client.label,
            client.deviceName,
            client.deviceModel,
        ).any { it.lowercase(java.util.Locale.ROOT).contains(normalizedQuery) }
        matchesStatus && matchesQuery
    }
}
