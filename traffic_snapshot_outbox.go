package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	trafficOutboxVersion = 1
	trafficOutboxMaxFileBytes = 64 << 20
	trafficOutboxMaxSnapshots = 100000
	trafficOutboxMaxErrorBytes = 256
)

var (
	errTrafficOutboxFull = errors.New("traffic snapshot outbox is full")
	errTrafficOutboxCorrupt = errors.New("traffic snapshot outbox is corrupt")
)

type trafficSnapshot struct {
	ID             string `json:"id"`
	SessionID      string `json:"session_id"`
	Generation     uint64 `json:"generation"`
	Sequence       uint64 `json:"sequence"`
	DownBytes      int64  `json:"down_bytes"`
	UpBytes        int64  `json:"up_bytes"`
	CreatedAt      int64  `json:"created_at"`
	Attempts       uint32 `json:"attempts,omitempty"`
	NextAttemptAt  int64  `json:"next_attempt_at,omitempty"`
	LastError      string `json:"last_error,omitempty"`
	Checksum       string `json:"checksum"`
}

type trafficSnapshotOutboxFile struct {
	Version       int                 `json:"version"`
	NextSequences map[string]uint64   `json:"next_sequences"`
	Snapshots     []trafficSnapshot   `json:"snapshots"`
}

type trafficSnapshotOutbox struct {
	mu   sync.Mutex
	path string
	data trafficSnapshotOutboxFile
}

func openTrafficSnapshotOutbox(path string) (*trafficSnapshotOutbox, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("traffic outbox path is required")
	}
	dir := filepath.Dir(path)
	if err := ensurePrivateDatabaseDirectory(dir); err != nil {
		return nil, fmt.Errorf("prepare traffic outbox directory: %w", err)
	}
	outbox := &trafficSnapshotOutbox{
		path: path,
		data: trafficSnapshotOutboxFile{Version: trafficOutboxVersion, NextSequences: make(map[string]uint64), Snapshots: []trafficSnapshot{}},
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return outbox, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() > trafficOutboxMaxFileBytes {
		return nil, fmt.Errorf("%w: unsafe file type or size", errTrafficOutboxCorrupt)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var loaded trafficSnapshotOutboxFile
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return nil, fmt.Errorf("%w: %v", errTrafficOutboxCorrupt, err)
	}
	if loaded.Version != trafficOutboxVersion || loaded.NextSequences == nil || len(loaded.Snapshots) > trafficOutboxMaxSnapshots {
		return nil, fmt.Errorf("%w: unsupported version or invalid bounds", errTrafficOutboxCorrupt)
	}
	seen := make(map[string]struct{}, len(loaded.Snapshots))
	for _, snapshot := range loaded.Snapshots {
		if err := validateTrafficSnapshot(snapshot); err != nil {
			return nil, fmt.Errorf("%w: %v", errTrafficOutboxCorrupt, err)
		}
		if _, exists := seen[snapshot.ID]; exists {
			return nil, fmt.Errorf("%w: duplicate snapshot id", errTrafficOutboxCorrupt)
		}
		seen[snapshot.ID] = struct{}{}
		if loaded.NextSequences[snapshot.SessionID] < snapshot.Sequence {
			return nil, fmt.Errorf("%w: sequence watermark behind queued snapshot", errTrafficOutboxCorrupt)
		}
	}
	outbox.data = loaded
	return outbox, nil
}

func (o *trafficSnapshotOutbox) enqueue(sessionID string, generation uint64, downBytes, upBytes int64, now time.Time) (trafficSnapshot, error) {
	if o == nil {
		return trafficSnapshot{}, errors.New("traffic outbox is unavailable")
	}
	if strings.TrimSpace(sessionID) == "" || len(sessionID) > 128 || downBytes < 0 || upBytes < 0 || downBytes == 0 && upBytes == 0 {
		return trafficSnapshot{}, errors.New("invalid traffic snapshot")
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.data.Snapshots) >= trafficOutboxMaxSnapshots {
		return trafficSnapshot{}, errTrafficOutboxFull
	}
	sequence := o.data.NextSequences[sessionID] + 1
	if sequence == 0 {
		return trafficSnapshot{}, errors.New("traffic snapshot sequence exhausted")
	}
	var randomID [16]byte
	if _, err := rand.Read(randomID[:]); err != nil {
		return trafficSnapshot{}, fmt.Errorf("generate traffic snapshot id: %w", err)
	}
	snapshot := trafficSnapshot{
		ID: hex.EncodeToString(randomID[:]), SessionID: sessionID,
		Generation: generation, Sequence: sequence,
		DownBytes: downBytes, UpBytes: upBytes, CreatedAt: now.UTC().Unix(),
	}
	snapshot.Checksum = trafficSnapshotChecksum(snapshot)
	next := cloneTrafficSnapshotOutboxFile(o.data)
	next.NextSequences[sessionID] = sequence
	next.Snapshots = append(next.Snapshots, snapshot)
	if err := o.persistLocked(next); err != nil {
		return trafficSnapshot{}, err
	}
	o.data = next
	return snapshot, nil
}

func (o *trafficSnapshotOutbox) allSnapshots() []trafficSnapshot {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	result := append([]trafficSnapshot(nil), o.data.Snapshots...)
	sort.Slice(result, func(i, j int) bool {
		if result[i].SessionID == result[j].SessionID {
			return result[i].Sequence < result[j].Sequence
		}
		return result[i].SessionID < result[j].SessionID
	})
	return result
}

func (o *trafficSnapshotOutbox) pending(now time.Time, limit int) []trafficSnapshot {
	if o == nil || limit <= 0 {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	result := make([]trafficSnapshot, 0, min(limit, len(o.data.Snapshots)))
	nowUnix := now.UTC().Unix()
	for _, snapshot := range o.data.Snapshots {
		if snapshot.NextAttemptAt <= nowUnix {
			result = append(result, snapshot)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].CreatedAt == result[j].CreatedAt {
			if result[i].SessionID == result[j].SessionID {
				return result[i].Sequence < result[j].Sequence
			}
			return result[i].SessionID < result[j].SessionID
		}
		return result[i].CreatedAt < result[j].CreatedAt
	})
	if len(result) > limit {
		result = result[:limit]
	}
	return result
}

// markAttempt schedules bounded exponential backoff. Callers must invoke it only
// after a transport or server error; successful HTTP delivery is not an ACK.
func (o *trafficSnapshotOutbox) markAttempt(id string, now time.Time, sendErr error) error {
	if o == nil || strings.TrimSpace(id) == "" {
		return errors.New("traffic snapshot id is required")
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	next := cloneTrafficSnapshotOutboxFile(o.data)
	for i := range next.Snapshots {
		snapshot := &next.Snapshots[i]
		if snapshot.ID != id {
			continue
		}
		if snapshot.Attempts < ^uint32(0) {
			snapshot.Attempts++
		}
		delay := time.Second
		for n := uint32(1); n < snapshot.Attempts && delay < 30*time.Minute; n++ {
			delay *= 2
		}
		if delay > 30*time.Minute {
			delay = 30 * time.Minute
		}
		snapshot.NextAttemptAt = now.UTC().Add(delay).Unix()
		if sendErr != nil {
			snapshot.LastError = sendErr.Error()
			if len(snapshot.LastError) > trafficOutboxMaxErrorBytes {
				snapshot.LastError = snapshot.LastError[:trafficOutboxMaxErrorBytes]
			}
		} else {
			snapshot.LastError = "delivery was not acknowledged"
		}
		if err := o.persistLocked(next); err != nil {
			return err
		}
		o.data = next
		return nil
	}
	return os.ErrNotExist
}

// ack removes a snapshot only after the remote endpoint has explicitly confirmed
// its idempotency key. A successful socket write alone must never call this.
func (o *trafficSnapshotOutbox) ack(id string) error {
	if o == nil || strings.TrimSpace(id) == "" {
		return errors.New("traffic snapshot id is required")
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	next := cloneTrafficSnapshotOutboxFile(o.data)
	for i, snapshot := range next.Snapshots {
		if snapshot.ID == id {
			next.Snapshots = append(next.Snapshots[:i], next.Snapshots[i+1:]...)
			if err := o.persistLocked(next); err != nil {
				return err
			}
			o.data = next
			return nil
		}
	}
	return os.ErrNotExist
}

func (o *trafficSnapshotOutbox) persistLocked(next trafficSnapshotOutboxFile) error {
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if len(raw) > trafficOutboxMaxFileBytes {
		return errTrafficOutboxFull
	}
	if err := writeSyncedFileAtomically(o.path, raw, 0600); err != nil {
		return fmt.Errorf("persist traffic snapshot outbox: %w", err)
	}
	return nil
}

func cloneTrafficSnapshotOutboxFile(source trafficSnapshotOutboxFile) trafficSnapshotOutboxFile {
	clone := trafficSnapshotOutboxFile{
		Version: source.Version,
		NextSequences: make(map[string]uint64, len(source.NextSequences)),
		Snapshots: append([]trafficSnapshot(nil), source.Snapshots...),
	}
	for key, value := range source.NextSequences {
		clone.NextSequences[key] = value
	}
	return clone
}


func initTrafficSnapshotOutbox() error {
	if strings.TrimSpace(dbFile) == "" {
		return errors.New("database path is required for traffic outbox")
	}
	outbox, err := openTrafficSnapshotOutbox(dbFile + ".traffic-outbox.json")
	if err != nil {
		return err
	}
	trafficOutbox = outbox
	return recoverTrafficSnapshotOutbox()
}

// Recovery applies only snapshots not already committed to the local database.
// The sequence watermark is persisted in the same atomic database write as the
// counters, so a crash between database commit and outbox delivery is replay-safe.
func recoverTrafficSnapshotOutbox() error {
	if trafficOutbox == nil {
		return nil
	}
	dbMutex.Lock()
	defer dbMutex.Unlock()
	if db == nil {
		return errors.New("database is unavailable during traffic outbox recovery")
	}
	changed := false
	for _, snapshot := range trafficOutbox.allSnapshots() {
		if snapshot.SessionID == "admin" {
			if snapshot.Sequence <= db.AdminTrafficAppliedSequence {
				continue
			}
			if !addTrafficLocked("admin", true, snapshot.DownBytes, snapshot.UpBytes) {
				return errors.New("could not apply admin traffic snapshot")
			}
			db.AdminTrafficAppliedSequence = snapshot.Sequence
			changed = true
			continue
		}
		var password string
		var entry *PasswordEntry
		for candidatePassword, candidate := range db.Passwords {
			if candidate != nil && candidate.TrafficSessionID == snapshot.SessionID {
				password, entry = candidatePassword, candidate
				break
			}
		}
		// A deleted credential is deliberately not rebound to a different
		// password. Keep its snapshot queued for reconciliation or archival.
		if entry == nil {
			continue
		}
		if snapshot.Sequence <= entry.TrafficAppliedSequence {
			continue
		}
		if snapshot.Generation > entry.TrafficGeneration {
			return fmt.Errorf("traffic snapshot generation is ahead of credential %q", maskPassword(password))
		}
		if snapshot.Generation == entry.TrafficGeneration {
			if !addTrafficLocked(password, false, snapshot.DownBytes, snapshot.UpBytes) {
				return fmt.Errorf("could not apply traffic snapshot for credential %q", maskPassword(password))
			}
		}
		// Older generations are intentionally skipped after a statistics reset,
		// but their sequence is still consumed so later generations can advance.
		entry.TrafficAppliedSequence = snapshot.Sequence
		changed = true
	}
	if changed {
		atomic.StoreInt32(&dbTrafficDirty, 1)
		if err := saveTrafficCheckpoint(); err != nil {
			atomic.StoreInt32(&dbTrafficDirty, 1)
			return fmt.Errorf("persist recovered traffic snapshots: %w", err)
		}
	}
	return nil
}

func validateTrafficSnapshot(snapshot trafficSnapshot) error {
	if len(snapshot.ID) != 32 || snapshot.SessionID == "" || len(snapshot.SessionID) > 128 ||
		snapshot.Sequence == 0 || snapshot.DownBytes < 0 || snapshot.UpBytes < 0 ||
		snapshot.DownBytes == 0 && snapshot.UpBytes == 0 || snapshot.CreatedAt <= 0 {
		return errors.New("invalid snapshot fields")
	}
	if _, err := hex.DecodeString(snapshot.ID); err != nil {
		return errors.New("invalid snapshot id")
	}
	if snapshot.Checksum != trafficSnapshotChecksum(snapshot) {
		return errors.New("snapshot checksum mismatch")
	}
	return nil
}

func trafficSnapshotChecksum(snapshot trafficSnapshot) string {
	payload := struct {
		ID         string `json:"id"`
		SessionID  string `json:"session_id"`
		Generation uint64 `json:"generation"`
		Sequence   uint64 `json:"sequence"`
		DownBytes  int64  `json:"down_bytes"`
		UpBytes    int64  `json:"up_bytes"`
		CreatedAt  int64  `json:"created_at"`
	}{
		ID: snapshot.ID, SessionID: snapshot.SessionID, Generation: snapshot.Generation,
		Sequence: snapshot.Sequence, DownBytes: snapshot.DownBytes, UpBytes: snapshot.UpBytes,
		CreatedAt: snapshot.CreatedAt,
	}
	raw, _ := json.Marshal(payload)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
