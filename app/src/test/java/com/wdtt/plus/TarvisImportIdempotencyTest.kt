package com.wdtt.plus

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Test

class TarvisImportIdempotencyTest {
    private val preview = TarvisImportPreview(
        sourceHost = "legacy.example",
        createdAt = "2026-12-01T00:00:00Z",
        sourceFormatVersion = 4,
        clients = listOf(
            TarvisImportPreviewClient(
                rowId = "row-1",
                sourceRecordSha256 = "a".repeat(64),
                label = "client: one",
                accessStatus = "active",
                expiresAtUnix = 1_800_000_000L,
                neverExpires = false,
                downBytes = 100,
                upBytes = 200,
                quotaBytes = 1_000,
                quotaMode = "total",
                downloadQuotaBytes = null,
                uploadQuotaBytes = null,
                downloadKbps = 512,
                uploadKbps = 256,
            ),
        ),
    )

    @Test
    fun identicalStagingRequestHasStableFingerprint() {
        val first = tarvisImportRequestFingerprint("region-a", "plan-a", 30, preview)
        val second = tarvisImportRequestFingerprint("region-a", "plan-a", 30, preview)
        assertEquals(first, second)
        assertEquals(64, first.length)
    }

    @Test
    fun destinationAndDurationArePartOfFingerprint() {
        val baseline = tarvisImportRequestFingerprint("region-a", "plan-a", 30, preview)
        assertNotEquals(baseline, tarvisImportRequestFingerprint("region-b", "plan-a", 30, preview))
        assertNotEquals(baseline, tarvisImportRequestFingerprint("region-a", "plan-b", 30, preview))
        assertNotEquals(baseline, tarvisImportRequestFingerprint("region-a", "plan-a", 31, preview))
    }

    @Test
    fun allSubmittedClientMetadataIsPartOfFingerprint() {
        val changedClient = preview.clients.single().copy(
            label = "client:one",
            downBytes = 101,
        )
        val changed = preview.copy(clients = listOf(changedClient))
        assertNotEquals(
            tarvisImportRequestFingerprint("region-a", "plan-a", 30, preview),
            tarvisImportRequestFingerprint("region-a", "plan-a", 30, changed),
        )
    }

    @Test
    fun lengthPrefixedFieldsAvoidDelimiterAmbiguity() {
        val first = preview.copy(clients = listOf(preview.clients.single().copy(label = "a|b")))
        val second = preview.copy(clients = listOf(preview.clients.single().copy(label = "a", accessStatus = "b|active")))
        assertNotEquals(
            tarvisImportRequestFingerprint("region-a", "plan-a", 30, first),
            tarvisImportRequestFingerprint("region-a", "plan-a", 30, second),
        )
    }
}
