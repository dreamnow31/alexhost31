package regionagent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrJournalOperationConflict = errors.New("regional operation ID was reused with different input")
	ErrJournalStaleConfigVersion = errors.New("regional configuration version is stale")
	ErrJournalVersionConflict = errors.New("regional configuration version has different content")
)

// PostgresClientConfigurationJournal durably reserves operation IDs and monotonic
// configuration versions. The database must be dedicated to this region agent
// and migrations/postgres/010_region_agent_operation_journal.sql must be applied.
type PostgresClientConfigurationJournal struct {
	pool *pgxpool.Pool
}

type JournalReservation struct {
	Completed bool
	Result ClientConfigurationOperationResult
}

func OpenPostgresClientConfigurationJournal(ctx context.Context, dsn string) (*PostgresClientConfigurationJournal, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, errors.New("regional operation journal database URL is required")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("configure regional operation journal: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect regional operation journal: %w", err)
	}
	return &PostgresClientConfigurationJournal{pool: pool}, nil
}

func (j *PostgresClientConfigurationJournal) Close() {
	if j != nil && j.pool != nil {
		j.pool.Close()
	}
}

func (j *PostgresClientConfigurationJournal) healthy() bool {
	if j == nil || j.pool == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return j.pool.Ping(ctx) == nil
}

func (j *PostgresClientConfigurationJournal) Capabilities(delegate ClientConfigurationAdapter) []AdapterCapability {
	if !j.healthy() || delegate == nil {
		return []AdapterCapability{}
	}
	return delegate.Capabilities()
}

func canonicalMetadata(raw json.RawMessage) ([]byte, error) {
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	var value map[string]json.RawMessage
	if err := json.Unmarshal(raw, &value); err != nil || value == nil {
		return nil, errors.New("metadata must be a JSON object")
	}
	return json.Marshal(value)
}

func operationFingerprints(operation string, in ClientConfigurationOperation) ([32]byte, [32]byte, error) {
	metadata, err := canonicalMetadata(in.Metadata)
	if err != nil {
		return [32]byte{}, [32]byte{}, err
	}
	request := struct {
		Operation string `json:"operation"`
		ClientConfigurationOperation
		Metadata json.RawMessage `json:"metadata"`
	}{Operation: operation, ClientConfigurationOperation: in, Metadata: metadata}
	requestBytes, err := json.Marshal(request)
	if err != nil {
		return [32]byte{}, [32]byte{}, err
	}
	config := struct {
		ConfigurationID string `json:"configuration_id"`
		AccountID string `json:"account_id"`
		DeviceID string `json:"device_id"`
		RegionID string `json:"region_id"`
		ProtocolMode string `json:"protocol_mode"`
		Metadata json.RawMessage `json:"metadata"`
	}{in.ConfigurationID, in.AccountID, in.DeviceID, in.RegionID, in.ProtocolMode, metadata}
	configBytes, err := json.Marshal(config)
	if err != nil {
		return [32]byte{}, [32]byte{}, err
	}
	return sha256.Sum256(requestBytes), sha256.Sum256(configBytes), nil
}

// Reserve commits the version high-water mark and pending operation in one
// transaction. A pending replay is returned as Completed=false; the underlying
// protocol adapter must independently deduplicate the same operation_id.
func (j *PostgresClientConfigurationJournal) Reserve(ctx context.Context, operation string, in ClientConfigurationOperation) (JournalReservation, error) {
	if j == nil || j.pool == nil {
		return JournalReservation{}, errors.New("regional operation journal is unavailable")
	}
	requestHash, configHash, err := operationFingerprints(operation, in)
	if err != nil {
		return JournalReservation{}, err
	}
	tx, err := j.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return JournalReservation{}, fmt.Errorf("begin regional operation reservation: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var oldRequestHash []byte
	var oldState string
	var oldResult []byte
	err = tx.QueryRow(ctx, `
		SELECT request_fingerprint,state,result
		FROM region_agent_operations WHERE operation_id=$1::uuid FOR UPDATE
	`, in.OperationID).Scan(&oldRequestHash, &oldState, &oldResult)
	if err == nil {
		if !equalFingerprint(oldRequestHash, requestHash[:]) {
			return JournalReservation{}, ErrJournalOperationConflict
		}
		if oldState == "completed" {
			var result ClientConfigurationOperationResult
			if err := json.Unmarshal(oldResult, &result); err != nil {
				return JournalReservation{}, fmt.Errorf("decode stored regional operation result: %w", err)
			}
			if err := tx.Commit(ctx); err != nil {
				return JournalReservation{}, err
			}
			return JournalReservation{Completed: true, Result: result}, nil
		}
		if err := tx.Commit(ctx); err != nil {
			return JournalReservation{}, err
		}
		return JournalReservation{}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return JournalReservation{}, fmt.Errorf("read regional operation journal: %w", err)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO region_agent_config_versions(configuration_id,config_version,config_fingerprint)
		VALUES($1::uuid,$2,$3)
		ON CONFLICT(configuration_id) DO NOTHING
	`, in.ConfigurationID, in.ConfigVersion, configHash[:])
	if err != nil {
		return JournalReservation{}, fmt.Errorf("initialize regional configuration version: %w", err)
	}
	var currentVersion int64
	var currentFingerprint []byte
	if err := tx.QueryRow(ctx, `
		SELECT config_version,config_fingerprint
		FROM region_agent_config_versions WHERE configuration_id=$1::uuid FOR UPDATE
	`, in.ConfigurationID).Scan(&currentVersion, &currentFingerprint); err != nil {
		return JournalReservation{}, fmt.Errorf("lock regional configuration version: %w", err)
	}
	switch {
	case in.ConfigVersion < currentVersion:
		return JournalReservation{}, ErrJournalStaleConfigVersion
	case in.ConfigVersion == currentVersion && !equalFingerprint(currentFingerprint, configHash[:]):
		return JournalReservation{}, ErrJournalVersionConflict
	case in.ConfigVersion > currentVersion:
		if _, err := tx.Exec(ctx, `
			UPDATE region_agent_config_versions
			SET config_version=$2,config_fingerprint=$3,updated_at=now()
			WHERE configuration_id=$1::uuid
		`, in.ConfigurationID, in.ConfigVersion, configHash[:]); err != nil {
			return JournalReservation{}, fmt.Errorf("advance regional configuration version: %w", err)
		}
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO region_agent_operations
			(operation_id,configuration_id,operation,config_version,request_fingerprint,state)
		VALUES($1::uuid,$2::uuid,$3,$4,$5,'pending')
	`, in.OperationID, in.ConfigurationID, operation, in.ConfigVersion, requestHash[:])
	if err != nil {
		// A concurrent request may have won the operation_id uniqueness race.
		if strings.Contains(strings.ToLower(err.Error()), "duplicate key") {
			return JournalReservation{}, ErrJournalOperationConflict
		}
		return JournalReservation{}, fmt.Errorf("persist regional operation reservation: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return JournalReservation{}, fmt.Errorf("commit regional operation reservation: %w", err)
	}
	return JournalReservation{}, nil
}

func (j *PostgresClientConfigurationJournal) Complete(ctx context.Context, operationID string, result ClientConfigurationOperationResult) error {
	if j == nil || j.pool == nil {
		return errors.New("regional operation journal is unavailable")
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return err
	}
	tag, err := j.pool.Exec(ctx, `
		UPDATE region_agent_operations
		SET state='completed',result=$2::jsonb,updated_at=now()
		WHERE operation_id=$1::uuid AND state='pending'
	`, operationID, encoded)
	if err != nil {
		return fmt.Errorf("complete regional operation journal: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return errors.New("regional operation journal completion lost its pending record")
	}
	return nil
}

func equalFingerprint(a, b []byte) bool {
	return len(a) == len(b) && hex.EncodeToString(a) == hex.EncodeToString(b)
}

// JournaledClientConfigurationAdapter wraps a verified protocol adapter. The
// protocol adapter still must implement durable operation_id deduplication to
// close the crash window between a remote side effect and journal completion.
type JournaledClientConfigurationAdapter struct {
	Journal *PostgresClientConfigurationJournal
	Delegate ClientConfigurationAdapter
}

func (a *JournaledClientConfigurationAdapter) Capabilities() []AdapterCapability {
	if a == nil || a.Journal == nil || a.Delegate == nil {
		return []AdapterCapability{}
	}
	return a.Journal.Capabilities(a.Delegate)
}

func (a *JournaledClientConfigurationAdapter) Execute(ctx context.Context, operation string, in ClientConfigurationOperation) (ClientConfigurationOperationResult, error) {
	if a == nil || a.Journal == nil || a.Delegate == nil {
		return ClientConfigurationOperationResult{}, errors.New("journaled regional adapter is not configured")
	}
	reservation, err := a.Journal.Reserve(ctx, operation, in)
	if err != nil {
		return ClientConfigurationOperationResult{}, err
	}
	if reservation.Completed {
		return reservation.Result, nil
	}
	result, err := a.Delegate.Execute(ctx, operation, in)
	if err != nil {
		return ClientConfigurationOperationResult{}, err
	}
	if err := a.Journal.Complete(ctx, in.OperationID, result); err != nil {
		return ClientConfigurationOperationResult{}, err
	}
	return result, nil
}
