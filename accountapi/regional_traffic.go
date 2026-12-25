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
	RemoteAccountRef  string    `json:"remote_account_ref"`
	TrafficSessionID  string    `json:"traffic_session_id"`
	CounterGeneration int64     `json:"counter_generation"`
	Sequence          int64     `json:"sequence"`
	UploadedBytes     int64     `json:"uploaded_bytes"`
	DownloadedBytes   int64     `json:"downloaded_bytes"`
	ObservedAt        time.Time `json:"observed_at"`
}

type RegionalTrafficSnapshotResult struct {
	Accepted  bool  `json:"accepted"`
	Duplicate bool  `json:"duplicate"`
	Stale     bool  `json:"stale"`
	Sequence  int64 `json:"sequence"`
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

func regionalTrafficDelta(uploaded, downloaded, previousUploaded, previousDownloaded int64) (int64, error) {
	if uploaded < 0 || downloaded < 0 || previousUploaded < 0 || previousDownloaded < 0 {
		return 0, ErrRegionalTrafficInvalid
	}
	if uploaded < previousUploaded || downloaded < previousDownloaded {
		return 0, ErrRegionalTrafficConflict
	}
	deltaUploaded := uploaded - previousUploaded
	deltaDownloaded := downloaded - previousDownloaded
	if deltaUploaded > int64(^uint64(0)>>1)-deltaDownloaded {
		return 0, ErrRegionalTrafficInvalid
	}
	return deltaUploaded + deltaDownloaded, nil
}

func regionalTrafficDigest(regionID string, in RegionalTrafficSnapshot) ([32]byte, error) {
	canonical := struct {
		RegionID          string `json:"region_id"`
		RemoteAccountRef  string `json:"remote_account_ref"`
		TrafficSessionID  string `json:"traffic_session_id"`
		CounterGeneration int64  `json:"counter_generation"`
		Sequence          int64  `json:"sequence"`
		UploadedBytes     int64  `json:"uploaded_bytes"`
		DownloadedBytes   int64  `json:"downloaded_bytes"`
		ObservedAt        string `json:"observed_at"`
	}{
		regionID, in.RemoteAccountRef, in.TrafficSessionID,
		in.CounterGeneration, in.Sequence, in.UploadedBytes, in.DownloadedBytes,
		in.ObservedAt.UTC().Format(time.RFC3339Nano),
	}
	data, err := json.Marshal(canonical)
	if err != nil {
		return [32]byte{}, fmt.Errorf("encode regional traffic digest: %w", err)
	}
	return sha256.Sum256(data), nil
}

// RecordRegionalTrafficSnapshot authenticates the region and binds each
// credential lifecycle to one central account. Each reset generation has an
// independent monotonic sequence so delayed snapshots from an older generation
// remain deliverable after a reset. This method records metered usage atomically
// but never debits a balance or activates a billing action.
func (s *PostgresStore) RecordRegionalTrafficSnapshot(ctx context.Context, regionID, token string, in RegionalTrafficSnapshot) (RegionalTrafficSnapshotResult, error) {
	if s == nil || s.db == nil || !regionIDPattern.MatchString(regionID) {
		return RegionalTrafficSnapshotResult{}, ErrRegionNotFound
	}
	token = strings.TrimSpace(token)
	if len(token) < 32 || len(token) > 256 || validateRegionalTrafficSnapshot(in, time.Now().UTC()) != nil {
		return RegionalTrafficSnapshotResult{}, ErrRegionalTrafficInvalid
	}
	digest, err := regionalTrafficDigest(regionID, in)
	if err != nil {
		return RegionalTrafficSnapshotResult{}, err
	}
	tokenHash := sha256.Sum256([]byte(token))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RegionalTrafficSnapshotResult{}, fmt.Errorf("begin regional traffic snapshot: %w", err)
	}
	defer tx.Rollback()

	// Disabled regions may still need to deliver already-bound historical
	// snapshots. Disabling a region prevents new account/session associations;
	// token rotation or removal revokes ingestion credentials.
	var expected []byte
	var regionEnabled bool
	err = tx.QueryRowContext(ctx, `SELECT agent_token_hash,is_enabled FROM regions
		WHERE id=$1 FOR SHARE`, regionID).Scan(&expected,&regionEnabled)
	if errors.Is(err, sql.ErrNoRows) {
		return RegionalTrafficSnapshotResult{}, ErrRegionNotFound
	}
	if err != nil {
		return RegionalTrafficSnapshotResult{}, fmt.Errorf("load regional traffic credentials: %w", err)
	}
	if len(expected) != sha256.Size || !equalHash(expected, tokenHash[:]) {
		return RegionalTrafficSnapshotResult{}, ErrRegionalTrafficUnauthorized
	}

	// Once associated, a session keeps its immutable account mapping even if
	// the account later moves and the original VPN binding is retired.
	var accountID, storedRemoteRef string
	err = tx.QueryRowContext(ctx, `SELECT account_id::text,remote_account_ref
		FROM regional_traffic_sessions
		WHERE region_id=$1 AND traffic_session_id=$2 FOR UPDATE`,
		regionID, in.TrafficSessionID).Scan(&accountID, &storedRemoteRef)
	if errors.Is(err, sql.ErrNoRows) {
		if !regionEnabled {
			return RegionalTrafficSnapshotResult{}, ErrRegionNotFound
		}
		// First association requires a server-owned binding. Client requests
		// cannot provide an account ID or create this mapping.
		err = tx.QueryRowContext(ctx, `SELECT account_id::text FROM vpn_account_bindings
			WHERE region_id=$1 AND remote_account_ref=$2
			AND status IN ('active','disabled','error')
			FOR SHARE`, regionID, in.RemoteAccountRef).Scan(&accountID)
		if errors.Is(err, sql.ErrNoRows) {
			return RegionalTrafficSnapshotResult{}, ErrRegionalTrafficBinding
		}
		if err != nil {
			return RegionalTrafficSnapshotResult{}, fmt.Errorf("resolve regional traffic account binding: %w", err)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO regional_traffic_sessions
			(region_id,traffic_session_id,remote_account_ref,account_id)
			VALUES($1,$2,$3,$4::uuid)
			ON CONFLICT (region_id,traffic_session_id) DO NOTHING`,
			regionID, in.TrafficSessionID, in.RemoteAccountRef, accountID)
		if err != nil {
			return RegionalTrafficSnapshotResult{}, fmt.Errorf("create regional traffic session binding: %w", err)
		}
		err = tx.QueryRowContext(ctx, `SELECT account_id::text,remote_account_ref
			FROM regional_traffic_sessions
			WHERE region_id=$1 AND traffic_session_id=$2 FOR UPDATE`,
			regionID, in.TrafficSessionID).Scan(&accountID, &storedRemoteRef)
	}
	if err != nil {
		return RegionalTrafficSnapshotResult{}, fmt.Errorf("lock regional traffic session binding: %w", err)
	}
	if storedRemoteRef != in.RemoteAccountRef {
		return RegionalTrafficSnapshotResult{}, ErrRegionalTrafficConflict
	}

	_, err = tx.ExecContext(ctx, `INSERT INTO regional_traffic_streams
		(region_id,traffic_session_id,counter_generation,sequence,uploaded_bytes,downloaded_bytes,observed_at)
		VALUES($1,$2,$3,0,0,0,$4)
		ON CONFLICT (region_id,traffic_session_id,counter_generation) DO NOTHING`,
		regionID, in.TrafficSessionID, in.CounterGeneration, in.ObservedAt.UTC())
	if err != nil {
		return RegionalTrafficSnapshotResult{}, fmt.Errorf("initialize regional traffic generation: %w", err)
	}

	var sequence, uploaded, downloaded int64
	err = tx.QueryRowContext(ctx, `SELECT sequence,uploaded_bytes,downloaded_bytes
		FROM regional_traffic_streams
		WHERE region_id=$1 AND traffic_session_id=$2 AND counter_generation=$3
		FOR UPDATE`, regionID, in.TrafficSessionID, in.CounterGeneration).
		Scan(&sequence, &uploaded, &downloaded)
	if err != nil {
		return RegionalTrafficSnapshotResult{}, fmt.Errorf("lock regional traffic generation: %w", err)
	}

	var existingDigest []byte
	err = tx.QueryRowContext(ctx, `SELECT payload_sha256 FROM regional_traffic_snapshots
		WHERE region_id=$1 AND traffic_session_id=$2 AND counter_generation=$3 AND sequence=$4`,
		regionID, in.TrafficSessionID, in.CounterGeneration, in.Sequence).Scan(&existingDigest)
	if err == nil {
		if len(existingDigest) != sha256.Size || !equalHash(existingDigest, digest[:]) {
			return RegionalTrafficSnapshotResult{}, ErrRegionalTrafficConflict
		}
		if err := tx.Commit(); err != nil {
			return RegionalTrafficSnapshotResult{}, fmt.Errorf("commit duplicate regional traffic snapshot: %w", err)
		}
		return RegionalTrafficSnapshotResult{Accepted: true, Duplicate: true, Sequence: in.Sequence}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return RegionalTrafficSnapshotResult{}, fmt.Errorf("check regional traffic replay: %w", err)
	}
	if in.Sequence <= sequence {
		// A stale acknowledgement is safe only when the committed high-water
		// mark proves it already covers the snapshot's cumulative counters.
		// Equal sequence without its digest row is inconsistent and must fail
		// closed rather than acknowledging an unverifiable payload.
		if in.Sequence == sequence || in.UploadedBytes > uploaded || in.DownloadedBytes > downloaded {
			return RegionalTrafficSnapshotResult{}, ErrRegionalTrafficConflict
		}
		if err := tx.Commit(); err != nil { return RegionalTrafficSnapshotResult{}, fmt.Errorf("commit stale regional traffic acknowledgement: %w", err) }
		return RegionalTrafficSnapshotResult{Accepted:true,Stale:true,Sequence:sequence},nil
	}
	deltaBytes, err := regionalTrafficDelta(in.UploadedBytes, in.DownloadedBytes, uploaded, downloaded)
	if err != nil {
		return RegionalTrafficSnapshotResult{}, err
	}

	_, err = tx.ExecContext(ctx, `INSERT INTO regional_traffic_snapshots
		(region_id,traffic_session_id,remote_account_ref,account_id,counter_generation,sequence,uploaded_bytes,downloaded_bytes,observed_at,payload_sha256)
		VALUES($1,$2,$3,$4::uuid,$5,$6,$7,$8,$9,$10)`,
		regionID, in.TrafficSessionID, in.RemoteAccountRef, accountID, in.CounterGeneration, in.Sequence,
		in.UploadedBytes, in.DownloadedBytes, in.ObservedAt.UTC(), digest[:])
	if err != nil {
		return RegionalTrafficSnapshotResult{}, fmt.Errorf("persist regional traffic snapshot: %w", err)
	}

	_, err = tx.ExecContext(ctx, `UPDATE regional_traffic_streams SET sequence=$1,
		uploaded_bytes=$2,downloaded_bytes=$3,observed_at=$4,updated_at=now()
		WHERE region_id=$5 AND traffic_session_id=$6 AND counter_generation=$7`,
		in.Sequence, in.UploadedBytes, in.DownloadedBytes, in.ObservedAt.UTC(),
		regionID, in.TrafficSessionID, in.CounterGeneration)
	if err != nil {
		return RegionalTrafficSnapshotResult{}, fmt.Errorf("advance regional traffic generation: %w", err)
	}
	// The stream high-water mark and account-period usage advance in the same
	// transaction. Duplicate and stale snapshots return above, so they cannot
	// increment usage twice; reset generations contribute only their own delta.
	if deltaBytes > 0 {
		periodStart := time.Date(in.ObservedAt.UTC().Year(), in.ObservedAt.UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
		_, err = tx.ExecContext(ctx, `INSERT INTO traffic_usage(account_id,period_start,bytes_used)
			VALUES($1::uuid,$2::date,$3)
			ON CONFLICT (account_id,period_start) DO UPDATE
			SET bytes_used=traffic_usage.bytes_used+EXCLUDED.bytes_used,updated_at=now()`,
			accountID, periodStart.Format("2006-01-02"), deltaBytes)
		if err != nil {
			return RegionalTrafficSnapshotResult{}, fmt.Errorf("aggregate regional traffic usage: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return RegionalTrafficSnapshotResult{}, fmt.Errorf("commit regional traffic snapshot: %w", err)
	}
	return RegionalTrafficSnapshotResult{Accepted: true, Sequence: in.Sequence}, nil
}
