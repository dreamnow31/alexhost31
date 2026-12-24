package com.wdtt.plus.ui

import com.wdtt.plus.AccountLocation
import org.junit.Assert.assertEquals
import org.junit.Test

class AccountLocationsCardTest {
    @Test
    fun `location availability and maintenance are shown explicitly`() {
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
}
