package com.wdtt.plus

import org.json.JSONObject
import java.net.URI
import java.net.URLDecoder
import java.nio.charset.StandardCharsets
import java.util.Base64

/**
 * Compatibility reader for qWDTT single-profile links and .qwdtt JSON files.
 *
 * qWDTT and WDTT share the server protocol. qWDTT does not include the inner
 * WireGuard port in its profile format, so the documented WDTT default is used
 * unless an explicit wgPort/wg_port is supplied.
 */
data class QwdttImportResult(
    val recognized: Boolean,
    val connectionLink: String? = null,
    val error: String? = null,
)

object QwdttImportCodec {
    private const val MAX_INPUT_CHARS = 1_000_000
    private const val DEFAULT_DTLS_PORT = 56000
    private const val DEFAULT_WG_PORT = 56001
    private const val DEFAULT_LOCAL_PORT = 9000
    private const val DEFAULT_WORKERS = 9

    fun parse(value: String): QwdttImportResult? {
        val trimmed = value.trim()
        if (trimmed.isEmpty()) return null
        if (trimmed.length > MAX_INPUT_CHARS) {
            return if (trimmed.startsWith("qwdtt://", true) || trimmed.startsWith("{")) {
                QwdttImportResult(true, error = "Файл qWDTT слишком большой.")
            } else null
        }

        val qwdttLink = extractQwdttLink(trimmed)
        if (qwdttLink != null) {
            return runCatching { parseLink(qwdttLink) }
                .getOrElse { QwdttImportResult(true, error = it.message ?: "Ссылка qWDTT повреждена.") }
        }

        val decoded = decodeDocument(trimmed) ?: return null
        if (!decoded.trimStart().startsWith("{")) return null
        val root = runCatching { JSONObject(decoded) }.getOrNull() ?: return null
        val hasQwdttShape = root.has("peer") || root.has("profiles") || root.has("servers") ||
            root.has("subscriptionName") || root.has("groupName")
        if (!hasQwdttShape) return null

        return runCatching {
            val profiles = root.optJSONArray("profiles") ?: root.optJSONArray("servers")
            if (profiles != null) {
                if (profiles.length() != 1) {
                    throw IllegalArgumentException(
                        "В файле найдена подписка с несколькими профилями. Импортируйте отдельный профиль qWDTT (.qwdtt или qwdtt://); пакетный импорт подписок будет добавлен отдельно."
                    )
                }
                val profile = profiles.optJSONObject(0)
                    ?: throw IllegalArgumentException("Профиль qWDTT в файле повреждён.")
                QwdttImportResult(true, buildConnectionLink(profile, root))
            } else {
                QwdttImportResult(true, buildConnectionLink(root, root))
            }
        }.getOrElse {
            QwdttImportResult(true, error = it.message ?: "Не удалось прочитать профиль qWDTT.")
        }
    }

    private fun extractQwdttLink(value: String): String? {
        val start = value.indexOf("qwdtt://", ignoreCase = true)
        if (start < 0) return null
        return value.substring(start)
            .substringBeforeAny(charArrayOf('\\n', '\\r', '\\t', ' '))
            .trimEnd('.', ',', ';', ')', ']', '}', '»', '"', '\\'')
            .takeIf { it.isNotBlank() }
    }

    private fun parseLink(value: String): QwdttImportResult {
        val prefix = "qwdtt://config?"
        if (!value.startsWith(prefix, ignoreCase = true)) {
            return QwdttImportResult(true, error = "Поддерживается ссылка qwdtt://config?... из qWDTT.")
        }
        val values = parseQuery(value.substringAfter('?', ""))
        val profile = JSONObject()
        values.forEach { (key, item) -> profile.put(key, item) }
        return QwdttImportResult(true, buildConnectionLink(profile, profile))
    }

    private fun buildConnectionLink(profile: JSONObject, defaults: JSONObject): String {
        fun string(vararg keys: String): String {
            for (key in keys) {
                val value = profile.opt(key)
                if (value is String && value.isNotBlank()) return value.trim()
            }
            for (key in keys) {
                val value = defaults.opt(key)
                if (value is String && value.isNotBlank()) return value.trim()
            }
            return ""
        }

        fun integer(fallback: Int, vararg keys: String): Int {
            for (key in keys) {
                val raw = profile.opt(key)
                val parsed = when (raw) {
                    is Number -> raw.toInt()
                    is String -> raw.toIntOrNull()
                    else -> null
                }
                if (parsed != null) return parsed
            }
            for (key in keys) {
                val raw = defaults.opt(key)
                val parsed = when (raw) {
                    is Number -> raw.toInt()
                    is String -> raw.toIntOrNull()
                    else -> null
                }
                if (parsed != null) return parsed
            }
            return fallback
        }

        val peer = string("peer")
        require(peer.isNotBlank()) { "В профиле qWDTT не указан адрес сервера (peer)." }
        val peerUri = runCatching { URI("tcp://$peer") }.getOrNull()
            ?: throw IllegalArgumentException("Адрес сервера qWDTT имеет неверный формат.")
        require(peerUri.rawUserInfo == null && peerUri.rawPath.isNullOrEmpty() &&
            peerUri.rawQuery == null && peerUri.rawFragment == null && !peerUri.host.isNullOrBlank()
        ) { "Адрес сервера qWDTT имеет неверный формат." }

        val dtlsPort = if (peerUri.port > 0) peerUri.port else integer(
            DEFAULT_DTLS_PORT, "dtls_port", "dtlsPort", "server_port", "serverPort"
        )
        val wgPort = integer(DEFAULT_WG_PORT, "wg_port", "wgPort")
        val localPort = integer(DEFAULT_LOCAL_PORT, "port", "listenPort", "local_port", "localPort")
        require(dtlsPort in 1..65535 && wgPort in 1..65535 && localPort in 1..65535) {
            "В профиле qWDTT указан недопустимый порт."
        }

        val password = string("password", "pass")
        require(password.isNotBlank() && password.length <= 512) {
            "В профиле qWDTT не указан пароль подключения."
        }
        val hashes = string("hashes", "vkHashes", "vk_hash")
        val name = string("name", "profileName", "subscriptionName", "groupName")
            .take(80)
        val workers = integer(DEFAULT_WORKERS, "workers", "workersPerHash", "max_workers")
        require(workers in 1..256) { "В профиле qWDTT указано недопустимое число потоков." }

        return WdttTransferCodec.buildConnectionLink(
            WdttLinkParts(
                host = peerUri.host,
                dtlsPort = dtlsPort,
                wgPort = wgPort,
                localPort = localPort,
                password = password,
                hashes = hashes,
                profileName = name,
                maxWorkers = workers,
            )
        )
    }

    private fun parseQuery(query: String): Map<String, String> {
        val values = linkedMapOf<String, String>()
        query.split('&').forEach { token ->
            if (token.isBlank()) return@forEach
            val separator = token.indexOf('=')
            val key = decode(if (separator < 0) token else token.substring(0, separator))
            val value = decode(if (separator < 0) "" else token.substring(separator + 1))
            require(key.isNotBlank() && key.length <= 64 && value.length <= 4096) {
                "Параметры ссылки qWDTT повреждены."
            }
            values[key] = value
        }
        return values
    }

    private fun decodeDocument(value: String): String? {
        if (value.trimStart().startsWith("{")) return value
        val compact = value.filterNot(Char::isWhitespace)
        if (compact.length < 16 || compact.length > MAX_INPUT_CHARS) return null
        val bytes = runCatching {
            Base64.getDecoder().decode(compact)
        }.recoverCatching {
            Base64.getUrlDecoder().decode(compact)
        }.getOrNull() ?: return null
        if (bytes.size > MAX_INPUT_CHARS) return null
        return runCatching { bytes.toString(StandardCharsets.UTF_8) }.getOrNull()
            ?.takeIf { it.trimStart().startsWith("{") }
    }

    private fun decode(value: String): String = URLDecoder.decode(value, StandardCharsets.UTF_8.name())

    private fun String.substringBeforeAny(delimiters: CharArray): String {
        val index = indexOfFirst { it in delimiters }
        return if (index < 0) this else substring(0, index)
    }
}
