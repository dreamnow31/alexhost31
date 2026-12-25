package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

type ProvisioningOperationState string

const (
	ProvisioningOperationPrepared              ProvisioningOperationState = "prepared"
	ProvisioningOperationCommitting            ProvisioningOperationState = "committing"
	ProvisioningOperationCommitted             ProvisioningOperationState = "committed"
	ProvisioningOperationAborted               ProvisioningOperationState = "aborted"
	ProvisioningOperationCompensationRequired  ProvisioningOperationState = "compensation_required"
)

// ProvisioningOperation stores only durable non-secret identity, reservation
// metadata and phase. Private keys, credentials, bearer tokens and profiles
// must never be placed in this journal. The public key and reserved IP are
// safe to retain here; the private key stays in the protected device database.
type ProvisioningOperation struct {
	OperationID  string                     `json:"operation_id"`
	AccountID    string                     `json:"account_id"`
	DeviceID     string                     `json:"device_id"`
	RequestDigest string                    `json:"request_digest"`
	ReservedIP    string                     `json:"reserved_ip,omitempty"`
	DevicePublicKey string                   `json:"device_public_key,omitempty"`
	State        ProvisioningOperationState  `json:"state"`
	CreatedAt    int64                      `json:"created_at"`
	UpdatedAt    int64                      `json:"updated_at"`
}

type ProvisioningOperationRequest struct {
	OperationID   string
	AccountID     string
	DeviceID      string
	RequestDigest string
	ReservedIP string
	DevicePublicKey string
}

// provisioningJournal is deliberately a small persistence primitive. Its
// caller must hold dbMutex for every method; persist writes the complete
// daemon-owned database using the same atomic, permission-checked path as
// passwords.json.
type provisioningJournal struct {
	database *Database
	persist  func(*Database) error
}

func newProvisioningJournal(database *Database, persist func(*Database) error) (*provisioningJournal, error) {
	if database == nil {
		return nil, errors.New("provisioning journal database is not initialized")
	}
	if persist == nil {
		return nil, errors.New("provisioning journal persistence is not configured")
	}
	return &provisioningJournal{database: database, persist: persist}, nil
}

func (j *provisioningJournal) prepare(request ProvisioningOperationRequest, now time.Time) (ProvisioningOperation, error) {
	if err := validateProvisioningOperationRequest(request); err != nil {
		return ProvisioningOperation{}, err
	}
	// Hex digests are case-insensitive. Normalize before both the existing
	// operation comparison and persistence so retries cannot conflict solely
	// because the caller changed hex letter casing.
	request.RequestDigest = strings.ToLower(request.RequestDigest)
	if now.IsZero() || now.Unix() <= 0 {
		return ProvisioningOperation{}, errors.New("invalid provisioning operation timestamp")
	}
	if j.database.ProvisioningOperations == nil {
		j.database.ProvisioningOperations = make(map[string]ProvisioningOperation)
	}
	if existing, ok := j.database.ProvisioningOperations[request.OperationID]; ok {
		if existing.AccountID != request.AccountID || existing.DeviceID != request.DeviceID || existing.RequestDigest != request.RequestDigest {
			return ProvisioningOperation{}, errors.New("provisioning operation ID conflicts with an existing request")
		}
		return existing, nil
	}

	previous := cloneProvisioningOperations(j.database.ProvisioningOperations)
	operation := ProvisioningOperation{
		OperationID: request.OperationID,
		AccountID: request.AccountID,
		DeviceID: request.DeviceID,
		RequestDigest: strings.ToLower(request.RequestDigest),
		ReservedIP: request.ReservedIP,
		DevicePublicKey: request.DevicePublicKey,
		State: ProvisioningOperationPrepared,
		CreatedAt: now.Unix(),
		UpdatedAt: now.Unix(),
	}
	j.database.ProvisioningOperations[operation.OperationID] = operation
	if err := j.persist(j.database); err != nil {
		j.database.ProvisioningOperations = previous
		return ProvisioningOperation{}, fmt.Errorf("persist prepared provisioning operation: %w", err)
	}
	return operation, nil
}

func (j *provisioningJournal) transition(operationID string, next ProvisioningOperationState, now time.Time) (ProvisioningOperation, error) {
	operationID = strings.TrimSpace(operationID)
	if operationID == "" || len(operationID) > 160 {
		return ProvisioningOperation{}, errors.New("invalid provisioning operation ID")
	}
	if now.IsZero() || now.Unix() <= 0 {
		return ProvisioningOperation{}, errors.New("invalid provisioning operation timestamp")
	}
	current, ok := j.database.ProvisioningOperations[operationID]
	if !ok {
		return ProvisioningOperation{}, errors.New("provisioning operation not found")
	}
	if current.State == next {
		return current, nil
	}
	if !validProvisioningTransition(current.State, next) {
		return ProvisioningOperation{}, fmt.Errorf("invalid provisioning operation transition: %s -> %s", current.State, next)
	}

	previous := current
	current.UpdatedAt = now.Unix()
	current.State = next
	j.database.ProvisioningOperations[operationID] = current
	if err := j.persist(j.database); err != nil {
		// Restore only this journal entry; the caller serializes access with
		// dbMutex, so unrelated database fields are not overwritten.
		j.database.ProvisioningOperations[operationID] = previous
		return ProvisioningOperation{}, fmt.Errorf("persist provisioning operation transition: %w", err)
	}
	return current, nil
}

func (j *provisioningJournal) status(operationID string) (ProvisioningOperation, bool) {
	operation, ok := j.database.ProvisioningOperations[strings.TrimSpace(operationID)]
	return operation, ok
}

func validateProvisioningOperationRequest(request ProvisioningOperationRequest) error {
	if request.OperationID == "" || len(request.OperationID) > 160 || strings.TrimSpace(request.OperationID) != request.OperationID {
		return errors.New("invalid provisioning operation ID")
	}
	if request.AccountID == "" || len(request.AccountID) > 128 || strings.TrimSpace(request.AccountID) != request.AccountID {
		return errors.New("invalid provisioning account ID")
	}
	if request.DeviceID == "" || len(request.DeviceID) > 128 || strings.TrimSpace(request.DeviceID) != request.DeviceID {
		return errors.New("invalid provisioning device ID")
	}
	if len(request.RequestDigest) != 64 {
		return errors.New("invalid provisioning request digest")
	}
	if _, err := hex.DecodeString(request.RequestDigest); err != nil {
		return errors.New("invalid provisioning request digest")
	}
	if (request.ReservedIP == "") != (request.DevicePublicKey == "") {
		return errors.New("incomplete provisioning reservation metadata")
	}
	if request.ReservedIP != "" {
		ip := net.ParseIP(request.ReservedIP).To4()
		if ip == nil || ip[0] != 10 || ip[1] != 66 || ip[2] != 66 || ip[3] < 2 || ip[3] > 250 {
			return errors.New("invalid provisioning reserved IP")
		}
		if len(request.DevicePublicKey) > 64 {
			return errors.New("invalid provisioning device public key")
		}
		if _, err := b64ToHex(request.DevicePublicKey); err != nil {
			return errors.New("invalid provisioning device public key")
		}
	}
	return nil
}

func validProvisioningTransition(current, next ProvisioningOperationState) bool {
	switch current {
	case ProvisioningOperationPrepared:
		return next == ProvisioningOperationCommitting || next == ProvisioningOperationAborted
	case ProvisioningOperationCommitting:
		return next == ProvisioningOperationCommitted || next == ProvisioningOperationCompensationRequired
	case ProvisioningOperationCompensationRequired:
		return next == ProvisioningOperationAborted
	default:
		return false
	}
}

func cloneProvisioningOperations(source map[string]ProvisioningOperation) map[string]ProvisioningOperation {
	if source == nil {
		return nil
	}
	clone := make(map[string]ProvisioningOperation, len(source))
	for key, operation := range source {
		clone[key] = operation
	}
	return clone
}

// The following helpers require dbMutex to be held by the caller.
func newServerProvisioningJournalLocked() (*provisioningJournal, error) {
	if dbFile == "" {
		return nil, errors.New("provisioning journal database path is not configured")
	}
	return newProvisioningJournal(db, func(database *Database) error {
		return persistDatabaseFile(dbFile, database)
	})
}

func prepareProvisioningOperationLocked(request ProvisioningOperationRequest, now time.Time) (ProvisioningOperation, error) {
	journal, err := newServerProvisioningJournalLocked()
	if err != nil {
		return ProvisioningOperation{}, err
	}
	return journal.prepare(request, now)
}

func transitionProvisioningOperationLocked(operationID string, next ProvisioningOperationState, now time.Time) (ProvisioningOperation, error) {
	journal, err := newServerProvisioningJournalLocked()
	if err != nil {
		return ProvisioningOperation{}, err
	}
	return journal.transition(operationID, next, now)
}

func provisioningOperationStatusLocked(operationID string) (ProvisioningOperation, bool) {
	if db == nil || db.ProvisioningOperations == nil {
		return ProvisioningOperation{}, false
	}
	journal, err := newProvisioningJournal(db, func(*Database) error { return nil })
	if err != nil {
		return ProvisioningOperation{}, false
	}
	return journal.status(operationID)
}
