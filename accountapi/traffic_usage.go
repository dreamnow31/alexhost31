package accountapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrRegionalTrafficBindingInactive = errors.New("regional traffic binding is not active")
	ErrRegionalTrafficCounterRegression = errors.New("regional billing traffic counter decreased")
)

type RegionalTrafficSample struct {
	BindingID       string
	AccountID       string
	RegionID        string
	RemoteAccountRef string
	BillingDownBytes int64
	BillingUpBytes   int64
	ObservedAt       time.Time
}

type RegionalTrafficDelta struct {
	DownloadBytes int64
	UploadBytes   int64
	TotalBytes    int64
}

const maxTrafficUsageBytes int64 = 1<<63 - 1

// RecordRegionalTrafficSample stores one reset-proof regional counter snapshot.
// Counter checkpoints and the monthly traffic_usage aggregate are committed in
// the same transaction, so retrying the same snapshot cannot double count it.
// The first snapshot is measured from zero because regional billing counters
// are introduced with a zero baseline and are never reset by display-stat resets.
func (s *PostgresStore) RecordRegionalTrafficSample(ctx context.Context, sample RegionalTrafficSample) (RegionalTrafficDelta, error) {
	var delta RegionalTrafficDelta
	if strings.TrimSpace(sample.BindingID) == "" ||
		strings.TrimSpace(sample.AccountID) == "" ||
		strings.TrimSpace(sample.RegionID) == "" ||
		strings.TrimSpace(sample.RemoteAccountRef) == "" {
		return delta, errors.New("regional traffic sample identity is incomplete")
	}
	if sample.BillingDownBytes < 0 || sample.BillingUpBytes < 0 {
		return delta, errors.New("regional billing traffic counters cannot be negative")
	}
	observedAt := sample.ObservedAt.UTC()
	if sample.ObservedAt.IsZero() {
		observedAt = time.Now().UTC()
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return delta, fmt.Errorf("begin regional traffic sample: %w", err)
	}
	defer tx.Rollback()

	var bindingID string
	err = tx.QueryRowContext(ctx, `SELECT b.id::text
		FROM vpn_account_bindings b
		JOIN accounts a ON a.id=b.account_id
		WHERE b.id=$1::uuid AND b.account_id=$2::uuid
		  AND b.region_id=$3 AND b.remote_account_ref=$4 AND b.status='active'
		FOR UPDATE OF a, b`,
		sample.BindingID, sample.AccountID, sample.RegionID, sample.RemoteAccountRef).
		Scan(&bindingID)
	if errors.Is(err, sql.ErrNoRows) {
		return delta, ErrRegionalTrafficBindingInactive
	}
	if err != nil {
		return delta, fmt.Errorf("validate regional traffic binding: %w", err)
	}

	var previousDown, previousUp int64
	err = tx.QueryRowContext(ctx, `SELECT billing_down_bytes, billing_up_bytes
		FROM account_region_traffic_counters WHERE binding_id=$1::uuid FOR UPDATE`,
		sample.BindingID).Scan(&previousDown, &previousUp)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		delta.DownloadBytes = sample.BillingDownBytes
		delta.UploadBytes = sample.BillingUpBytes
	case err != nil:
		return delta, fmt.Errorf("load regional traffic checkpoint: %w", err)
	default:
		if sample.BillingDownBytes < previousDown || sample.BillingUpBytes < previousUp {
			return delta, ErrRegionalTrafficCounterRegression
		}
		delta.DownloadBytes = sample.BillingDownBytes - previousDown
		delta.UploadBytes = sample.BillingUpBytes - previousUp
	}
	if delta.DownloadBytes > maxTrafficUsageBytes-delta.UploadBytes {
		return RegionalTrafficDelta{}, errors.New("regional traffic delta exceeds supported integer range")
	}
	delta.TotalBytes = delta.DownloadBytes + delta.UploadBytes

	_, err = tx.ExecContext(ctx, `INSERT INTO account_region_traffic_counters
		(binding_id, account_id, region_id, remote_account_ref, billing_down_bytes, billing_up_bytes, observed_at)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7)
		ON CONFLICT (binding_id) DO UPDATE SET
			billing_down_bytes=EXCLUDED.billing_down_bytes,
			billing_up_bytes=EXCLUDED.billing_up_bytes,
			observed_at=GREATEST(account_region_traffic_counters.observed_at, EXCLUDED.observed_at)`,
		sample.BindingID, sample.AccountID, sample.RegionID, sample.RemoteAccountRef,
		sample.BillingDownBytes, sample.BillingUpBytes, observedAt)
	if err != nil {
		return RegionalTrafficDelta{}, fmt.Errorf("save regional traffic checkpoint: %w", err)
	}

	periodStart := time.Date(observedAt.Year(), observedAt.Month(), 1, 0, 0, 0, 0, time.UTC)
	if delta.TotalBytes > 0 {
		_, err = tx.ExecContext(ctx, `INSERT INTO traffic_usage(account_id, period_start, bytes_used, updated_at)
			VALUES ($1::uuid, $2::date, $3, $4)
			ON CONFLICT (account_id, period_start) DO UPDATE SET
				bytes_used=traffic_usage.bytes_used + EXCLUDED.bytes_used,
				updated_at=EXCLUDED.updated_at`,
			sample.AccountID, periodStart, delta.TotalBytes, observedAt)
		if err != nil {
			return RegionalTrafficDelta{}, fmt.Errorf("update monthly traffic usage: %w", err)
		}
	}

	if delta.TotalBytes > 0 {
		var billingEnabled bool
		var pricePerGB, settingsVersion int64
		err = tx.QueryRowContext(ctx, `SELECT enabled, price_per_gb_kopecks, version
			FROM traffic_billing_settings WHERE id=1`).
			Scan(&billingEnabled, &pricePerGB, &settingsVersion)
		if err != nil {
			return RegionalTrafficDelta{}, fmt.Errorf("load traffic billing policy: %w", err)
		}
		if billingEnabled && pricePerGB > 0 {
			var hasActiveSubscription bool
			err = tx.QueryRowContext(ctx, `SELECT EXISTS(
				SELECT 1 FROM subscriptions
				WHERE account_id=$1::uuid AND status IN ('trial','active') AND (ends_at IS NULL OR ends_at>$2)
			)`, sample.AccountID, observedAt).Scan(&hasActiveSubscription)
			if err != nil {
				return RegionalTrafficDelta{}, fmt.Errorf("check active subscription for traffic billing: %w", err)
			}
			if !hasActiveSubscription {
				_, err = tx.ExecContext(ctx, `INSERT INTO account_traffic_billable_usage
					(account_id, period_start, settings_version, price_per_gb_kopecks, bytes_used, updated_at)
					VALUES ($1::uuid, $2::date, $3, $4, $5, $6)
					ON CONFLICT (account_id, period_start, settings_version) DO UPDATE SET
						bytes_used=account_traffic_billable_usage.bytes_used + EXCLUDED.bytes_used,
						updated_at=EXCLUDED.updated_at`,
					sample.AccountID, periodStart, settingsVersion, pricePerGB, delta.TotalBytes, observedAt)
				if err != nil {
					return RegionalTrafficDelta{}, fmt.Errorf("record billable traffic usage: %w", err)
				}
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return RegionalTrafficDelta{}, fmt.Errorf("commit regional traffic sample: %w", err)
	}
	return delta, nil
}
