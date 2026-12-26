package com.wdtt.plus.account

import com.wdtt.plus.BuildConfig
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import okhttp3.Request
import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.InputStream
import java.nio.ByteBuffer
import java.nio.charset.CodingErrorAction
import java.security.MessageDigest
import java.util.concurrent.TimeUnit

private const val MAX_ANNOUNCEMENT_RESPONSE_BYTES = 16_384

internal data class ClientAnnouncement(
    val enabled: Boolean,
    val title: String,
    val body: String,
    val updatedAt: String?,
) {
    val isVisible: Boolean
        get() = enabled && title.isNotBlank() && body.isNotBlank()

    /** Use a stable content digest so edits cannot collide through 32-bit String hashes. */
    val dismissalKey: String
        get() {
            val content = "${updatedAt.orEmpty()}\u0000$title\u0000$body"
                .toByteArray(Charsets.UTF_8)
            return MessageDigest.getInstance("SHA-256").digest(content)
                .joinToString("") { byte -> "%02x".format(byte.toInt() and 0xff) }
        }

    companion object {
        fun fromJson(json: JSONObject): ClientAnnouncement = ClientAnnouncement(
            enabled = json.opt("enabled") as? Boolean ?: false,
            title = (json.opt("title") as? String).orEmpty().trim().take(120),
            body = (json.opt("body") as? String).orEmpty().trim().take(2000),
            updatedAt = (json.opt("updated_at") as? String)?.trim()
                ?.takeIf { it.isNotBlank() }?.take(64),
        )
    }
}

private class WipingAnnouncementBuffer : ByteArrayOutputStream() {
    fun wipe() {
        buf.fill(0)
        reset()
    }
}

internal fun readBoundedAnnouncementResponse(input: InputStream): String {
    val output = WipingAnnouncementBuffer()
    val buffer = ByteArray(4096)
    try {
        var total = 0
        while (true) {
            val count = input.read(buffer)
            if (count < 0) break
            if (count == 0) {
                // Avoid a tight loop if a non-standard response stream reports no progress.
                val singleByte = input.read()
                if (singleByte < 0) break
                total++
                if (total > MAX_ANNOUNCEMENT_RESPONSE_BYTES) {
                    throw IOException("Announcement service response is too large.")
                }
                output.write(singleByte)
                continue
            }
            total += count
            if (total > MAX_ANNOUNCEMENT_RESPONSE_BYTES) {
                throw IOException("Announcement service response is too large.")
            }
            output.write(buffer, 0, count)
        }
        if (total == 0) throw IOException("Announcement service returned an empty response.")
        val bytes = output.toByteArray()
        try {
            return try {
                Charsets.UTF_8.newDecoder()
                    .onMalformedInput(CodingErrorAction.REPORT)
                    .onUnmappableCharacter(CodingErrorAction.REPORT)
                    .decode(ByteBuffer.wrap(bytes))
                    .toString()
            } catch (failure: Exception) {
                throw IOException("Announcement service returned invalid UTF-8.", failure)
            }
        } finally {
            bytes.fill(0)
        }
    } finally {
        buffer.fill(0)
        output.wipe()
    }
}

/** Public announcement read. Failures are isolated from VPN and account state. */
internal class ClientAnnouncementApi(
    private val baseUrl: String = BuildConfig.ALEXHOST31_API_BASE_URL,
    private val client: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(5, TimeUnit.SECONDS)
        .readTimeout(5, TimeUnit.SECONDS)
        .callTimeout(8, TimeUnit.SECONDS)
        // A public announcement response must not redirect the client to another host.
        .followRedirects(false)
        .followSslRedirects(false)
        .build(),
) {
    suspend fun current(): ClientAnnouncement = withContext(Dispatchers.IO) {
        val request = Request.Builder()
            .url("${baseUrl.trimEnd('/')}/api/v1/announcements/current")
            .get()
            .build()
        client.newCall(request).execute().use { response ->
            if (!response.isSuccessful) throw IOException("Announcement service returned HTTP ${response.code}.")
            val body = response.body ?: throw IOException("Announcement service returned an empty response.")
            if (body.contentLength() > MAX_ANNOUNCEMENT_RESPONSE_BYTES) {
                throw IOException("Announcement service response is too large.")
            }
            val payload = body.byteStream().use(::readBoundedAnnouncementResponse)
            ClientAnnouncement.fromJson(JSONObject(payload))
        }
    }
}
