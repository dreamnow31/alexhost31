package accountapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	ErrRegionalTrafficInvalid      = errors.New("invalid regional traffic snapshot")
	ErrRegionalTrafficConflict     = errors.New("regional traffic snapshot conflicts with an existing sequence")
	ErrRegionalTrafficStale        = errors.New("regional traffic snapshot is stale")
	ErrRegionalTrafficBinding      = errors.New("regional traffic account binding is unavailable")
	ErrRegionalTrafficUnauthorized = errors.New("invalid regional traffic agent credentials")
)

var trafficSessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{20,64}$`)

type RegionalTrafficSnapshot struct {
	RemoteAccountRef string    `json:"remote_account_ref"`
	TrafficSessionID string    `json:"traffic_session_id"`
	CounterGeneration int64    `json:"counter_generation"`
	Sequence         int64     `json:"sequence"`
	UploadedBytes    int64     `json:"uploaded_bytes"`
	DownloadedBytes  int64     `json:"downloaded_bytes"`
	ObservedAt       time.Time `json:"observed_at"`
}

type RegionalTrafficSnapshotResult struct {
	Accepted bool   `json:"accepted"`
	Duplicate bool `json:"duplicate"`
	Sequence int64 `json:"sequence"`
}

func validateRegionalTrafficSnapshot(in RegionalTrafficSnapshot, now time.Time) error {
	if strings.TrimSpace(in.RemoteAccountRef) == "" || len(in.RemoteAccountRef) > 160 ||
		strings.TrimSpace(in.RemoteAccountRef) != in.RemoteAccountRef ||
		!trafficSessionIDPattern.MatchString(in.TrafficSessionID) ||
		in.CounterGeneration < 0 || in.Sequence < 1 ||
		in.UploadedBytes < 0 || in.DownloadedBytes < 0 ||
		in.ObservedAt.IsZero() || in.ObservedAt.After(now.Add(5*time.Minute)) {
		return ErrRegionalTrafficInvalid
	}
	return nil
}

func regionalTrafficDigest(regionID string, in RegionalTrafficSnapshot) ([32]byte, error) {
	canonical := struct {
		RegionID string `json:"region_id"`
		RemoteAccountRef string `json:"remote_account_ref"`
		TrafficSessionID string `json:"traffic_session_id"`
		CounterGeneration int64 `json:"counter_generation"`
		Sequence int64 `json:"sequence"`
		UploadedBytes int64 `json:"uploaded_bytes"`
		DownloadedBytes int64 `json:"downloaded_bytes"`
		ObservedAt string `json:"observed_at"`
	}{
		regionID, in.RemoteAccountRef, in.TrafficSessionID,
		in.CounterGeneration, in.Sequence, in.UploadedBytes, in.DownloadedBytes,
		in.ObservedAt.UTC().Format(time.RFC3339Nano),
	}
	data, err := json.Marshal(canonical)
	if err != nil { return [32]byte{}, fmt.Errorf("encode regional traffic digest: %w", err) }
	return sha256.Sum256(data), nil
}

// RecordRegionalTrafficSnapshot authenticates the region, resolves the account
// only through its server-owned binding, and advances a cumulative stream in a
// single transaction. It intentionally does not update traffic_usage or bill.
func (s *PostgresStore) RecordRegionalTrafficSnapshot(ctx context.Context, regionID, token string, in RegionalTrafficSnapshot) (RegionalTrafficSnapshotResult, error) {
	if s == nil || s.db == nil || !regionIDPattern.MatchString(regionID) {
		return RegionalTrafficSnapshotResult{}, ErrRegionNotFound
	}
	token = strings.TrimSpace(token)
	if len(token) < 32 || len(token) > 256 || validateRegionalTrafficSnapshot(in, time.Now().UTC()) != nil {
		return RegionalTrafficSnapshotResult{}, ErrRegionalTrafficInvalid
	}
	digest, err := regionalTrafficDigest(regionID, in)
	if err != nil { return RegionalTrafficSnapshotResult{}, err }
	tokenHash := sha256.Sum256([]byte(token))
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil { return RegionalTrafficSnapshotResult{}, fmt.Errorf("begin regional traffic snapshot: %w", err) }
	defer tx.Rollback()

	var expected []byte
	err = tx.QueryRowContext(ctx, `SELECT agent_token_hash FROM regions
		WHERE id=$1 AND is_enabled=TRUE FOR SHARE`, regionID).Scan(&expected)
	if errors.Is(err, sql.ErrNoRows) { return RegionalTrafficSnapshotResult{}, ErrRegionNotFound }
	if err != nil { return RegionalTrafficSnapshotResult{}, fmt.Errorf("load regional traffic credentials: %w", err) }
	if len(expected) != sha256.Size || !equalHash(expected, tokenHash[:]) {
		return RegionalTrafficSnapshotResult{}, ErrRegionalTrafficUnauthorized
	}

	var accountID string
	err = tx.QueryRowContext(ctx, `SELECT account_id::text FROM vpn_account_bindings
		WHERE region_id=$1 AND remote_account_ref=$2
		AND status IN ('active','disabled','error')
		FOR SHARE`, regionID, in.RemoteAccountRef).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) { return RegionalTrafficSnapshotResult{}, ErrRegionalTrafficBinding }
	if err != nil { return RegionalTrafficSnapshotResult{}, fmt.Errorf("resolve regional traffic account binding: %w", err) }

	_, err = tx.ExecContext(ctx, `INSERT INTO regional_traffic_streams
		(region_id,remote_account_ref,traffic_session_id,account_id,counter_generation,sequence,uploaded_bytes,downloaded_bytes,observed_at)
		VALUES($1,$2,$3,$4::uuid,$5,0,0,0,$6)
		ON CONFLICT (region_id,traffic_session_id) DO NOTHING`,
		regionID,in.RemoteAccountRef,in.TrafficSessionID,accountID,in.CounterGeneration,in.ObservedAt.UTC())
	if err != nil { return RegionalTrafficSnapshotResult{}, fmt.Errorf("initialize regional traffic stream: %w", err) }

	var storedAccountID, storedRemoteRef string
	var generation, sequence, uploaded, downloaded int64
	err = tx.QueryRowContext(ctx, `SELECT account_id::text,remote_account_ref,counter_generation,sequence,uploaded_bytes,downloaded_bytes
		FROM regional_traffic_streams WHERE region_id=$1 AND traffic_session_id=$2 FOR UPDATE`,
		regionID,in.TrafficSessionID).Scan(&storedAccountID,&storedRemoteRef,&generation,&sequence,&uploaded,&downloaded)
	if err != nil { return RegionalTrafficSnapshotResult{}, fmt.Errorf("lock regional traffic stream: %w", err) }
	if storedAccountID != accountID || storedRemoteRef != in.RemoteAccountRef {
		return RegionalTrafficSnapshotResult{}, ErrRegionalTrafficConflict
	}

	var existingDigest []byte
	err = tx.QueryRowContext(ctx, `SELECT payload_sha256 FROM regional_traffic_snapshots
		WHERE region_id=$1 AND traffic_session_id=$2 AND counter_generation=$3 AND sequence=$4`,
		regionID,in.TrafficSessionID,in.CounterGeneration,in.Sequence).Scan(&existingDigest)
	if err == nil {
		if len(existingDigest) != sha256.Size || !equalHash(existingDigest,digest[:]) {
			return RegionalTrafficSnapshotResult{}, ErrRegionalTrafficConflict
		}
		if err := tx.Commit(); err != nil { return RegionalTrafficSnapshotResult{}, fmt.Errorf("commit duplicate regional traffic snapshot: %w", err) }
		return RegionalTrafficSnapshotResult{Accepted:true,Duplicate:true,Sequence:in.Sequence},nil
	}
	if !errors.Is(err,sql.ErrNoRows) { return RegionalTrafficSnapshotResult{}, fmt.Errorf("check regional traffic replay: %w", err) }

	switch {
	case in.CounterGeneration < generation:
		return RegionalTrafficSnapshotResult{}, ErrRegionalTrafficStale
	case in.CounterGeneration == generation:
		if in.Sequence <= sequence { return RegionalTrafficSnapshotResult{}, ErrRegionalTrafficStale }
		if in.UploadedBytes < uploaded || in.DownloadedBytes < downloaded {
			return RegionalTrafficSnapshotResult{}, ErrRegionalTrafficConflict
		}
	case in.CounterGeneration > generation:
		if generation == int64(^uint64(0)>>1) || in.CounterGeneration != generation+1 || in.Sequence != 1 {
			return RegionalTrafficSnapshotResult{}, ErrRegionalTrafficStale
		}
	}

	_, err = tx.ExecContext(ctx, `INSERT INTO regional_traffic_snapshots
		(region_id,remote_account_ref,traffic_session_id,account_id,counter_generation,sequence,uploaded_bytes,downloaded_bytes,observed_at,payload_sha256)
		VALUES($1,$2,$3,$4::uuid,$5,$6,$7,$8,$9,$10)`,
		regionID,in.RemoteAccountRef,in.TrafficSessionID,accountID,in.CounterGeneration,in.Sequence,
		in.UploadedBytes,in.DownloadedBytes,in.ObservedAt.UTC(),digest[:])
	if err != nil { return RegionalTrafficSnapshotResult{}, fmt.Errorf("persist regional traffic snapshot: %w", err) }

	_, err = tx.ExecContext(ctx, `UPDATE regional_traffic_streams SET counter_generation=$1,sequence=$2,
		uploaded_bytes=$3,downloaded_bytes=$4,observed_at=$5,updated_at=now()
		WHERE region_id=$6 AND traffic_session_id=$7`,
		in.CounterGeneration,in.Sequence,in.UploadedBytes,in.DownloadedBytes,in.ObservedAt.UTC(),regionID,in.TrafficSessionID)
	if err != nil { return RegionalTrafficSnapshotResult{}, fmt.Errorf("advance regional traffic stream: %w", err) }
	if err := tx.Commit(); err != nil { return RegionalTrafficSnapshotResult{}, fmt.Errorf("commit regional traffic snapshot: %w", err) }
	return RegionalTrafficSnapshotResult{Accepted:true,Sequence:in.Sequence},nil
}
