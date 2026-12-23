package accountapi

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

type fakeRegionMoveStore struct {
	move RegionMove
	events *[]string
	failComplete bool
	commitThenFail bool
	expiry time.Time
	perpetual bool
}
func (s *fakeRegionMoveStore) BeginRegionMove(_ context.Context, accountID, target, key string) (RegionMove,error) {
	if s.move.OperationID=="" {
		expiry:=s.expiry
		if expiry.IsZero() && !s.perpetual { expiry=time.Now().Add(24*time.Hour) }
		s.move=RegionMove{OperationID:"op-1",AccountID:accountID,SourceRegionID:"de-old",TargetRegionID:target,IdempotencyKey:key,Status:regionMoveRequested,SourceRemoteRef:accountID,ExpiresAt:expiry,Perpetual:s.perpetual}
	}
	if s.move.AccountID!=accountID||s.move.TargetRegionID!=target||s.move.IdempotencyKey!=key{return RegionMove{},ErrRegionMoveConflict}
	return s.move,nil
}
func (s *fakeRegionMoveStore) SaveRegionMoveProgress(_ context.Context,m RegionMove)error{s.move=m;*s.events=append(*s.events,"save:"+m.Status);return nil}
func (s *fakeRegionMoveStore) CompleteRegionMove(_ context.Context,m RegionMove)error{
	*s.events=append(*s.events,"complete")
	if s.failComplete{return errors.New("db unavailable")}
	m.Status=regionMoveCompleted;s.move=m
	if s.commitThenFail{return errors.New("connection lost after commit")}
	return nil
}
func (s *fakeRegionMoveStore) LatestRegionMove(_ context.Context, accountID string) (RegionMove,error) {
	if s.move.AccountID != accountID { return RegionMove{}, ErrRegionMoveNotFound }
	return s.move,nil
}

type fakeRegionMoveAgent struct {
	region string
	events *[]string
	status RegionalAccountStatus
	provisionErr error
	statusErr error
	actionErr error
}
func (a *fakeRegionMoveAgent) ProvisionAccount(_ context.Context,region,ref string,expiry time.Time)(RegionalAccountStatus,error){
	*a.events=append(*a.events,"provision:"+region)
	if a.provisionErr!=nil{return RegionalAccountStatus{},a.provisionErr}
	if a.status.AccountRef==""{a.status=RegionalAccountStatus{AccountRef:ref,Status:"active",ExpiresAt:expiry}}
	return a.status,nil
}
func (a *fakeRegionMoveAgent) AccountStatus(_ context.Context,region,ref string)(RegionalAccountStatus,error){
	*a.events=append(*a.events,"verify:"+region)
	if a.statusErr!=nil{return RegionalAccountStatus{},a.statusErr}
	if a.status.AccountRef==""{a.status=RegionalAccountStatus{AccountRef:ref,Status:"active",ExpiresAt:time.Now().Add(24*time.Hour)}}
	return a.status,nil
}
func (a *fakeRegionMoveAgent) SetAccountActive(_ context.Context,region,ref string,active bool)error{
	action:="deactivate";if active{action="activate"}
	*a.events=append(*a.events,action+":"+region)
	return a.actionErr
}
type fakeRegionMoveAgents map[string]RegionalAccountAgent
func (a fakeRegionMoveAgents) RegionalAccountAgentForRegion(region string)(RegionalAccountAgent,error){
	agent,ok:=a[region];if !ok{return nil,ErrRegionMoveUnavailable};return agent,nil
}

func TestRegionMoveCoordinatorProvisionsAndVerifiesBeforeDisablingSource(t *testing.T){
	events:=[]string{}
	accountID:="123e4567-e89b-12d3-a456-426614174000"
	store:=&fakeRegionMoveStore{events:&events}
	source:=&fakeRegionMoveAgent{region:"de-old",events:&events}
	target:=&fakeRegionMoveAgent{region:"nl-new",events:&events}
	coordinator:=RegionMoveCoordinator{Store:store,Agents:fakeRegionMoveAgents{"de-old":source,"nl-new":target}}
	got,err:=coordinator.MoveAccount(context.Background(),accountID,"nl-new","idempotency-key-0001")
	if err!=nil{t.Fatalf("MoveAccount() error = %v",err)}
	if got.Status!=regionMoveCompleted{t.Fatalf("status = %q",got.Status)}
	verify:=indexOfEvent(events,"verify:nl-new")
	disable:=indexOfEvent(events,"deactivate:de-old")
	complete:=indexOfEvent(events,"complete")
	if verify<0||disable<0||complete<0||verify>disable||disable>complete{t.Fatalf("unsafe operation order: %v",events)}
}

func TestRegionMoveCoordinatorRollbackRestoresSourceBeforeDisablingTarget(t *testing.T){
	events:=[]string{}
	accountID:="123e4567-e89b-12d3-a456-426614174000"
	store:=&fakeRegionMoveStore{events:&events}
	source:=&fakeRegionMoveAgent{region:"de-old",events:&events}
	target:=&fakeRegionMoveAgent{region:"nl-new",events:&events,statusErr:errors.New("temporary outage")}
	coordinator:=RegionMoveCoordinator{Store:store,Agents:fakeRegionMoveAgents{"de-old":source,"nl-new":target}}
	got,err:=coordinator.MoveAccount(context.Background(),accountID,"nl-new","idempotency-key-0002")
	if err==nil{t.Fatal("expected verification failure")}
	if got.Status!=regionMoveRolledBack{t.Fatalf("status = %q, want rolled_back",got.Status)}
	restore:=indexOfEvent(events,"activate:de-old")
	deactivate:=indexOfEvent(events,"deactivate:nl-new")
	if restore<0||deactivate<0||restore>deactivate{t.Fatalf("source was not restored before target deactivation: %v",events)}
}

func TestRegionMoveCoordinatorKeepsDestinationWhenSourceRestoreFails(t *testing.T){
	events:=[]string{}
	accountID:="123e4567-e89b-12d3-a456-426614174000"
	store:=&fakeRegionMoveStore{events:&events}
	source:=&fakeRegionMoveAgent{region:"de-old",events:&events,actionErr:errors.New("source unreachable")}
	target:=&fakeRegionMoveAgent{region:"nl-new",events:&events,statusErr:errors.New("verification failed")}
	coordinator:=RegionMoveCoordinator{Store:store,Agents:fakeRegionMoveAgents{"de-old":source,"nl-new":target}}
	got,err:=coordinator.MoveAccount(context.Background(),accountID,"nl-new","idempotency-key-0003")
	if err==nil{t.Fatal("expected rollback pending")}
	if got.Status!=regionMoveRollingBack||got.FailureCode!="source_restore_pending"{t.Fatalf("unexpected rollback state: %+v",got)}
	if indexOfEvent(events,"deactivate:nl-new")>=0{t.Fatalf("destination was disabled while source restoration failed: %v",events)}
}

func TestRegionMoveCoordinatorRejectsInvalidRequest(t *testing.T){
	coordinator:=RegionMoveCoordinator{Store:&fakeRegionMoveStore{},Agents:fakeRegionMoveAgents{}}
	if _,err:=coordinator.MoveAccount(context.Background(),"not-a-uuid","nl-new","idempotency-key-0004");err==nil{t.Fatal("invalid account id accepted")}
}

func indexOfEvent(events []string,want string)int{for i,event:=range events{if event==want{return i}};return -1}

func TestRegionMoveStatusConstantsAreStable(t *testing.T){
	got:=[]string{regionMoveRequested,regionMoveProvisioning,regionMoveVerifying,regionMoveCommitting,regionMoveCompleted,regionMoveRollingBack,regionMoveRolledBack,regionMoveFailed}
	want:=[]string{"requested","provisioning","verifying","committing","completed","rolling_back","rolled_back","failed"}
	if !reflect.DeepEqual(got,want){t.Fatalf("move statuses changed: %v",got)}
}

type lockedFakeRegionMoveStore struct {
	*fakeRegionMoveStore
	acquired bool
	released bool
}
func (s *lockedFakeRegionMoveStore) AcquireRegionMoveLock(ctx context.Context,_ string)(context.Context,func(),bool,error) {
	if !s.acquired { return nil,nil,false,nil }
	return ctx,func(){s.released=true},true,nil
}

func TestRegionMoveCoordinatorHonorsCrossWorkerLock(t *testing.T) {
	events:=[]string{}
	store:=&lockedFakeRegionMoveStore{fakeRegionMoveStore:&fakeRegionMoveStore{events:&events},acquired:false}
	coordinator:=RegionMoveCoordinator{Store:store,Agents:fakeRegionMoveAgents{}}
	_,err:=coordinator.MoveAccount(context.Background(),"123e4567-e89b-12d3-a456-426614174000","nl-new","idempotency-key-0010")
	if !errors.Is(err,ErrRegionMoveConflict) { t.Fatalf("error=%v, want conflict",err) }
	if len(events)!=0 { t.Fatalf("operation started without lock: %v",events) }
}

func TestRegionMoveCoordinatorReleasesCrossWorkerLock(t *testing.T) {
	events:=[]string{}
	store:=&lockedFakeRegionMoveStore{fakeRegionMoveStore:&fakeRegionMoveStore{events:&events},acquired:true}
	source:=&fakeRegionMoveAgent{region:"de-old",events:&events}
	target:=&fakeRegionMoveAgent{region:"nl-new",events:&events}
	coordinator:=RegionMoveCoordinator{Store:store,Agents:fakeRegionMoveAgents{"de-old":source,"nl-new":target}}
	_,err:=coordinator.MoveAccount(context.Background(),"123e4567-e89b-12d3-a456-426614174000","nl-new","idempotency-key-0011")
	if err!=nil { t.Fatalf("MoveAccount() error=%v",err) }
	if !store.released { t.Fatal("cross-worker lock was not released") }
}

func TestRegionMoveCoordinatorDoesNotRollbackAfterAmbiguousSuccessfulCommit(t *testing.T) {
	events:=[]string{}
	store:=&fakeRegionMoveStore{events:&events,commitThenFail:true}
	source:=&fakeRegionMoveAgent{region:"de-old",events:&events}
	target:=&fakeRegionMoveAgent{region:"nl-new",events:&events}
	coordinator:=RegionMoveCoordinator{Store:store,Agents:fakeRegionMoveAgents{"de-old":source,"nl-new":target}}
	got,err:=coordinator.MoveAccount(context.Background(),"123e4567-e89b-12d3-a456-426614174000","nl-new","idempotency-key-0012")
	if err!=nil { t.Fatalf("ambiguous committed move should be recognized: %v",err) }
	if got.Status!=regionMoveCompleted { t.Fatalf("status=%s, want completed",got.Status) }
	if indexOfEvent(events,"activate:de-old")>=0 || indexOfEvent(events,"deactivate:nl-new")>=0 {
		t.Fatalf("completed relocation was incorrectly rolled back: %v",events)
	}
}

func TestRegionMoveCoordinatorSupportsPerpetualSubscription(t *testing.T) {
	events:=[]string{}
	accountID:="123e4567-e89b-12d3-a456-426614174000"
	store:=&fakeRegionMoveStore{events:&events,perpetual:true}
	source:=&fakeRegionMoveAgent{region:"de-old",events:&events}
	target:=&fakeRegionMoveAgent{region:"nl-new",events:&events}
	coordinator:=RegionMoveCoordinator{Store:store,Agents:fakeRegionMoveAgents{"de-old":source,"nl-new":target}}
	got,err:=coordinator.MoveAccount(context.Background(),accountID,"nl-new","idempotency-key-0013")
	if err!=nil { t.Fatalf("perpetual subscription move failed: %v",err) }
	if got.Status!=regionMoveCompleted { t.Fatalf("status=%s, want completed",got.Status) }
	if !target.status.ExpiresAt.IsZero() { t.Fatalf("target should remain perpetual, got expiry %v",target.status.ExpiresAt) }
	if indexOfEvent(events,"verify:nl-new")<0 || indexOfEvent(events,"deactivate:de-old")<0 { t.Fatalf("missing migration events: %v",events) }
}

func TestRegionalExpirySatisfiesRequiresMatchingPerpetualState(t *testing.T) {
	if !regionalExpirySatisfies(time.Time{},time.Time{}) { t.Fatal("perpetual should satisfy perpetual") }
	if regionalExpirySatisfies(time.Now().Add(24*time.Hour),time.Time{}) { t.Fatal("finite expiry must not satisfy perpetual request") }
	if regionalExpirySatisfies(time.Time{},time.Now().Add(time.Hour)) { t.Fatal("perpetual response must not satisfy finite request") }
	if !regionalExpirySatisfies(time.Now().Add(2*time.Hour),time.Now().Add(time.Hour)) { t.Fatal("later finite expiry should satisfy request") }
	requested:=time.Now()
	actualAtAgentPrecision:=time.Unix(requested.Unix(),0).UTC()
	if !regionalExpirySatisfies(actualAtAgentPrecision,requested) { t.Fatal("agent second precision should satisfy the same requested Unix expiry") }
}
