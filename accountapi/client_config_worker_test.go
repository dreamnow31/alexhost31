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
}

func (f *fakeClientConfigQueue) CheckClientConfigOperationEntitlement(_ context.Context, op ClientConfigOperation, _ string) (bool,error) {
	f.entitlementChecked=true; f.entitlementOp=op
	if !f.entitled { f.rejected=true }
	return f.entitled,f.entitlementErr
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
