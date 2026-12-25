package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

const (
	trafficOutboxVersion  = 1
	maxTrafficOutboxBytes = 16 << 20
	mainTrafficSessionID  = "main"
)

type trafficSnapshot struct {
	ID          string `json:"id"`
	SessionID   string `json:"session_id"`
	Sequence    uint64 `json:"sequence"`
	IsMain      bool   `json:"is_main,omitempty"`
	DownBytes   int64  `json:"down_bytes"`
	UpBytes     int64  `json:"up_bytes"`
	RecordedAt  int64  `json:"recorded_at"`
	Checksum    string `json:"checksum"`
}

type trafficOutbox struct {
	Version   int               `json:"version"`
	Snapshots []trafficSnapshot `json:"snapshots"`
	Checksum  string            `json:"checksum"`
}

func trafficOutboxPath() string {
	return dbFile + ".traffic-outbox"
}

func trafficSnapshotPayload(snapshot trafficSnapshot) any {
	return struct {
		ID         string `json:"id"`
		SessionID  string `json:"session_id"`
		Sequence   uint64 `json:"sequence"`
		IsMain     bool   `json:"is_main,omitempty"`
		DownBytes  int64  `json:"down_bytes"`
		UpBytes    int64  `json:"up_bytes"`
		RecordedAt int64  `json:"recorded_at"`
	}{
		ID: snapshot.ID, SessionID: snapshot.SessionID, Sequence: snapshot.Sequence,
		IsMain: snapshot.IsMain, DownBytes: snapshot.DownBytes, UpBytes: snapshot.UpBytes,
		RecordedAt: snapshot.RecordedAt,
	}
}

func trafficSnapshotChecksum(snapshot trafficSnapshot) (string, error) {
	data, err := json.Marshal(trafficSnapshotPayload(snapshot))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func trafficOutboxChecksum(outbox trafficOutbox) (string, error) {
	data, err := json.Marshal(struct {
		Version   int               `json:"version"`
		Snapshots []trafficSnapshot `json:"snapshots"`
	}{Version: outbox.Version, Snapshots: outbox.Snapshots})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func validateTrafficSnapshot(snapshot trafficSnapshot) error {
	if strings.TrimSpace(snapshot.SessionID) == "" || snapshot.Sequence == 0 ||
		snapshot.RecordedAt <= 0 || snapshot.DownBytes < 0 || snapshot.UpBytes < 0 ||
		(snapshot.DownBytes == 0 && snapshot.UpBytes == 0) {
		return errors.New("traffic snapshot has invalid identity, sequence, timestamp, or counters")
	}
	if snapshot.IsMain != (snapshot.SessionID == mainTrafficSessionID) {
		return errors.New("traffic snapshot main-session marker does not match its identity")
	}
	expectedID := fmt.Sprintf("%s/%d", snapshot.SessionID, snapshot.Sequence)
	if snapshot.ID != expectedID {
		return errors.New("traffic snapshot id does not match its session sequence")
	}
	checksum, err := trafficSnapshotChecksum(snapshot)
	if err != nil {
		return err
	}
	if snapshot.Checksum == "" || snapshot.Checksum != checksum {
		return errors.New("traffic snapshot checksum mismatch")
	}
	return nil
}

func loadTrafficOutbox(path string) (trafficOutbox, error) {
	outbox := trafficOutbox{Version: trafficOutboxVersion}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return outbox, nil
	}
	if err != nil {
		return outbox, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return outbox, fmt.Errorf("traffic outbox must be a regular file: %s", path)
	}
	if info.Size() <= 0 || info.Size() > maxTrafficOutboxBytes {
		return outbox, errors.New("traffic outbox size is outside the allowed range")
	}
	file, err := os.Open(path)
	if err != nil {
		return outbox, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxTrafficOutboxBytes+1))
	if err != nil {
		return outbox, err
	}
	if len(data) == 0 || len(data) > maxTrafficOutboxBytes {
		return outbox, errors.New("traffic outbox size is outside the allowed range")
	}
	if err := decodeSingleJSONDocument(data, &outbox); err != nil {
		return outbox, fmt.Errorf("invalid traffic outbox JSON: %w", err)
	}
	if outbox.Version != trafficOutboxVersion {
		return outbox, fmt.Errorf("unsupported traffic outbox version %d", outbox.Version)
	}
	seen := make(map[string]struct{}, len(outbox.Snapshots))
	for _, snapshot := range outbox.Snapshots {
		if err := validateTrafficSnapshot(snapshot); err != nil {
			return outbox, err
		}
		if _, exists := seen[snapshot.ID]; exists {
			return outbox, fmt.Errorf("duplicate traffic snapshot %q", snapshot.ID)
		}
		seen[snapshot.ID] = struct{}{}
	}
	checksum, err := trafficOutboxChecksum(outbox)
	if err != nil {
		return outbox, err
	}
	if outbox.Checksum == "" || outbox.Checksum != checksum {
		return outbox, errors.New("traffic outbox checksum mismatch")
	}
	return outbox, nil
}

func persistTrafficOutbox(path string, outbox trafficOutbox) error {
	outbox.Version = trafficOutboxVersion
	seen := make(map[string]struct{}, len(outbox.Snapshots))
	for _, snapshot := range outbox.Snapshots {
		if err := validateTrafficSnapshot(snapshot); err != nil {
			return err
		}
		if _, exists := seen[snapshot.ID]; exists {
			return fmt.Errorf("duplicate traffic snapshot %q", snapshot.ID)
		}
		seen[snapshot.ID] = struct{}{}
	}
	checksum, err := trafficOutboxChecksum(outbox)
	if err != nil {
		return err
	}
	outbox.Checksum = checksum
	data, err := json.MarshalIndent(outbox, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > maxTrafficOutboxBytes {
		return errors.New("traffic outbox reached its maximum size")
	}
	dir := filepath.Dir(path)
	if err := ensurePrivateDatabaseDirectory(dir); err != nil {
		return err
	}
	return writeSyncedFileAtomically(path, data, 0600)
}

func removeTrafficOutbox(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return syncDirectory(filepath.Dir(path))
}

func trafficSessionSequenceLocked(sessionID string, isMain bool) uint64 {
	if isMain {
		return db.AdminTrafficSnapshotSequence
	}
	for _, entry := range db.Passwords {
		if entry != nil && entry.TrafficSessionID == sessionID {
			return entry.TrafficSnapshotSequence
		}
	}
	return 0
}

func findTrafficPasswordBySessionIDLocked(sessionID string) string {
	for password, entry := range db.Passwords {
		if entry != nil && entry.TrafficSessionID == sessionID {
			return password
		}
	}
	return ""
}

// applyTrafficOutboxLocked is called with dbMutex held. A snapshot is removed
// only after the database checkpoint has durably recorded its sequence.
func applyTrafficOutboxLocked() error {
	path := trafficOutboxPath()
	outbox, err := loadTrafficOutbox(path)
	if err != nil {
		return err
	}
	if len(outbox.Snapshots) == 0 {
		return nil
	}

	remaining := make([]trafficSnapshot, 0, len(outbox.Snapshots))
	resolved := false
	for _, snapshot := range outbox.Snapshots {
		current := trafficSessionSequenceLocked(snapshot.SessionID, snapshot.IsMain)
		if current >= snapshot.Sequence {
			resolved = true
			continue
		}
		if snapshot.Sequence != current+1 {
			remaining = append(remaining, snapshot)
			continue
		}

		password := db.MainPassword
		if !snapshot.IsMain {
			password = findTrafficPasswordBySessionIDLocked(snapshot.SessionID)
			if password == "" {
				remaining = append(remaining, snapshot)
				continue
			}
		}
		if !addTrafficLocked(password, snapshot.IsMain, snapshot.DownBytes, snapshot.UpBytes) {
			remaining = append(remaining, snapshot)
			continue
		}
		if snapshot.IsMain {
			db.AdminTrafficSnapshotSequence = snapshot.Sequence
		} else {
			db.Passwords[password].TrafficSnapshotSequence = snapshot.Sequence
		}
		resolved = true
	}

	if !resolved {
		return nil
	}
	if err := saveTrafficCheckpoint(); err != nil {
		atomic.StoreInt32(&dbTrafficDirty, 1)
		return fmt.Errorf("persist traffic snapshot checkpoint: %w", err)
	}
	atomic.StoreInt32(&dbTrafficDirty, 0)
	// The sequence persisted in passwords.json makes replay safe if this
	// outbox rewrite or removal fails after the database commit.
	if len(remaining) == 0 {
		return removeTrafficOutbox(path)
	}
	outbox.Snapshots = remaining
	return persistTrafficOutbox(path, outbox)
}

func newTrafficSnapshot(sessionID string, isMain bool, sequence uint64, down, up int64) (trafficSnapshot, error) {
	snapshot := trafficSnapshot{
		ID: fmt.Sprintf("%s/%d", sessionID, sequence), SessionID: sessionID,
		Sequence: sequence, IsMain: isMain, DownBytes: down, UpBytes: up,
		RecordedAt: time.Now().Unix(),
	}
	checksum, err := trafficSnapshotChecksum(snapshot)
	if err != nil {
		return trafficSnapshot{}, err
	}
	snapshot.Checksum = checksum
	return snapshot, validateTrafficSnapshot(snapshot)
}

// flushAccessTrafficDurably persists immutable snapshots before decrementing
// volatile counters. The database sequence is the idempotency receipt.
func flushAccessTrafficDurably(items []*accessRuntime) error {
	if db == nil || dbFile == "" {
		return errors.New("traffic accounting database is not initialized")
	}
	path := trafficOutboxPath()
	outbox, err := loadTrafficOutbox(path)
	if err != nil {
		return err
	}

	added := make([]struct {
		runtime *accessRuntime
		down    int64
		up      int64
	}, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		down, up := item.pendingDown.Load(), item.pendingUp.Load()
		if down <= 0 && up <= 0 {
			continue
		}
		sessionID := mainTrafficSessionID
		isMain := item.identity.isMain
		if !isMain {
			entry := db.Passwords[item.identity.password]
			if entry == nil || strings.TrimSpace(entry.TrafficSessionID) == "" {
				continue
			}
			sessionID = entry.TrafficSessionID
		}
		sequence := trafficSessionSequenceLocked(sessionID, isMain)
		for _, queued := range outbox.Snapshots {
			if queued.SessionID == sessionID && queued.Sequence > sequence {
				sequence = queued.Sequence
			}
		}
		snapshot, err := newTrafficSnapshot(sessionID, isMain, sequence+1, down, up)
		if err != nil {
			return err
		}
		outbox.Snapshots = append(outbox.Snapshots, snapshot)
		added = append(added, struct {
			runtime *accessRuntime
			down    int64
			up      int64
		}{runtime: item, down: down, up: up})
	}
	if len(added) > 0 {
		if err := persistTrafficOutbox(path, outbox); err != nil {
			return fmt.Errorf("persist traffic snapshots: %w", err)
		}
		// Subtract only the counters included in the fsynced snapshot. Concurrent
		// packet accounting remains in the atomics for the next checkpoint.
		for _, item := range added {
			if item.down > 0 {
				item.runtime.pendingDown.Add(-item.down)
			}
			if item.up > 0 {
				item.runtime.pendingUp.Add(-item.up)
			}
		}
	}
	return applyTrafficOutboxLocked()
}
