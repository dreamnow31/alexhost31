package accountapi

import (
	"errors"
	"math"
)

const trafficPaygBytesPerGB int64 = 1_000_000_000

var (
	ErrTrafficPaygAmountOverflow = errors.New("traffic PAYG amount overflow")
	ErrTrafficPaygInvalidCounters = errors.New("invalid traffic PAYG counters")
)

// calculateTrafficPaygCharge carries fractional kopecks between snapshots so
// splitting the same byte count across multiple snapshots cannot change the
// total charge. The divisor is decimal GB, matching the public PAYG policy.
func calculateTrafficPaygCharge(deltaBytes, priceKopecksPerGB, fractionalNumerator int64) (int64, int64, error) {
	if deltaBytes < 0 || priceKopecksPerGB < 0 || priceKopecksPerGB > 1_000_000_000 ||
		fractionalNumerator < 0 || fractionalNumerator >= trafficPaygBytesPerGB {
		return 0, fractionalNumerator, ErrTrafficPaygInvalidCounters
	}
	if priceKopecksPerGB == 0 || deltaBytes == 0 {
		return 0, fractionalNumerator, nil
	}

	wholeGB := deltaBytes / trafficPaygBytesPerGB
	remainingBytes := deltaBytes % trafficPaygBytesPerGB
	if wholeGB > math.MaxInt64/priceKopecksPerGB {
		return 0, fractionalNumerator, ErrTrafficPaygAmountOverflow
	}
	wholeCharge := wholeGB * priceKopecksPerGB
	partialNumerator := remainingBytes * priceKopecksPerGB
	if partialNumerator > math.MaxInt64-fractionalNumerator {
		return 0, fractionalNumerator, ErrTrafficPaygAmountOverflow
	}
	partialNumerator += fractionalNumerator
	partialCharge := partialNumerator / trafficPaygBytesPerGB
	if wholeCharge > math.MaxInt64-partialCharge {
		return 0, fractionalNumerator, ErrTrafficPaygAmountOverflow
	}
	return wholeCharge + partialCharge, partialNumerator % trafficPaygBytesPerGB, nil
}

func trafficPaygChargeAndDebt(balanceKopecks, outstandingKopecks, newChargeKopecks int64) (chargeNow, newOutstanding int64, err error) {
	if outstandingKopecks < 0 || newChargeKopecks < 0 {
		return 0, outstandingKopecks, ErrTrafficPaygInvalidCounters
	}
	if outstandingKopecks > math.MaxInt64-newChargeKopecks {
		return 0, outstandingKopecks, ErrTrafficPaygAmountOverflow
	}
	totalDue := outstandingKopecks + newChargeKopecks
	available := balanceKopecks
	if available < 0 {
		available = 0
	}
	chargeNow = totalDue
	if chargeNow > available {
		chargeNow = available
	}
	return chargeNow, totalDue - chargeNow, nil
}

func trafficPaygShouldBeActive(accountActive, subscriptionActive, policyEnabled bool, balanceKopecks, outstandingKopecks int64) bool {
	if !accountActive {
		return false
	}
	if subscriptionActive {
		return true
	}
	return policyEnabled && balanceKopecks > 0 && outstandingKopecks == 0
}
