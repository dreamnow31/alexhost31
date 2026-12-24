package accountapi

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeClientConfigQueue struct {
	op ClientConfigOperation
	claimErr error
	completed bool
	retried bool
	retryCode string
	retryDelay time.Duration
	entitled bool
	entitlementErr error
	entitlementChecked bool
	entitlementOp ClientConfigOperation
	rejected bool
	renewErr error
	renewCount int
	renewCh chan struct{}
}

func (f *fakeClientConfigQueue) CheckClientConfigOperationEntitlement(_ context.Context, op ClientConfigOperation, _ string) (bool,error) {
	f.entitlementChecked=true; f.entitlementOp=op
	if !f.entitled { f.rejected=true }
	return f.entitled,f.entitlementErr
}
func (f *fakeClientConfigQueue) RenewClientConfigOperationLease(_ context.Context, _, _ string, _ time.Duration) error {
	f.renewCount++
	if f.renewCh != nil {
		select { case f.renewCh <- struct{}{}: default: }
	}
	return f.renewErr
}
func (f *fakeClientConfigQueue) ClaimClientConfigOperation(_ context.Context, _ string, _ time.Duration) (ClientConfigOperation,error) {
	return f.op,f.claimErr
}
func (f *fakeClientConfigQueue) CompleteClientConfigOperation(_ context.Context, _, _ string) error {
	f.completed=true
	return nil
}
func (f *fakeClientConfigQueue) RetryClientConfigOperation(_ context.Context, _, _, code string, delay time.Duration) error {
	f.retried=true; f.retryCode=code; f.retryDelay=delay
	return nil
}

type fakeClientConfigExecutor struct { code string; err error; called bool }
func (f *fakeClientConfigExecutor) ExecuteClientConfigOperation(_ context.Context, _ ClientConfigOperation) (string,error) {
	f.called=true
	return f.code,f.err
}

func TestClientConfigWorkerCompletesSuccessfulOperation(t *testing.T) {
	q:=&fakeClientConfigQueue{op:ClientConfigOperation{OperationID:"op-1",RegionID:"eu1",ProtocolMode:"srtp-wrap-a",Type:ClientConfigPrepare,ConfigVersion:1},entitled:true}
	x:=&fakeClientConfigExecutor{}
	w:=ClientConfigWorker{Store:q,Executor:x,WorkerID:"worker-a"}
	processed,err:=w.RunOne(context.Background())
	if err!=nil||!processed||!x.called||!q.completed||q.retried {
		t.Fatalf("unexpected worker result processed=%v err=%v executor=%v queue=%+v",processed,err,x.called,q)
	}
}

func TestClientConfigWorkerSchedulesSanitizedRetry(t *testing.T) {
	q:=&fakeClientConfigQueue{op:ClientConfigOperation{OperationID:"op-2",RegionID:"eu1",ProtocolMode:"srtp-wrap-a",Type:ClientConfigPrepare,ConfigVersion:1,AttemptCount:2},entitled:true}
	x:=&fakeClientConfigExecutor{code:"remote_timeout",err:errors.New("remote response included private credential")}
	w:=ClientConfigWorker{Store:q,Executor:x,WorkerID:"worker-a"}
	processed,err:=w.RunOne(context.Background())
	if !processed||!errors.Is(err,ErrClientConfigOperationFailed)||!q.retried||q.completed {
		t.Fatalf("unexpected retry result processed=%v err=%v queue=%+v",processed,err,q)
	}
	if q.retryCode!="remote_timeout"||q.retryDelay!=10*time.Second {
		t.Fatalf("retry was not bounded/sanitized: code=%q delay=%s",q.retryCode,q.retryDelay)
	}
}

func TestClientConfigWorkerEmptyQueue(t *testing.T) {
	q:=&fakeClientConfigQueue{claimErr:ErrOutboxNotFound}
	x:=&fakeClientConfigExecutor{}
	w:=ClientConfigWorker{Store:q,Executor:x,WorkerID:"worker-a"}
	processed,err:=w.RunOne(context.Background())
	if err!=nil||processed||x.called { t.Fatalf("empty queue should be a no-op: processed=%v err=%v",processed,err) }
}

func TestClientConfigWorkerRequiresDependencies(t *testing.T) {
	w:=ClientConfigWorker{}
	if _,err:=w.RunOne(context.Background());!errors.Is(err,ErrClientConfigWorkerNotConfigured) {
		t.Fatalf("expected configuration error, got %v",err)
	}
}

func TestClientConfigRetryDelayIsCapped(t *testing.T) {
	if got:=clientConfigRetryDelay(1);got!=5*time.Second { t.Fatalf("first retry=%s",got) }
	if got:=clientConfigRetryDelay(3);got!=20*time.Second { t.Fatalf("third retry=%s",got) }
	if got:=clientConfigRetryDelay(20);got!=5*time.Minute { t.Fatalf("retry cap=%s",got) }
}

func TestClientConfigWorkerSanitizesInvalidErrorCode(t *testing.T) {
	q:=&fakeClientConfigQueue{op:ClientConfigOperation{OperationID:"op-3",RegionID:"eu1",ProtocolMode:"srtp-wrap-a",Type:ClientConfigPrepare,ConfigVersion:1,AttemptCount:1},entitled:true}
	x:=&fakeClientConfigExecutor{code:"private credential: abc",err:errors.New("sensitive remote error")}
	w:=ClientConfigWorker{Store:q,Executor:x,WorkerID:"worker-a"}
	processed,err:=w.RunOne(context.Background())
	if !processed||!errors.Is(err,ErrClientConfigOperationFailed)||q.retryCode!="regional_operation_failed" {
		t.Fatalf("unsafe error code was not replaced: processed=%v err=%v code=%q",processed,err,q.retryCode)
	}
}

func TestClientConfigWorkerBlocksUnpaidDeviceBeforeRemoteCall(t *testing.T) {
	q:=&fakeClientConfigQueue{op:ClientConfigOperation{OperationID:"op-unpaid",RegionID:"eu1",ProtocolMode:"srtp-wrap-a",Type:ClientConfigPrepare,ConfigVersion:1}}
	x:=&fakeClientConfigExecutor{}
	w:=ClientConfigWorker{Store:q,Executor:x,WorkerID:"worker-a"}
	processed,err:=w.RunOne(context.Background())
	if !processed || !errors.Is(err,ErrClientConfigOperationNotEntitled) || x.called || !q.entitlementChecked || !q.rejected {
		t.Fatalf("unpaid provisioning was not blocked: processed=%v err=%v executor=%v queue=%+v",processed,err,x.called,q)
	}
	if q.retried || q.completed { t.Fatalf("billing rejection must be terminal, not retried/completed: %+v",q) }
}

func TestClientConfigWorkerAllowsCleanupWithoutDeviceBilling(t *testing.T) {
	q:=&fakeClientConfigQueue{op:ClientConfigOperation{OperationID:"op-revoke",RegionID:"eu1",ProtocolMode:"srtp-wrap-a",Type:ClientConfigRevoke,ConfigVersion:1},entitled:true}
	x:=&fakeClientConfigExecutor{}
	w:=ClientConfigWorker{Store:q,Executor:x,WorkerID:"worker-a"}
	processed,err:=w.RunOne(context.Background())
	if err!=nil || !processed || !x.called || !q.completed {
		t.Fatalf("cleanup operation was blocked: processed=%v err=%v executor=%v queue=%+v",processed,err,x.called,q)
	}
}


type cancelAwareClientConfigExecutor struct {
	called bool
}
func (f *cancelAwareClientConfigExecutor) ExecuteClientConfigOperation(ctx context.Context, _ ClientConfigOperation) (string, error) {
	f.called = true
	<-ctx.Done()
	return "remote_cancelled", ctx.Err()
}

func TestClientConfigWorkerCancelsRemoteCallWhenLeaseIsLost(t *testing.T) {
	q := &fakeClientConfigQueue{
		op: ClientConfigOperation{OperationID:"op-lease-loss",RegionID:"eu1",ProtocolMode:"srtp-wrap-a",Type:ClientConfigPrepare,ConfigVersion:1},
		entitled:true,
		renewErr:ErrOutboxLeaseLost,
	}
	x := &cancelAwareClientConfigExecutor{}
	w := ClientConfigWorker{Store:q,Executor:x,WorkerID:"worker-a",Lease:10*time.Second}
	processed,err := w.RunOne(context.Background())
	if !processed || !errors.Is(err,ErrOutboxLeaseLost) {
		t.Fatalf("lease loss was not surfaced: processed=%v err=%v",processed,err)
	}
	if !x.called || q.renewCount != 1 {
		t.Fatalf("heartbeat did not cancel remote executor: called=%v renewals=%d",x.called,q.renewCount)
	}
	if q.completed || q.retried {
		t.Fatalf("stale worker must not complete or retry reclaimed operation: %+v",q)
	}
}


type heartbeatAwareClientConfigExecutor struct {
	renewed <-chan struct{}
	called bool
}
func (f *heartbeatAwareClientConfigExecutor) ExecuteClientConfigOperation(ctx context.Context, _ ClientConfigOperation) (string,error) {
	f.called = true
	select {
	case <-f.renewed:
		return "", nil
	case <-ctx.Done():
		return "cancelled", ctx.Err()
	}
}

func TestClientConfigWorkerRenewsLeaseDuringRemoteExecution(t *testing.T) {
	renewed := make(chan struct{}, 1)
	q := &fakeClientConfigQueue{
		op: ClientConfigOperation{OperationID:"op-heartbeat",RegionID:"eu1",ProtocolMode:"srtp-wrap-a",Type:ClientConfigPrepare,ConfigVersion:1},
		entitled:true,
		renewCh:renewed,
	}
	x := &heartbeatAwareClientConfigExecutor{renewed:renewed}
	w := ClientConfigWorker{Store:q,Executor:x,WorkerID:"worker-a",Lease:10*time.Second}
	done := make(chan error,1)
	go func() {
		processed,err := w.RunOne(context.Background())
		if !processed && err == nil { done <- errors.New("operation was not processed"); return }
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil { t.Fatalf("worker failed before heartbeat: %v",err) }
	case <-time.After(5*time.Second):
		t.Fatal("worker did not renew lease during remote execution")
	}
	if !x.called || q.renewCount == 0 || !q.completed || q.retried {
		t.Fatalf("heartbeat did not preserve successful operation: called=%v renewals=%d queue=%+v",x.called,q.renewCount,q)
	}
}
