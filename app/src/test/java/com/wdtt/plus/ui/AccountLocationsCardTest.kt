package com.wdtt.plus.ui

import com.wdtt.plus.AccountLocation
import org.junit.Assert.assertEquals
import org.junit.Test

class AccountLocationsCardTest {
    @Test
    fun `location availability states are shown explicitly`() {
        val available = AccountLocation("de-frankfurt", "Frankfurt", "DE", "available", 42)
        val busy = AccountLocation("de-frankfurt-2", "Frankfurt 2", "DE", "busy", 95)
        val offline = AccountLocation("us-new-york", "New York", "US", "offline", 0)

        assertEquals("Доступна", accountLocationStatusLabel(available))
        assertEquals("Высокая нагрузка", accountLocationStatusLabel(busy))
        assertEquals("Недоступна", accountLocationStatusLabel(offline))
    }

    @Test
    fun `unknown location load is not presented as zero`() {
        assertEquals("Нагрузка: 42%", accountLocationLoadLabel(42))
        assertEquals("Нагрузка неизвестна", accountLocationLoadLabel(null))
    }

    @Test
    fun `current location stays first and other locations are ordered by usability`() {
        val locations = listOf(
            AccountLocation("offline", "Offline", "US", "offline", 0),
            AccountLocation("busy", "Busy", "DE", "busy", 80),
            AccountLocation("available-high", "Available high", "DE", "available", 70),
            AccountLocation("available-unknown", "Available unknown", "DE", "available", null),
            AccountLocation("available-low", "Available low", "DE", "available", 20),
            AccountLocation("current", "Current", "DE", "offline", 0),
        )

        assertEquals(
            listOf("current", "available-low", "available-high", "available-unknown", "busy", "offline"),
            sortAccountLocations(locations, currentRegionId = "current").map { it.id },
        )
    }

    @Test
    fun `unknown current region does not change deterministic ordering`() {
        val locations = listOf(
            AccountLocation("zeta", "Zeta", "DE", "available", null),
            AccountLocation("beta", "Beta", "DE", "available", null),
        )

        assertEquals(
            listOf("beta", "zeta"),
            sortAccountLocations(locations, currentRegionId = null).map { it.id },
        )
    }
}
