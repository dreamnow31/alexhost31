package com.wdtt.plus.ui

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertThrows
import org.junit.Test

class AccountPaymentIdempotencyKeyTest {
    @Test
    fun successfulIntentCanRotateToANewKeyForTheNextTopUp() {
        val current = "first-payment-key"
        val next = "second-payment-key"

        assertEquals(next, rotatePaymentIdempotencyKey(current, next))
        assertNotEquals(current, rotatePaymentIdempotencyKey(current))
    }

    @Test
    fun retryWithSameAmountKeepsTheOriginalIdempotencyKey() {
        assertEquals(
            "payment-key-123",
            paymentIdempotencyKeyForAmount("payment-key-123", 50000L, 50000L),
        )
        assertEquals(
            "payment-key-123",
            paymentIdempotencyKeyForAmount("payment-key-123", null, 50000L),
        )
    }

    @Test
    fun changingAmountAfterFailedAttemptRotatesTheIdempotencyKey() {
        assertEquals(
            "payment-key-next",
            paymentIdempotencyKeyForAmount(
                currentKey = "payment-key-123",
                previousAmountKopecks = 50000L,
                requestedAmountKopecks = 75000L,
                nextKey = "payment-key-next",
            ),
        )
    }

    @Test
    fun idempotencyKeyForAmountRejectsNonPositiveAmounts() {
        assertThrows(IllegalArgumentException::class.java) {
            paymentIdempotencyKeyForAmount("payment-key-123", null, 0L)
        }
    }

    @Test
    fun rotationRejectsReusingTheSameKey() {
        assertThrows(IllegalArgumentException::class.java) {
            rotatePaymentIdempotencyKey("payment-key-123", "payment-key-123")
        }
    }

    @Test
    fun rotationRejectsKeysOutsideTheApiLengthBounds() {
        assertThrows(IllegalArgumentException::class.java) {
            rotatePaymentIdempotencyKey("short", "tiny")
        }
        assertThrows(IllegalArgumentException::class.java) {
            rotatePaymentIdempotencyKey("valid-current-key", "x".repeat(129))
        }
    }
}
