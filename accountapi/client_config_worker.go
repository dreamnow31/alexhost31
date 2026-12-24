package accountapi

import (
	"context"
	"errors"
	"time"
)

// ClientConfigOperationStore is the minimal durable queue contract required by
// the worker. Implementations must enforce lease ownership in every mutation.
type ClientConfigOperationStore interface {
	ClaimClientConfigOperation(context.Context, string, time.Duration) (ClientConfigOperation, error)
	CompleteClientConfigOperation(context.Context, string, string) error
	RetryClientConfigOperation(context.Context, string, string, string, time.Duration) error
	CheckClientConfigOperationEntitlement(context.Context, ClientConfigOperation, string) (bool, error)
}

// ClientConfigOperationExecutor performs one idempotent regional operation.
// It must use OperationID as the remote idempotency key and return only a
// stable machine error code, never remote response bodies or credential data.
type ClientConfigOperationExecutor interface {
	ExecuteClientConfigOperation(context.Context, ClientConfigOperation) (errorCode string, err error)
}

type ClientConfigWorker struct {
	Store ClientConfigOperationStore
	Executor ClientConfigOperationExecutor
	WorkerID string
	Lease time.Duration
	Now func() time.Time
}

var (
	ErrClientConfigWorkerNotConfigured = errors.New("client configuration worker is not configured")
	ErrClientConfigOperationFailed = errors.New("client configuration operation failed")
	ErrClientConfigOperationNotEntitled = errors.New("client configuration operation blocked by device billing")
)

// RunOne claims and processes at most one operation. It returns processed=false
// when the queue is empty. A remote failure is persisted as a bounded retry and
// is not returned with its potentially sensitive remote error text.
func (w ClientConfigWorker) RunOne(ctx context.Context) (processed bool, err error) {
	if w.Store == nil || w.Executor == nil || w.WorkerID == "" {
		return false, ErrClientConfigWorkerNotConfigured
	}
	lease := w.Lease
	if lease == 0 { lease = 45 * time.Second }
	op, err := w.Store.ClaimClientConfigOperation(ctx, w.WorkerID, lease)
	if errors.Is(err, ErrOutboxNotFound) { return false, nil }
	if err != nil { return false, err }

	entitled, entitlementErr := w.Store.CheckClientConfigOperationEntitlement(ctx, op, w.WorkerID)
	if entitlementErr != nil {
		return true, entitlementErr
	}
	if !entitled {
		return true, ErrClientConfigOperationNotEntitled
	}

	errorCode, executeErr := w.Executor.ExecuteClientConfigOperation(ctx, op)
	if executeErr != nil {
		if !outboxErrorCodePattern.MatchString(errorCode) { errorCode = "regional_operation_failed" }
		delay := clientConfigRetryDelay(op.AttemptCount)
		if retryErr := w.Store.RetryClientConfigOperation(ctx, op.OperationID, w.WorkerID, errorCode, delay); retryErr != nil {
			return true, retryErr
		}
		return true, ErrClientConfigOperationFailed
	}
	if err := w.Store.CompleteClientConfigOperation(ctx, op.OperationID, w.WorkerID); err != nil {
		return true, err
	}
	return true, nil
}

func clientConfigRetryDelay(attempt int) time.Duration {
	if attempt < 1 { attempt = 1 }
	delay := 5 * time.Second
	for i := 1; i < attempt && delay < 5*time.Minute; i++ { delay *= 2 }
	if delay > 5*time.Minute { delay = 5*time.Minute }
	return delay
}
