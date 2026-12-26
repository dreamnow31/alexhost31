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
