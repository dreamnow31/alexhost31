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
	RenewClientConfigOperationLease(context.Context, string, string, time.Duration) error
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

	errorCode, executeErr := w.executeWithLeaseHeartbeat(ctx, op, lease)
	if errors.Is(executeErr, ErrOutboxLeaseLost) {
		return true, ErrOutboxLeaseLost
	}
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


// executeWithLeaseHeartbeat keeps the durable lease alive while a regional
// operation is running. If renewal fails, it cancels the remote request so a
// stale worker does not continue after another worker may reclaim the task.
func (w ClientConfigWorker) executeWithLeaseHeartbeat(ctx context.Context, op ClientConfigOperation, lease time.Duration) (string, error) {
	execCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	interval := lease / 3
	if interval < time.Second {
		interval = time.Second
	}
	heartbeatErr := make(chan error, 1)
	heartbeatDone := make(chan struct{})
	go func() {
		defer close(heartbeatDone)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-execCtx.Done():
				return
			case <-ticker.C:
				if err := w.Store.RenewClientConfigOperationLease(execCtx, op.OperationID, w.WorkerID, lease); err != nil {
					heartbeatErr <- err
					cancel()
					return
				}
			}
		}
	}()

	code, executeErr := w.Executor.ExecuteClientConfigOperation(execCtx, op)
	cancel()
	<-heartbeatDone
	select {
	case err := <-heartbeatErr:
		if errors.Is(err, ErrOutboxLeaseLost) {
			return code, ErrOutboxLeaseLost
		}
		return code, err
	default:
		return code, executeErr
	}
}
