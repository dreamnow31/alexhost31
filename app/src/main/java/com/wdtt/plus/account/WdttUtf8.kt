package com.wdtt.plus.account

import java.nio.ByteBuffer
import java.nio.charset.CodingErrorAction
import java.nio.charset.CharacterCodingException

/** Decode untrusted backup bytes without silently replacing malformed UTF-8. */
internal fun decodeWdttUtf8(bytes: ByteArray): String =
    try {
        Charsets.UTF_8.newDecoder()
            .onMalformedInput(CodingErrorAction.REPORT)
            .onUnmappableCharacter(CodingErrorAction.REPORT)
            .decode(ByteBuffer.wrap(bytes))
            .toString()
    } catch (_: CharacterCodingException) {
        // Never leak decoder details or attacker-controlled input through UI/logs.
        throw IllegalArgumentException("Invalid UTF-8 input")
    }

/**
 * Reject adversarially deep JSON before org.json recursively materializes objects.
 * The JSON parser still performs full syntax validation after this bounded scan.
 */
internal fun decodeWdttJsonUtf8(bytes: ByteArray, maxDepth: Int = 64): String {
    require(maxDepth in 1..256)
    val value = decodeWdttUtf8(bytes)
    var depth = 0
    var inString = false
    var escaped = false
    for (character in value) {
        if (inString) {
            when {
                escaped -> escaped = false
                character == '\\' -> escaped = true
                character == '"' -> inString = false
            }
            continue
        }
        when (character) {
            '"' -> inString = true
            '{', '[' -> {
                depth++
                require(depth <= maxDepth) { "JSON nesting limit exceeded" }
            }
            '}', ']' -> {
                depth--
                require(depth >= 0) { "Malformed JSON nesting" }
            }
        }
    }
    require(!inString && !escaped && depth == 0) { "Malformed JSON structure" }
    return value
}
