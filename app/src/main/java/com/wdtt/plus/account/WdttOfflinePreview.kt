package com.wdtt.plus.account

import org.json.JSONArray
import org.json.JSONObject
import java.nio.ByteBuffer
import java.nio.charset.CodingErrorAction
import java.security.MessageDigest
import javax.crypto.Mac
import javax.crypto.SecretKey

internal data class WdttLocalPreview(
    val sourceId: String,
    val totalClients: Int,
    val activeClients: Int,
    val expiredClients: Int,
    val disabledClients: Int,
    val boundDevices: Int,
    val deviceRecords: Int,
    val clients: List<WdttLocalPreviewClient>,
)

internal data class WdttLocalPreviewClient(
    val fingerprint: String,
    val label: String,
    val accessStatus: String,
    val expiresAt: String?,
    val neverExpires: Boolean,
    val hasBoundDevice: Boolean,
    val deviceFingerprint: String?,
    val deviceName: String?,
    val deviceModel: String?,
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
)

internal object WdttOfflinePreview {
    private const val MAX_DATABASE_BYTES = 5_000_000
    private const val MAX_CLIENTS = 500
    private const val MAX_DEVICES = 2048
    private const val MAX_TRAFFIC_DAYS = 3660
    private const val MAX_QUOTA_BYTES = 1_000_000_000_000_000L
    private const val MAX_COUNTER_BYTES = (1L shl 61) - 1
    private const val MAX_RATE_KBPS = 10_000_000L
    private const val MAX_UNIX_SECONDS = 253_402_300_799L

    fun build(
        database: ByteArray,
        sourceId: String,
        identityKey: SecretKey,
        asOfEpochSeconds: Long,
    ): WdttLocalPreview {
        require(database.isNotEmpty() && database.size <= MAX_DATABASE_BYTES)
        require(sourceId.matches(Regex("[a-z0-9][a-z0-9._-]{1,63}")))
        require(identityKey.algorithm.equals("HmacSHA256", ignoreCase = true))
        require(asOfEpochSeconds in 0..MAX_UNIX_SECONDS)

        val root = JSONObject(strictUtf8(database))
        require(root.opt("main_password") is String)
        val passwords = root.optJSONObject("passwords") ?: error("Missing legacy clients")
        val devices = root.optJSONObject("devices") ?: error("Missing legacy devices")
        require(passwords.length() <= MAX_CLIENTS && devices.length() <= MAX_DEVICES)

        val deviceKeys = devices.keys()
        while (deviceKeys.hasNext()) {
            val id = deviceKeys.next()
            require(id.isNotBlank())
            val device = devices.optJSONObject(id) ?: error("Invalid legacy device record")
            optionalSafeLabel(device, "name")
            optionalSafeLabel(device, "model")
        }

        val keys = mutableListOf<String>()
        val iterator = passwords.keys()
        while (iterator.hasNext()) {
            val key = iterator.next()
            require(key.isNotEmpty())
            require(passwords.optJSONObject(key) != null)
            keys += key
        }
        keys.sort()

        val result = ArrayList<WdttLocalPreviewClient>(keys.size)
        val uniqueDevices = mutableSetOf<String>()
        var active = 0
        var expired = 0
        var disabled = 0
        for (key in keys) {
            val item = passwords.getJSONObject(key)
            val expiry = exactLong(item, "expires_at", 0L)
            require(expiry in 0..MAX_UNIX_SECONDS)
            val isDisabled = exactBoolean(item, "is_deactivated", false)
            val deviceId = optionalString(item, "device_id").trim()
            val label = safeLabel(optionalString(item, "label"))
            val downBytes = boundedLong(item, "down_bytes", 0L, 0L, MAX_COUNTER_BYTES)
            val upBytes = boundedLong(item, "up_bytes", 0L, 0L, MAX_COUNTER_BYTES)

            if (item.has("limits") && !item.isNull("limits")) {
                require(item.opt("limits") is JSONObject)
            }
            val limits = item.optJSONObject("limits") ?: JSONObject()
            val quotaMode = optionalString(limits, "quota_mode")
            require(quotaMode.isEmpty() || quotaMode == "total" || quotaMode == "split")
            val quotaBytes = boundedLong(limits, "quota_bytes", 0L, 0L, MAX_QUOTA_BYTES)
            val downloadQuota = boundedLong(limits, "download_quota_bytes", 0L, 0L, MAX_QUOTA_BYTES)
            val uploadQuota = boundedLong(limits, "upload_quota_bytes", 0L, 0L, MAX_QUOTA_BYTES)
            val usedBytes = boundedLong(limits, "used_bytes", 0L, 0L, MAX_COUNTER_BYTES)
            val downloadUsed = boundedLong(limits, "download_used_bytes", 0L, 0L, MAX_COUNTER_BYTES)
            val uploadUsed = boundedLong(limits, "upload_used_bytes", 0L, 0L, MAX_COUNTER_BYTES)
            require(downloadUsed <= usedBytes && uploadUsed <= usedBytes - downloadUsed)
            val downloadKbps = boundedLong(limits, "download_kbps", 0L, 0L, MAX_RATE_KBPS)
            val uploadKbps = boundedLong(limits, "upload_kbps", 0L, 0L, MAX_RATE_KBPS)
            val quotaHeld = exactBoolean(limits, "quota_held", false)

            if (item.has("traffic") && !item.isNull("traffic")) {
                require(item.opt("traffic") is JSONArray)
            }
            val traffic = item.optJSONArray("traffic") ?: JSONArray()
            require(traffic.length() <= MAX_TRAFFIC_DAYS)
            for (index in 0 until traffic.length()) {
                val day = traffic.optJSONObject(index) ?: error("Invalid traffic record")
                val date = optionalString(day, "date")
                require(runCatching { java.time.LocalDate.parse(date) }.isSuccess)
                boundedLong(day, "down_bytes", 0L, 0L, MAX_COUNTER_BYTES)
                boundedLong(day, "up_bytes", 0L, 0L, MAX_COUNTER_BYTES)
            }

            val deviceFingerprint = if (deviceId.isNotEmpty()) {
                keyedId(identityKey, sourceId, "device", deviceId).also(uniqueDevices::add)
            } else null
            val device = if (deviceId.isNotEmpty()) devices.optJSONObject(deviceId) else null
            val status = when {
                isDisabled -> "disabled"
                expiry > 0 && asOfEpochSeconds >= expiry -> "expired"
                else -> "active"
            }
            when (status) {
                "active" -> active++
                "expired" -> expired++
                "disabled" -> disabled++
            }
            result += WdttLocalPreviewClient(
                fingerprint = keyedId(identityKey, sourceId, "client", key),
                label = label,
                accessStatus = status,
                expiresAt = expiry.takeIf { it > 0 }?.let { java.time.Instant.ofEpochSecond(it).toString() },
                neverExpires = expiry == 0L,
                hasBoundDevice = deviceId.isNotEmpty(),
                deviceFingerprint = deviceFingerprint,
                deviceName = device?.let { safeLabel(optionalSafeLabel(it, "name")) },
                deviceModel = device?.let { safeLabel(optionalSafeLabel(it, "model")) },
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
                trafficDays = traffic.length(),
            )
        }
        return WdttLocalPreview(
            sourceId = sourceId,
            totalClients = result.size,
            activeClients = active,
            expiredClients = expired,
            disabledClients = disabled,
            boundDevices = uniqueDevices.size,
            deviceRecords = devices.length(),
            clients = result,
        )
    }

    private fun keyedId(key: SecretKey, sourceId: String, kind: String, value: String): String {
        val mac = Mac.getInstance("HmacSHA256")
        mac.init(key)
        val sourceBytes = sourceId.toByteArray(Charsets.UTF_8)
        val kindBytes = kind.toByteArray(Charsets.UTF_8)
        val valueBytes = value.toByteArray(Charsets.UTF_8)
        try {
            mac.update(sourceBytes)
            mac.update(0.toByte())
            mac.update(kindBytes)
            mac.update(0.toByte())
            mac.update(valueBytes)
            val digest = mac.doFinal()
            return try {
                digest.joinToString("") { "%02x".format(it.toInt() and 0xff) }
            } finally {
                digest.fill(0)
            }
        } finally {
            sourceBytes.fill(0)
            kindBytes.fill(0)
            valueBytes.fill(0)
        }
    }

    private fun exactLong(json: JSONObject, key: String, default: Long): Long {
        if (!json.has(key) || json.isNull(key)) return default
        val value = json.opt(key) as? Number ?: error("Invalid numeric field $key")
        require(value !is Double && value !is Float)
        return value.toLong().also { require(value.toString() == it.toString()) }
    }

    private fun boundedLong(json: JSONObject, key: String, default: Long, min: Long, max: Long): Long =
        exactLong(json, key, default).also { require(it in min..max) }

    private fun exactBoolean(json: JSONObject, key: String, default: Boolean): Boolean {
        if (!json.has(key) || json.isNull(key)) return default
        return json.opt(key) as? Boolean ?: error("Invalid boolean field $key")
    }

    private fun optionalString(json: JSONObject, key: String): String {
        if (!json.has(key) || json.isNull(key)) return ""
        return json.opt(key) as? String ?: error("Invalid string field $key")
    }

    private fun optionalSafeLabel(json: JSONObject, key: String): String = safeLabel(optionalString(json, key))

    private fun safeLabel(value: String): String =
        value.filterNot { it.isISOControl() }.take(80).trim()

    private fun strictUtf8(bytes: ByteArray): String =
        Charsets.UTF_8.newDecoder()
            .onMalformedInput(CodingErrorAction.REPORT)
            .onUnmappableCharacter(CodingErrorAction.REPORT)
            .decode(ByteBuffer.wrap(bytes))
            .toString()
}
