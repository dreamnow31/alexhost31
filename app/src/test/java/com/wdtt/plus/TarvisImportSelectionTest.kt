package com.wdtt.plus

import com.wdtt.plus.ui.allTarvisClientIds
import com.wdtt.plus.ui.updateTarvisClientSelection
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class TarvisImportSelectionTest {
    @Test
    fun selectingAndDeselectingClientsChangesOnlyTheRequestedRow() {
        val initial = setOf("row-a", "row-b")
        assertEquals(setOf("row-a", "row-b", "row-c"), updateTarvisClientSelection(initial, "row-c", true))
        assertEquals(setOf("row-b"), updateTarvisClientSelection(initial, "row-a", false))
    }

    @Test
    fun selectAllUsesOnlyCurrentPreviewRowIds() {
        val clients = listOf(
            previewClient("row-a"),
            previewClient("row-b"),
        )
        assertEquals(setOf("row-a", "row-b"), allTarvisClientIds(clients))
        assertTrue(allTarvisClientIds(emptyList()).isEmpty())
    }

    private fun previewClient(rowId: String) = TarvisImportPreviewClient(
        rowId = rowId,
        label = "",
        accessStatus = "active",
        expiresAtUnix = null,
        neverExpires = true,
        downBytes = 0,
        upBytes = 0,
        quotaBytes = null,
        quotaMode = "total",
        downloadQuotaBytes = null,
        uploadQuotaBytes = null,
        downloadKbps = 0,
        uploadKbps = 0,
    )
}
