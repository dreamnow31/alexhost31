package com.wdtt.plus.account

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.assertThrows
import org.junit.Test
import kotlinx.coroutines.runBlocking
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import java.io.ByteArrayInputStream
import java.io.IOException

class ClientAnnouncementTest {
    @Test
    fun announcementApiDoesNotFollowCrossEndpointRedirects() {
        val server = MockWebServer()
        server.start()
        try {
            server.enqueue(
                MockResponse()
                    .setResponseCode(302)
                    .addHeader("Location", server.url("/redirected").toString()),
            )
            val api = ClientAnnouncementApi(
                baseUrl = server.url("/").toString().trimEnd('/'),
            )
            assertThrows(IOException::class.java) { runBlocking { api.current() } }
            assertEquals(1, server.requestCount)
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun announcementResponseReaderAcceptsBoundedPayloadAndRejectsOversizedOrEmptyBodies() {
        val expected = """{"enabled":true,"title":"Notice","body":"Text"}"""
        assertEquals(
            expected,
            readBoundedAnnouncementResponse(ByteArrayInputStream(expected.toByteArray(Charsets.UTF_8))),
        )
        assertThrows(IOException::class.java) {
            readBoundedAnnouncementResponse(ByteArrayInputStream(ByteArray(0)))
        }
        assertThrows(IOException::class.java) {
            readBoundedAnnouncementResponse(ByteArrayInputStream(ByteArray(16_385)))
        }
        assertThrows(IOException::class.java) {
            readBoundedAnnouncementResponse(ByteArrayInputStream(byteArrayOf(0xC3.toByte(), 0x28)))
        }
    }

    @Test
    fun announcementResponseReaderHandlesStreamsThatOccasionallyReportZeroBytesRead() {
        val expected = """{"enabled":true,"title":"Notice","body":"Text"}"""
        val delegate = ByteArrayInputStream(expected.toByteArray(Charsets.UTF_8))
        val unusualStream = object : java.io.InputStream() {
            private var reportZero = true

            override fun read(): Int = delegate.read()

            override fun read(buffer: ByteArray, offset: Int, length: Int): Int {
                if (reportZero) {
                    reportZero = false
                    return 0
                }
                return delegate.read(buffer, offset, length)
            }
        }
        assertEquals(expected, readBoundedAnnouncementResponse(unusualStream))
    }

    @Test
    fun malformedJsonFieldTypesFailClosedInsteadOfBeingCoercedToText() {
        val item = ClientAnnouncement.fromJson(
            JSONObject().put("enabled", "true").put("title", JSONObject().put("text", "Injected"))
                .put("body", 123).put("updated_at", 42)
        )
        assertFalse(item.enabled)
        assertFalse(item.isVisible)
        assertEquals("", item.title)
        assertEquals("", item.body)
        assertEquals(null, item.updatedAt)
    }

    @Test
    fun disabledAnnouncementIsNotVisible() {
        val item = ClientAnnouncement.fromJson(
            JSONObject().put("enabled", false).put("title", "Notice").put("body", "Text")
        )
        assertFalse(item.isVisible)
    }

    @Test
    fun enabledAnnouncementRequiresBothTextFields() {
        assertFalse(ClientAnnouncement.fromJson(
            JSONObject().put("enabled", true).put("title", "Notice").put("body", " ")
        ).isVisible)
        assertFalse(ClientAnnouncement.fromJson(
            JSONObject().put("enabled", true).put("title", "").put("body", "Text")
        ).isVisible)
    }

    @Test
    fun editedAnnouncementIsNotHiddenByDismissalOfPreviousContentWithSameTimestamp() {
        val original = ClientAnnouncement.fromJson(
            JSONObject().put("enabled", true).put("title", "Maintenance")
                .put("body", "Tonight").put("updated_at", "2026-12-25T10:00:00Z")
        )
        val edited = ClientAnnouncement.fromJson(
            JSONObject().put("enabled", true).put("title", "Maintenance")
                .put("body", "Tomorrow").put("updated_at", "2026-12-25T10:00:00Z")
        )
        assertTrue(original.dismissalKey != edited.dismissalKey)
        assertEquals(64, original.dismissalKey.length)
        assertTrue(original.dismissalKey.matches(Regex("^[0-9a-f]{64}$")))
        assertEquals(original.dismissalKey, ClientAnnouncement.fromJson(
            JSONObject().put("enabled", true).put("title", "Maintenance")
                .put("body", "Tonight").put("updated_at", "2026-12-25T10:00:00Z")
        ).dismissalKey)
    }

    @Test
    fun parsesAndBoundsUntrustedPlainText() {
        val item = ClientAnnouncement.fromJson(
            JSONObject().put("enabled", true)
                .put("title", "  Update  ")
                .put("body", "  VPN maintenance notice  ")
                .put("updated_at", "2026-12-25T10:00:00Z")
        )
        assertTrue(item.isVisible)
        assertEquals("Update", item.title)
        assertEquals("VPN maintenance notice", item.body)
        assertEquals("2026-12-25T10:00:00Z", item.updatedAt)
        assertEquals(120, ClientAnnouncement.fromJson(
            JSONObject().put("enabled", true).put("title", "x".repeat(150)).put("body", "y")
        ).title.length)
        assertEquals(2000, ClientAnnouncement.fromJson(
            JSONObject().put("enabled", true).put("title", "x").put("body", "y".repeat(2500))
        ).body.length)
        assertEquals(64, ClientAnnouncement.fromJson(
            JSONObject().put("enabled", true).put("title", "x").put("body", "y")
                .put("updated_at", "z".repeat(100))
        ).updatedAt?.length)
    }
}
