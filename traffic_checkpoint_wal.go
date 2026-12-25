package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"sync/atomic"
	"time"
)

const (
	trafficCheckpointWALVersion = 1
	maxTrafficCheckpointWALBytes = 16 << 20
	maxTrafficCheckpointWALRecords = 100000
)

type trafficCheckpointWALRecord struct {
	SessionID string `json:"session_id"`
	Generation uint64 `json:"generation"`
	Day string `json:"day"`
	DownBytes int64 `json:"down_bytes"`
	UpBytes int64 `json:"up_bytes"`
}

type trafficCheckpointWALPayload struct {
	Version int `json:"version"`
	Sequence uint64 `json:"sequence"`
	Records []trafficCheckpointWALRecord `json:"records"`
}

type trafficCheckpointWAL struct {
	Version int `json:"version"`
	Sequence uint64 `json:"sequence"`
	Records []trafficCheckpointWALRecord `json:"records"`
	Checksum string `json:"checksum"`
}

type trafficWALRecordKey struct {
	sessionID string
	generation uint64
	day string
}

type trafficWALTargetKind uint8

const (
	trafficWALTargetAdmin trafficWALTargetKind = iota + 1
	trafficWALTargetCurrent
	trafficWALTargetHistory
	trafficWALTargetDeleted
)

type trafficWALTarget struct {
	kind trafficWALTargetKind
	entry *PasswordEntry
	deletedKey string
	historyIndex int
	downBytes int64
	upBytes int64
}

type trafficWALAggregate struct {
	target trafficWALTarget
	downBytes int64
	upBytes int64
	byDay map[string]trafficWALDayAggregate
}

type trafficWALDayAggregate struct {
	downBytes int64
	upBytes int64
}

var (
	trafficWALState *trafficCheckpointWAL
	trafficWALPersistedSequence uint64
	trafficWALUnavailable atomic.Bool
)

var errTrafficCheckpointUnavailable = errors.New("durable traffic checkpoint storage is unavailable")

func trafficCheckpointWALPath() string {
	if dbFile == "" {
		return ""
	}
	return dbFile + ".traffic-wal.json"
}

func trafficWALMaxInt64() int64 {
	return int64(^uint64(0) >> 1)
}

func checkedTrafficAdd(current, delta int64) (int64, bool) {
	if current < 0 || delta < 0 || delta > trafficWALMaxInt64()-current {
		return 0, false
	}
	return current + delta, true
}

func trafficWALRecordLess(a, b trafficCheckpointWALRecord) bool {
	if a.SessionID != b.SessionID { return a.SessionID < b.SessionID }
	if a.Generation != b.Generation { return a.Generation < b.Generation }
	return a.Day < b.Day
}

func mergeTrafficWALRecords(records []trafficCheckpointWALRecord) ([]trafficCheckpointWALRecord, error) {
	merged := make(map[trafficWALRecordKey]trafficCheckpointWALRecord, len(records))
	for _, record := range records {
		key := trafficWALRecordKey{sessionID: record.SessionID, generation: record.Generation, day: record.Day}
		current := merged[key]
		if current.SessionID == "" {
			current = record
		} else {
			var ok bool
			current.DownBytes, ok = checkedTrafficAdd(current.DownBytes, record.DownBytes)
			if !ok { return nil, errors.New("traffic WAL download counter overflow") }
			current.UpBytes, ok = checkedTrafficAdd(current.UpBytes, record.UpBytes)
			if !ok { return nil, errors.New("traffic WAL upload counter overflow") }
		}
		merged[key] = current
	}
	result := make([]trafficCheckpointWALRecord, 0, len(merged))
	for _, record := range merged { result = append(result, record) }
	sort.Slice(result, func(i, j int) bool { return trafficWALRecordLess(result[i], result[j]) })
	if len(result) > maxTrafficCheckpointWALRecords {
		return nil, fmt.Errorf("traffic WAL contains too many records: %d", len(result))
	}
	return result, nil
}

func trafficWALChecksum(version int, sequence uint64, records []trafficCheckpointWALRecord) (string, error) {
	payload, err := json.Marshal(trafficCheckpointWALPayload{Version: version, Sequence: sequence, Records: records})
	if err != nil { return "", err }
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}

func validateTrafficCheckpointWAL(wal *trafficCheckpointWAL) error {
	if wal == nil || wal.Version != trafficCheckpointWALVersion || wal.Sequence == 0 {
		return errors.New("unsupported or invalid traffic WAL header")
	}
	if len(wal.Records) == 0 || len(wal.Records) > maxTrafficCheckpointWALRecords {
		return errors.New("traffic WAL record count is outside allowed bounds")
	}
	normalized, err := mergeTrafficWALRecords(wal.Records)
	if err != nil { return err }
	if len(normalized) != len(wal.Records) {
		return errors.New("traffic WAL contains duplicate stream/day records")
	}
	for i, record := range wal.Records {
		if i > 0 && !trafficWALRecordLess(wal.Records[i-1], record) {
			return errors.New("traffic WAL records are not in canonical order")
		}
		if record.SessionID != "admin" && !validTrafficSessionID(record.SessionID) {
			return errors.New("traffic WAL contains an invalid session ID")
		}
		if record.SessionID == "admin" && record.Generation != 0 {
			return errors.New("admin traffic WAL generation must be zero")
		}
		if record.DownBytes < 0 || record.UpBytes < 0 || (record.DownBytes == 0 && record.UpBytes == 0) {
			return errors.New("traffic WAL contains an invalid byte delta")
		}
		day, err := time.Parse("2006-01-02", record.Day)
		if err != nil || day.Format("2006-01-02") != record.Day {
			return errors.New("traffic WAL contains an invalid traffic day")
		}
	}
	expected, err := trafficWALChecksum(wal.Version, wal.Sequence, wal.Records)
	if err != nil { return fmt.Errorf("calculate traffic WAL checksum: %w", err) }
	if len(wal.Checksum) != len(expected) || subtle.ConstantTimeCompare([]byte(wal.Checksum), []byte(expected)) != 1 {
		return errors.New("traffic WAL checksum mismatch")
	}
	return nil
}

func readTrafficCheckpointWAL(path string) (*trafficCheckpointWAL, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) { return nil, nil }
	if err != nil { return nil, fmt.Errorf("inspect traffic WAL: %w", err) }
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("traffic WAL must be a regular non-symlink file")
	}
	if info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("traffic WAL permissions must be 0600 or stricter")
	}
	if info.Size() <= 0 || info.Size() > maxTrafficCheckpointWALBytes {
		return nil, errors.New("traffic WAL size is outside allowed bounds")
	}
	file, err := os.Open(path)
	if err != nil { return nil, fmt.Errorf("open traffic WAL: %w", err) }
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxTrafficCheckpointWALBytes+1))
	if err != nil { return nil, fmt.Errorf("read traffic WAL: %w", err) }
	if len(data) == 0 || len(data) > maxTrafficCheckpointWALBytes {
		return nil, errors.New("traffic WAL exceeded the allowed read size")
	}
	var wal trafficCheckpointWAL
	if err := decodeSingleJSONDocument(data, &wal); err != nil {
		return nil, fmt.Errorf("decode traffic WAL: %w", err)
	}
	if err := validateTrafficCheckpointWAL(&wal); err != nil {
		return nil, fmt.Errorf("validate traffic WAL: %w", err)
	}
	return &wal, nil
}

func writeTrafficCheckpointWAL(path string, wal *trafficCheckpointWAL) error {
	if wal == nil { return errors.New("traffic WAL snapshot is required") }
	records, err := mergeTrafficWALRecords(wal.Records)
	if err != nil { return err }
	wal.Version = trafficCheckpointWALVersion
	wal.Records = records
	wal.Checksum, err = trafficWALChecksum(wal.Version, wal.Sequence, wal.Records)
	if err != nil { return fmt.Errorf("calculate traffic WAL checksum: %w", err) }
	if err := validateTrafficCheckpointWAL(wal); err != nil { return err }
	data, err := json.Marshal(wal)
	if err != nil { return fmt.Errorf("encode traffic WAL: %w", err) }
	if len(data) > maxTrafficCheckpointWALBytes { return errors.New("traffic WAL exceeds maximum file size") }
	if err := ensurePrivateDatabaseDirectory(filepath.Dir(path)); err != nil { return err }
	return writeSyncedFileAtomically(path, data, 0600)
}

func removeTrafficCheckpointWAL(path string) error {
	if path == "" { return errors.New("traffic WAL path is empty") }
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove traffic WAL: %w", err)
	}
	if err := syncDirectory(filepath.Dir(path)); err != nil {
		return fmt.Errorf("sync traffic WAL directory after removal: %w", err)
	}
	return nil
}

var removeTrafficCheckpointWALFile = removeTrafficCheckpointWAL
var trafficWALAfterDurableHook func()

func findTrafficWALTargetLocked(record trafficCheckpointWALRecord) (trafficWALTarget, error) {
	if db == nil { return trafficWALTarget{}, errors.New("traffic WAL database is unavailable") }
	if record.SessionID == "admin" {
		if record.Generation != 0 { return trafficWALTarget{}, errors.New("admin traffic WAL generation mismatch") }
		return trafficWALTarget{kind: trafficWALTargetAdmin, historyIndex: -1, downBytes: db.AdminDownBytes, upBytes: db.AdminUpBytes}, nil
	}
	var target trafficWALTarget
	found := false
	for _, entry := range db.Passwords {
		if entry == nil || entry.TrafficSessionID != record.SessionID { continue }
		if found { return trafficWALTarget{}, errors.New("traffic session ID is duplicated in active credentials") }
		found = true
		if record.Generation > entry.TrafficGeneration {
			return trafficWALTarget{}, errors.New("traffic WAL generation is newer than the active credential")
		}
		if record.Generation == entry.TrafficGeneration {
			target = trafficWALTarget{kind: trafficWALTargetCurrent, entry: entry, historyIndex: -1, downBytes: entry.DownBytes, upBytes: entry.UpBytes}
			continue
		}
		index := -1
		for i := range entry.TrafficHistory {
			if entry.TrafficHistory[i].Generation == record.Generation {
				if index >= 0 { return trafficWALTarget{}, errors.New("traffic history contains a duplicate generation") }
				index = i
			}
		}
		if index < 0 {
			if len(entry.TrafficHistory) >= maxPendingTrafficGenerations {
				return trafficWALTarget{}, errors.New("active traffic history is full; cannot safely restore a late WAL generation")
			}
			target = trafficWALTarget{kind: trafficWALTargetHistory, entry: entry, historyIndex: -1}
		} else {
			history := entry.TrafficHistory[index]
			target = trafficWALTarget{kind: trafficWALTargetHistory, entry: entry, historyIndex: index, downBytes: history.DownBytes, upBytes: history.UpBytes}
		}
	}
	for key, deleted := range db.DeletedTraffic {
		if deleted.TrafficSessionID != record.SessionID { continue }
		if found { return trafficWALTarget{}, errors.New("traffic session ID exists as both active and deleted") }
		found = true
		index := -1
		for i := range deleted.TrafficHistory {
			if deleted.TrafficHistory[i].Generation == record.Generation {
				if index >= 0 { return trafficWALTarget{}, errors.New("deleted traffic history contains a duplicate generation") }
				index = i
			}
		}
		if index < 0 {
			if len(deleted.TrafficHistory) >= maxPendingTrafficGenerations {
				return trafficWALTarget{}, errors.New("deleted traffic history is full; cannot safely restore a late WAL generation")
			}
			target = trafficWALTarget{kind: trafficWALTargetDeleted, deletedKey: key, historyIndex: -1}
		} else {
			history := deleted.TrafficHistory[index]
			target = trafficWALTarget{kind: trafficWALTargetDeleted, deletedKey: key, historyIndex: index, downBytes: history.DownBytes, upBytes: history.UpBytes}
		}
	}
	if !found { return trafficWALTarget{}, fmt.Errorf("traffic WAL session %s generation %d has no active or retained target", record.SessionID, record.Generation) }
	return target, nil
}

func trafficWALBucketTotals(buckets []TrafficBucket, day string) (int64, int64) {
	for _, bucket := range buckets {
		if bucket.Date == day { return bucket.DownBytes, bucket.UpBytes }
	}
	return 0, 0
}

func validateTrafficWALRecordsLocked(records []trafficCheckpointWALRecord) error {
	aggregates := make(map[trafficWALRecordKey]*trafficWALAggregate)
	for _, record := range records {
		target, err := findTrafficWALTargetLocked(record)
		if err != nil { return err }
		key := trafficWALRecordKey{sessionID: record.SessionID, generation: record.Generation}
		aggregate := aggregates[key]
		if aggregate == nil {
			aggregate = &trafficWALAggregate{target: target, byDay: make(map[string]trafficWALDayAggregate)}
			aggregates[key] = aggregate
		}
		var ok bool
		aggregate.downBytes, ok = checkedTrafficAdd(aggregate.downBytes, record.DownBytes)
		if !ok { return errors.New("traffic WAL aggregate download counter overflow") }
		aggregate.upBytes, ok = checkedTrafficAdd(aggregate.upBytes, record.UpBytes)
		if !ok { return errors.New("traffic WAL aggregate upload counter overflow") }
		day := aggregate.byDay[record.Day]
		day.downBytes, ok = checkedTrafficAdd(day.downBytes, record.DownBytes)
		if !ok { return errors.New("traffic WAL daily download counter overflow") }
		day.upBytes, ok = checkedTrafficAdd(day.upBytes, record.UpBytes)
		if !ok { return errors.New("traffic WAL daily upload counter overflow") }
		aggregate.byDay[record.Day] = day
	}
	for _, aggregate := range aggregates {
		if _, ok := checkedTrafficAdd(aggregate.target.downBytes, aggregate.downBytes); !ok {
			return errors.New("traffic WAL target download counter overflow")
		}
		if _, ok := checkedTrafficAdd(aggregate.target.upBytes, aggregate.upBytes); !ok {
			return errors.New("traffic WAL target upload counter overflow")
		}
		var buckets []TrafficBucket
		switch aggregate.target.kind {
		case trafficWALTargetAdmin:
			buckets = db.AdminTraffic
		case trafficWALTargetCurrent:
			buckets = aggregate.target.entry.Traffic
		}
		for day, delta := range aggregate.byDay {
			down, up := trafficWALBucketTotals(buckets, day)
			if _, ok := checkedTrafficAdd(down, delta.downBytes); !ok { return errors.New("traffic WAL daily bucket download overflow") }
			if _, ok := checkedTrafficAdd(up, delta.upBytes); !ok { return errors.New("traffic WAL daily bucket upload overflow") }
		}
	}
	return nil
}

func applyTrafficWALRecordsLocked(records []trafficCheckpointWALRecord) {
	now := time.Now().Unix()
	for _, record := range records {
		target, err := findTrafficWALTargetLocked(record)
		if err != nil { panic(fmt.Sprintf("validated traffic WAL target disappeared: %v", err)) }
		switch target.kind {
		case trafficWALTargetAdmin:
			db.AdminDownBytes += record.DownBytes
			db.AdminUpBytes += record.UpBytes
			db.AdminTraffic = addTrafficBucket(db.AdminTraffic, record.Day, record.DownBytes, record.UpBytes)
		case trafficWALTargetCurrent:
			target.entry.DownBytes += record.DownBytes
			target.entry.UpBytes += record.UpBytes
			target.entry.Traffic = addTrafficBucket(target.entry.Traffic, record.Day, record.DownBytes, record.UpBytes)
		case trafficWALTargetHistory:
			if target.historyIndex < 0 {
				target.entry.TrafficHistory = append(target.entry.TrafficHistory, TrafficGenerationSnapshot{
					Generation: record.Generation, DownBytes: record.DownBytes, UpBytes: record.UpBytes, ObservedAt: now,
				})
				sort.Slice(target.entry.TrafficHistory, func(i, j int) bool { return target.entry.TrafficHistory[i].Generation < target.entry.TrafficHistory[j].Generation })
			} else {
				history := &target.entry.TrafficHistory[target.historyIndex]
				history.DownBytes += record.DownBytes
				history.UpBytes += record.UpBytes
				if now > history.ObservedAt { history.ObservedAt = now }
			}
		case trafficWALTargetDeleted:
			deleted := db.DeletedTraffic[target.deletedKey]
			if target.historyIndex < 0 {
				deleted.TrafficHistory = append(deleted.TrafficHistory, TrafficGenerationSnapshot{
					Generation: record.Generation, DownBytes: record.DownBytes, UpBytes: record.UpBytes, ObservedAt: now,
				})
				sort.Slice(deleted.TrafficHistory, func(i, j int) bool { return deleted.TrafficHistory[i].Generation < deleted.TrafficHistory[j].Generation })
			} else {
				history := &deleted.TrafficHistory[target.historyIndex]
				history.DownBytes += record.DownBytes
				history.UpBytes += record.UpBytes
				if now > history.ObservedAt { history.ObservedAt = now }
			}
			db.DeletedTraffic[target.deletedKey] = deleted
		}
	}
}

func recoverTrafficCheckpointWAL() error {
	if db == nil { return errors.New("database must be loaded before traffic WAL recovery") }
	path := trafficCheckpointWALPath()
	wal, err := readTrafficCheckpointWAL(path)
	if err != nil { return err }
	trafficWALPersistedSequence = db.TrafficWALSequence
	trafficWALState = wal
	if wal == nil {
		trafficWALUnavailable.Store(false)
		return nil
	}
	if wal.Sequence <= db.TrafficWALSequence {
		if err := removeTrafficCheckpointWALFile(path); err != nil {
			log.Printf("[TRAFFIC] подтверждённый WAL ожидает удаления: %v", err)
			trafficWALUnavailable.Store(true)
			return nil
		}
		trafficWALState = nil
		trafficWALUnavailable.Store(false)
		return nil
	}
	if wal.Sequence != db.TrafficWALSequence+1 {
		return fmt.Errorf("traffic WAL sequence gap: database=%d wal=%d", db.TrafficWALSequence, wal.Sequence)
	}
	if err := validateTrafficWALRecordsLocked(wal.Records); err != nil {
		return fmt.Errorf("traffic WAL replay rejected: %w", err)
	}
	applyTrafficWALRecordsLocked(wal.Records)
	db.TrafficWALSequence = wal.Sequence
	atomic.StoreInt32(&dbTrafficDirty, 1)
	if err := saveTrafficCheckpoint(); err != nil {
		atomic.StoreInt32(&dbTrafficDirty, 1)
		return fmt.Errorf("persist replayed traffic WAL: %w", err)
	}
	trafficWALPersistedSequence = wal.Sequence
	trafficWALUnavailable.Store(false)
	atomic.StoreInt32(&dbTrafficDirty, 0)
	if err := removeTrafficCheckpointWALFile(path); err != nil {
		log.Printf("[TRAFFIC] восстановленный WAL уже сохранён в базе, но ожидает удаления: %v", err)
		trafficWALUnavailable.Store(true)
		return nil
	}
	trafficWALState = nil
	trafficWALUnavailable.Store(false)
	return nil
}

func markTrafficCheckpointDirty() {
	atomic.StoreInt32(&dbTrafficDirty, 1)
}

func pruneIdleTrafficRuntimes() {
	accessRuntimes.mu.Lock()
	defer accessRuntimes.mu.Unlock()
	for key, item := range accessRuntimes.items {
		if item == nil || item.activeWorkers != 0 || item.pendingDown.Load() != 0 || item.pendingUp.Load() != 0 {
			continue
		}
		// Keep the last-disconnect timestamp for the currently active
		// credential; stale generations and deleted credentials can be pruned.
		if !item.identity.isMain && !item.disconnectedAt.IsZero() && db != nil {
			if entry := db.Passwords[item.identity.password]; entry != nil &&
				entry.TrafficSessionID == item.identity.trafficSessionID {
				keep := entry.TrafficGeneration == item.identity.trafficGeneration
				if !keep {
					for _, history := range entry.TrafficHistory {
						if history.Generation == item.identity.trafficGeneration {
							keep = true
							break
						}
					}
				}
				if keep { continue }
			}
		}
		delete(accessRuntimes.items, key)
	}
}

func checkpointTrafficWAL() error {
	accessRuntimes.mu.Lock()
	items := make([]*accessRuntime, 0, len(accessRuntimes.items))
	for _, item := range accessRuntimes.items { items = append(items, item) }
	accessRuntimes.mu.Unlock()

	dbMutex.Lock()
	defer dbMutex.Unlock()
	if db == nil { return errors.New("database is unavailable for traffic checkpoint") }
	path := trafficCheckpointWALPath()
	if trafficWALState != nil && trafficWALState.Sequence <= trafficWALPersistedSequence {
		if err := removeTrafficCheckpointWALFile(path); err != nil {
			markTrafficCheckpointDirty()
			trafficWALUnavailable.Store(true)
			return err
		}
		trafficWALState = nil
		trafficWALUnavailable.Store(false)
	}

	drainedItems := make([]*accessRuntime, 0, len(items))
	drainedDown := make([]int64, 0, len(items))
	drainedUp := make([]int64, 0, len(items))
	newRecords := make([]trafficCheckpointWALRecord, 0, len(items))
	day := trafficDayKey(time.Now())
	for _, item := range items {
		if item == nil { continue }
		down := item.pendingDown.Load()
		up := item.pendingUp.Load()
		if down == 0 && up == 0 { continue }
		drainedItems = append(drainedItems, item)
		drainedDown = append(drainedDown, down)
		drainedUp = append(drainedUp, up)
		sessionID := item.identity.trafficSessionID
		if item.identity.isMain { sessionID = "admin" }
		if sessionID != "admin" && !validTrafficSessionID(sessionID) {
			markTrafficCheckpointDirty()
			trafficWALUnavailable.Store(true)
			return errors.New("cannot checkpoint traffic without a valid stable session ID")
		}
		if down < 0 || up < 0 {
			markTrafficCheckpointDirty()
			trafficWALUnavailable.Store(true)
			return errors.New("negative pending traffic counter")
		}
		newRecords = append(newRecords, trafficCheckpointWALRecord{
			SessionID: sessionID, Generation: item.identity.trafficGeneration, Day: day,
			DownBytes: down, UpBytes: up,
		})
	}
	newRecords, err := mergeTrafficWALRecords(newRecords)
	if err != nil {
		markTrafficCheckpointDirty()
		trafficWALUnavailable.Store(true)
		return err
	}

	if len(newRecords) == 0 && trafficWALState == nil {
		if atomic.SwapInt32(&dbTrafficDirty, 0) != 1 {
			trafficWALUnavailable.Store(false)
			return nil
		}
		if err := saveTrafficCheckpoint(); err != nil {
			atomic.StoreInt32(&dbTrafficDirty, 1)
			trafficWALUnavailable.Store(true)
			return err
		}
		trafficWALPersistedSequence = db.TrafficWALSequence
		trafficWALUnavailable.Store(false)
		pruneIdleTrafficRuntimes()
		return nil
	}

	var wal trafficCheckpointWAL
	if trafficWALState != nil {
		if trafficWALState.Sequence != trafficWALPersistedSequence+1 {
			markTrafficCheckpointDirty()
			trafficWALUnavailable.Store(true)
			return errors.New("traffic WAL sequence does not follow the durable database sequence")
		}
		wal = *trafficWALState
		wal.Records = append([]trafficCheckpointWALRecord(nil), trafficWALState.Records...)
		if db.TrafficWALSequence != wal.Sequence {
			markTrafficCheckpointDirty()
			trafficWALUnavailable.Store(true)
			return errors.New("in-memory database traffic WAL sequence mismatch")
		}
	} else {
		if db.TrafficWALSequence != trafficWALPersistedSequence {
			markTrafficCheckpointDirty()
			trafficWALUnavailable.Store(true)
			return errors.New("database traffic WAL sequence is not durable")
		}
		wal = trafficCheckpointWAL{Version: trafficCheckpointWALVersion, Sequence: trafficWALPersistedSequence + 1}
	}

	if len(newRecords) > 0 {
		if err := validateTrafficWALRecordsLocked(newRecords); err != nil {
			markTrafficCheckpointDirty()
			trafficWALUnavailable.Store(true)
			return fmt.Errorf("traffic WAL target validation failed: %w", err)
		}
		combined := append(append([]trafficCheckpointWALRecord(nil), wal.Records...), newRecords...)
		wal.Records, err = mergeTrafficWALRecords(combined)
		if err != nil {
			markTrafficCheckpointDirty()
			trafficWALUnavailable.Store(true)
			return err
		}
		if err := writeTrafficCheckpointWAL(path, &wal); err != nil {
			markTrafficCheckpointDirty()
			trafficWALUnavailable.Store(true)
			return fmt.Errorf("persist traffic WAL before database checkpoint: %w", err)
		}
		if trafficWALAfterDurableHook != nil {
			trafficWALAfterDurableHook()
		}
		// The WAL is now fsynced. Only now subtract the captured deltas, so a
		// process crash between reading counters and durable WAL replacement
		// cannot discard the only copy of those bytes. Concurrent increments
		// remain in the atomics for the next checkpoint.
		for i, item := range drainedItems {
			if drainedDown[i] > 0 { item.pendingDown.Add(-drainedDown[i]) }
			if drainedUp[i] > 0 { item.pendingUp.Add(-drainedUp[i]) }
		}
		trafficWALState = &wal
		trafficWALUnavailable.Store(false)
		applyTrafficWALRecordsLocked(newRecords)
		db.TrafficWALSequence = wal.Sequence
		atomic.StoreInt32(&dbTrafficDirty, 1)
	}

	if atomic.LoadInt32(&dbTrafficDirty) == 1 || trafficWALState != nil {
		if err := saveTrafficCheckpoint(); err != nil {
			atomic.StoreInt32(&dbTrafficDirty, 1)
			// The WAL protects the captured batch, but new packets must stop
			// until the database checkpoint catches up and the next WAL cycle
			// can durably include any already-in-flight counters.
			trafficWALUnavailable.Store(true)
			return fmt.Errorf("save database after durable traffic WAL: %w", err)
		}
		trafficWALPersistedSequence = db.TrafficWALSequence
		trafficWALUnavailable.Store(false)
		atomic.StoreInt32(&dbTrafficDirty, 0)
	}
	if trafficWALState != nil && trafficWALState.Sequence <= trafficWALPersistedSequence {
		if err := removeTrafficCheckpointWALFile(path); err != nil {
			log.Printf("[TRAFFIC] контрольная точка сохранена, WAL ожидает удаления: %v", err)
			trafficWALUnavailable.Store(true)
		} else {
			trafficWALState = nil
		}
	}
	pruneIdleTrafficRuntimes()
	return nil
}

func trafficGenerationHasUndrainedRuntimeLocked(sessionID string, generation uint64) bool {
	accessRuntimes.mu.Lock()
	for _, item := range accessRuntimes.items {
		if item == nil || item.identity.trafficSessionID != sessionID || item.identity.trafficGeneration != generation {
			continue
		}
		if item.activeWorkers > 0 || item.pendingDown.Load() > 0 || item.pendingUp.Load() > 0 {
			accessRuntimes.mu.Unlock()
			return true
		}
	}
	accessRuntimes.mu.Unlock()
	if trafficWALState != nil && trafficWALState.Sequence > trafficWALPersistedSequence {
		for _, record := range trafficWALState.Records {
			if record.SessionID == sessionID && record.Generation == generation { return true }
		}
	}
	return false
}

func trafficGenerationHasUndrainedRuntime(sessionID string, generation uint64) bool {
	dbMutex.Lock()
	defer dbMutex.Unlock()
	return trafficGenerationHasUndrainedRuntimeLocked(sessionID, generation)
}
