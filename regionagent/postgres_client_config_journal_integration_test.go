package regionagent

import (
 "context"
 "crypto/rand"
 "errors"
 "fmt"
 "os"
 "sync"
 "sync/atomic"
 "testing"
 "time"
)

type journalTestAdapter struct { calls int }
func(a *journalTestAdapter)Capabilities()[]AdapterCapability{return []AdapterCapability{{Mode:"srtp-wrap-a",AdapterVersion:"test-1",Verified:true}}}
func(a *journalTestAdapter)Execute(_ context.Context,operation string,_ ClientConfigurationOperation)(ClientConfigurationOperationResult,error){
 a.calls++
 return ClientConfigurationOperationResult{Status:operation+"d",AdapterVersion:"test-1"},nil
}

func openRegionAgentJournalIntegration(t *testing.T)*PostgresClientConfigurationJournal{
 t.Helper()
 dsn:=os.Getenv("ALEXHOST31_TEST_DATABASE_URL")
 if dsn==""{t.Skip("ALEXHOST31_TEST_DATABASE_URL is not set")}
 ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel()
 journal,err:=OpenPostgresClientConfigurationJournal(ctx,dsn);if err!=nil{t.Fatal(err)}
 t.Cleanup(journal.Close)
 return journal
}


func journalUniqueUUID(t *testing.T) string {
 t.Helper()
 var raw [16]byte
 if _,err:=rand.Read(raw[:]);err!=nil { t.Fatalf("generate integration UUID: %v",err) }
 raw[6]=(raw[6]&0x0f)|0x40
 raw[8]=(raw[8]&0x3f)|0x80
 return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
  raw[0:4],raw[4:6],raw[6:8],raw[8:10],raw[10:16])
}


func TestPostgresClientConfigurationJournalReplayAndVersionFencing(t *testing.T){
 journal:=openRegionAgentJournalIntegration(t)
 ctx:=context.Background()
 configID:=journalUniqueUUID(t)
 t.Cleanup(func(){_,_=journal.pool.Exec(context.Background(),"DELETE FROM region_agent_operations WHERE configuration_id=$1::uuid",configID);_,_=journal.pool.Exec(context.Background(),"DELETE FROM region_agent_config_versions WHERE configuration_id=$1::uuid",configID)})
 in:=ClientConfigurationOperation{
  OperationID:journalUniqueUUID(t),ConfigurationID:configID,
  AccountID:journalUniqueUUID(t),DeviceID:journalUniqueUUID(t),RegionID:"journal-test",
  ProtocolMode:"srtp-wrap-a",ConfigVersion:1,
 }
 delegate:=&journalTestAdapter{}
 adapter:=&JournaledClientConfigurationAdapter{Journal:journal,Delegate:delegate}
 first,err:=adapter.Execute(ctx,"prepare",in)
 if err!=nil{t.Fatalf("first operation: %v",err)}
 if first.Status!="prepared"||delegate.calls!=1{t.Fatalf("first result=%+v calls=%d",first,delegate.calls)}

 replayed,err:=adapter.Execute(ctx,"prepare",in)
 if err!=nil{t.Fatalf("completed replay: %v",err)}
 if replayed!=first||delegate.calls!=1{t.Fatalf("replay=%+v first=%+v calls=%d",replayed,first,delegate.calls)}

 if _,err:=adapter.Execute(ctx,"validate",in);!errors.Is(err,ErrJournalOperationConflict){t.Fatalf("changed operation replay error=%v",err)}

 changed:=in
 changed.OperationID=journalUniqueUUID(t)
 changed.DeviceID=journalUniqueUUID(t)
 if _,err:=adapter.Execute(ctx,"prepare",changed);!errors.Is(err,ErrJournalVersionConflict){t.Fatalf("same-version content change error=%v",err)}

 newer:=in
 newer.OperationID=journalUniqueUUID(t)
 newer.ConfigVersion=2
 if _,err:=adapter.Execute(ctx,"prepare",newer);err!=nil{t.Fatalf("advance config version: %v",err)}
 older:=in
 older.OperationID=journalUniqueUUID(t)
 if _,err:=adapter.Execute(ctx,"prepare",older);!errors.Is(err,ErrJournalStaleConfigVersion){t.Fatalf("stale config version error=%v",err)}
 if delegate.calls!=2{t.Fatalf("rejected journal operations reached delegate; calls=%d",delegate.calls)}

 // A completed operation remains replayable even after a later version is current.
 dsn:=os.Getenv("ALEXHOST31_TEST_DATABASE_URL")
 reopened,err:=OpenPostgresClientConfigurationJournal(ctx,dsn);if err!=nil{t.Fatal(err)}
 defer reopened.Close()
 afterRestart:=&journalTestAdapter{}
 restartedAdapter:=&JournaledClientConfigurationAdapter{Journal:reopened,Delegate:afterRestart}
 replayed,err=restartedAdapter.Execute(ctx,"prepare",in)
 if err!=nil||replayed!=first{t.Fatalf("completed replay after restart: result=%+v err=%v",replayed,err)}
 if afterRestart.calls!=0{t.Fatalf("restart replay unexpectedly called delegate %d times",afterRestart.calls)}
}


func TestPostgresClientConfigurationJournalPendingReplayFailsClosed(t *testing.T) {
 journal := openRegionAgentJournalIntegration(t)
 ctx := context.Background()
 configID := journalUniqueUUID(t)
 t.Cleanup(func() {
  _, _ = journal.pool.Exec(context.Background(), "DELETE FROM region_agent_operations WHERE configuration_id=$1::uuid", configID)
  _, _ = journal.pool.Exec(context.Background(), "DELETE FROM region_agent_config_versions WHERE configuration_id=$1::uuid", configID)
 })
 in := ClientConfigurationOperation{
  OperationID: journalUniqueUUID(t), ConfigurationID: configID,
  AccountID: journalUniqueUUID(t), DeviceID: journalUniqueUUID(t),
  RegionID: "journal-pending-test", ProtocolMode: "srtp-wrap-a", ConfigVersion: 1,
 }

 // Simulate a process that committed its reservation and stopped before
 // recording completion. A retry must not repeat an unknown external effect.
 reservation, err := journal.Reserve(ctx, "prepare", in)
 if err != nil { t.Fatalf("initial reservation: %v", err) }
 if reservation.Completed || reservation.Pending { t.Fatalf("new reservation has unexpected state: %+v", reservation) }

 // A different operation and newer version must not overtake this unresolved
 // operation on the same configuration.
 newer := in
 newer.OperationID = journalUniqueUUID(t)
 newer.ConfigVersion = 2
 if _, err := journal.Reserve(ctx, "activate", newer); !errors.Is(err, ErrJournalOperationPending) {
  t.Fatalf("new operation while prior operation is pending: %v, want ErrJournalOperationPending", err)
 }

 delegate := &journalTestAdapter{}
 adapter := &JournaledClientConfigurationAdapter{Journal: journal, Delegate: delegate}
 _, err = adapter.Execute(ctx, "prepare", in)
 if !errors.Is(err, ErrJournalOperationPending) {
  t.Fatalf("pending replay error = %v, want ErrJournalOperationPending", err)
 }
 if delegate.calls != 0 {
  t.Fatalf("pending replay invoked delegate %d times", delegate.calls)
 }
}


type concurrentJournalTestAdapter struct { calls atomic.Int32 }

func(a *concurrentJournalTestAdapter)Capabilities()[]AdapterCapability {
 return []AdapterCapability{{Mode:"srtp-wrap-a",AdapterVersion:"test-1",Verified:true}}
}
func(a *concurrentJournalTestAdapter)Execute(_ context.Context,operation string,_ ClientConfigurationOperation)(ClientConfigurationOperationResult,error) {
 a.calls.Add(1)
 // Keep the first execution open briefly so a competing request observes pending.
 time.Sleep(25*time.Millisecond)
 return ClientConfigurationOperationResult{Status:operation+"d",AdapterVersion:"test-1"},nil
}

func TestPostgresClientConfigurationJournalConcurrentSameOperationExecutesDelegateOnce(t *testing.T) {
 journal:=openRegionAgentJournalIntegration(t)
 ctx:=context.Background()
 configID:=journalUniqueUUID(t)
 t.Cleanup(func(){
  _,_=journal.pool.Exec(context.Background(),"DELETE FROM region_agent_operations WHERE configuration_id=$1::uuid",configID)
  _,_=journal.pool.Exec(context.Background(),"DELETE FROM region_agent_config_versions WHERE configuration_id=$1::uuid",configID)
 })
 in:=ClientConfigurationOperation{
  OperationID:journalUniqueUUID(t),ConfigurationID:configID,
  AccountID:journalUniqueUUID(t),DeviceID:journalUniqueUUID(t),
  RegionID:"journal-concurrency-test",ProtocolMode:"srtp-wrap-a",ConfigVersion:1,
 }
 delegate:=&concurrentJournalTestAdapter{}
 adapter:=&JournaledClientConfigurationAdapter{Journal:journal,Delegate:delegate}

 const callers=8
 start:=make(chan struct{})
 var wg sync.WaitGroup
 errs:=make(chan error,callers)
 for i:=0;i<callers;i++ {
  wg.Add(1)
  go func(){
   defer wg.Done()
   <-start
   _,err:=adapter.Execute(ctx,"prepare",in)
   errs<-err
  }()
 }
 close(start)
 wg.Wait()
 close(errs)
 for err:=range errs {
  if err!=nil&&!errors.Is(err,ErrJournalOperationPending) {
   t.Fatalf("concurrent operation returned unexpected error: %v",err)
  }
 }
 if got:=delegate.calls.Load();got!=1 {
  t.Fatalf("concurrent identical operation invoked delegate %d times, want exactly once",got)
 }
}


type incompleteJournalTestAdapter struct { calls atomic.Int32 }

func(a *incompleteJournalTestAdapter)Capabilities()[]AdapterCapability {
 return []AdapterCapability{{Mode:"srtp-wrap-a",AdapterVersion:"test-1",Verified:true}}
}
func(a *incompleteJournalTestAdapter)Execute(context.Context,string,ClientConfigurationOperation)(ClientConfigurationOperationResult,error) {
 a.calls.Add(1)
 return ClientConfigurationOperationResult{Status:"",AdapterVersion:"test-1"},nil
}

func TestPostgresClientConfigurationJournalDoesNotCompleteIncompleteResult(t *testing.T) {
 journal:=openRegionAgentJournalIntegration(t)
 ctx:=context.Background()
 configID:=journalUniqueUUID(t)
 t.Cleanup(func(){
  _,_=journal.pool.Exec(context.Background(),"DELETE FROM region_agent_operations WHERE configuration_id=$1::uuid",configID)
  _,_=journal.pool.Exec(context.Background(),"DELETE FROM region_agent_config_versions WHERE configuration_id=$1::uuid",configID)
 })
 in:=ClientConfigurationOperation{
  OperationID:journalUniqueUUID(t),ConfigurationID:configID,
  AccountID:journalUniqueUUID(t),DeviceID:journalUniqueUUID(t),
  RegionID:"journal-incomplete-result-test",ProtocolMode:"srtp-wrap-a",ConfigVersion:1,
 }
 delegate:=&incompleteJournalTestAdapter{}
 adapter:=&JournaledClientConfigurationAdapter{Journal:journal,Delegate:delegate}
 if _,err:=adapter.Execute(ctx,"prepare",in);err==nil {
  t.Fatal("incomplete delegate result unexpectedly completed the operation")
 }
 if got:=delegate.calls.Load();got!=1 { t.Fatalf("delegate calls=%d, want 1",got) }
 if _,err:=adapter.Execute(ctx,"prepare",in);!errors.Is(err,ErrJournalOperationPending) {
  t.Fatalf("retry error=%v, want ErrJournalOperationPending",err)
 }
 if got:=delegate.calls.Load();got!=1 { t.Fatalf("pending retry re-invoked delegate; calls=%d",got) }
}


type mismatchedVersionJournalTestAdapter struct { calls atomic.Int32 }

func(a *mismatchedVersionJournalTestAdapter)Capabilities()[]AdapterCapability {
 return []AdapterCapability{{Mode:"srtp-wrap-a",AdapterVersion:"verified-1",Verified:true}}
}
func(a *mismatchedVersionJournalTestAdapter)Execute(context.Context,string,ClientConfigurationOperation)(ClientConfigurationOperationResult,error) {
 a.calls.Add(1)
 return ClientConfigurationOperationResult{Status:"prepared",AdapterVersion:"unverified-2"},nil
}

func TestPostgresClientConfigurationJournalDoesNotCacheUnverifiedAdapterVersion(t *testing.T) {
 journal:=openRegionAgentJournalIntegration(t)
 ctx:=context.Background()
 configID:=journalUniqueUUID(t)
 t.Cleanup(func(){
  _,_=journal.pool.Exec(context.Background(),"DELETE FROM region_agent_operations WHERE configuration_id=$1::uuid",configID)
  _,_=journal.pool.Exec(context.Background(),"DELETE FROM region_agent_config_versions WHERE configuration_id=$1::uuid",configID)
 })
 in:=ClientConfigurationOperation{
  OperationID:journalUniqueUUID(t),ConfigurationID:configID,
  AccountID:journalUniqueUUID(t),DeviceID:journalUniqueUUID(t),
  RegionID:"journal-version-mismatch-test",ProtocolMode:"srtp-wrap-a",ConfigVersion:1,
 }
 delegate:=&mismatchedVersionJournalTestAdapter{}
 adapter:=&JournaledClientConfigurationAdapter{Journal:journal,Delegate:delegate}
 if _,err:=adapter.Execute(ctx,"prepare",in);err==nil {
  t.Fatal("mismatched adapter version unexpectedly completed the operation")
 }
 if got:=delegate.calls.Load();got!=1 { t.Fatalf("delegate calls=%d, want 1",got) }
 if _,err:=adapter.Execute(ctx,"prepare",in);!errors.Is(err,ErrJournalOperationPending) {
  t.Fatalf("retry error=%v, want ErrJournalOperationPending",err)
 }
 if got:=delegate.calls.Load();got!=1 { t.Fatalf("pending retry re-invoked delegate; calls=%d",got) }
}

func TestPostgresClientConfigurationJournalExecutionClaimFencesRenewalAndCompletion(t *testing.T) {
 journal:=openRegionAgentJournalIntegration(t)
 ctx:=context.Background()
 configID:=journalUniqueUUID(t)
 t.Cleanup(func(){
  _,_=journal.pool.Exec(context.Background(),"DELETE FROM region_agent_operations WHERE configuration_id=$1::uuid",configID)
  _,_=journal.pool.Exec(context.Background(),"DELETE FROM region_agent_config_versions WHERE configuration_id=$1::uuid",configID)
 })
 in:=ClientConfigurationOperation{OperationID:journalUniqueUUID(t),ConfigurationID:configID,AccountID:journalUniqueUUID(t),DeviceID:journalUniqueUUID(t),RegionID:"journal-claim-test",ProtocolMode:"srtp-wrap-a",ConfigVersion:1}
 claim,err:=journal.Reserve(ctx,"prepare",in)
 if err!=nil{t.Fatalf("reserve execution claim: %v",err)}
 if claim.Pending||claim.Completed||claim.ExecutionToken==""||claim.ExecutionGeneration!=1{t.Fatalf("unexpected execution claim: %+v",claim)}
 duplicate,err:=journal.Reserve(ctx,"prepare",in)
 if err!=nil{t.Fatalf("duplicate reservation: %v",err)}
 if !duplicate.Pending||duplicate.ExecutionToken!=""||duplicate.ExecutionGeneration!=0{t.Fatalf("duplicate received execution authority: %+v",duplicate)}
 wrongToken,err:=newJournalExecutionToken()
 if err!=nil{t.Fatal(err)}
 if err:=journal.RenewExecutionLease(ctx,in.OperationID,wrongToken,claim.ExecutionGeneration,journalExecutionLease);!errors.Is(err,ErrJournalLeaseLost){t.Fatalf("renew with stale token error=%v",err)}
 if err:=journal.RenewExecutionLease(ctx,in.OperationID,claim.ExecutionToken,claim.ExecutionGeneration,journalExecutionLease);err!=nil{t.Fatalf("renew current claim: %v",err)}
 result:=ClientConfigurationOperationResult{Status:"prepared",AdapterVersion:"test-1"}
 if err:=journal.Complete(ctx,in.OperationID,wrongToken,claim.ExecutionGeneration,result);!errors.Is(err,ErrJournalLeaseLost){t.Fatalf("complete with stale token error=%v",err)}
 if err:=journal.Complete(ctx,in.OperationID,claim.ExecutionToken,claim.ExecutionGeneration,result);err!=nil{t.Fatalf("complete current claim: %v",err)}
 replay,err:=journal.Reserve(ctx,"prepare",in)
 if err!=nil||!replay.Completed||replay.Result!=result{t.Fatalf("completed replay=%+v err=%v",replay,err)}

 // A later operation for the same configuration must receive a strictly newer
 // fencing generation, even though its config_version is unchanged.
 next:=in
 next.OperationID=journalUniqueUUID(t)
 second,err:=journal.Reserve(ctx,"validate",next)
 if err!=nil{t.Fatalf("reserve next lifecycle operation: %v",err)}
 if second.ExecutionGeneration!=claim.ExecutionGeneration+1{t.Fatalf("next generation=%d, want %d",second.ExecutionGeneration,claim.ExecutionGeneration+1)}
 if err:=journal.Complete(ctx,next.OperationID,second.ExecutionToken,second.ExecutionGeneration,ClientConfigurationOperationResult{Status:"validated",AdapterVersion:"test-1"});err!=nil{t.Fatalf("complete next lifecycle operation: %v",err)}
}

func TestPostgresClientConfigurationJournalExpiredClaimCannotRenewOrComplete(t *testing.T) {
 journal:=openRegionAgentJournalIntegration(t)
 ctx:=context.Background()
 configID:=journalUniqueUUID(t)
 t.Cleanup(func(){
  _,_=journal.pool.Exec(context.Background(),"DELETE FROM region_agent_operations WHERE configuration_id=$1::uuid",configID)
  _,_=journal.pool.Exec(context.Background(),"DELETE FROM region_agent_config_versions WHERE configuration_id=$1::uuid",configID)
 })
 in:=ClientConfigurationOperation{OperationID:journalUniqueUUID(t),ConfigurationID:configID,AccountID:journalUniqueUUID(t),DeviceID:journalUniqueUUID(t),RegionID:"journal-expired-claim-test",ProtocolMode:"srtp-wrap-a",ConfigVersion:1}
 claim,err:=journal.Reserve(ctx,"prepare",in)
 if err!=nil{t.Fatalf("reserve execution claim: %v",err)}
 if _,err:=journal.pool.Exec(ctx,"UPDATE region_agent_operations SET execution_lease_expires_at=now()-interval '1 second' WHERE operation_id=$1::uuid",in.OperationID);err!=nil{t.Fatal(err)}
 if err:=journal.RenewExecutionLease(ctx,in.OperationID,claim.ExecutionToken,claim.ExecutionGeneration,journalExecutionLease);!errors.Is(err,ErrJournalLeaseLost){t.Fatalf("renew expired claim error=%v",err)}
 result:=ClientConfigurationOperationResult{Status:"prepared",AdapterVersion:"test-1"}
 if err:=journal.Complete(ctx,in.OperationID,claim.ExecutionToken,claim.ExecutionGeneration,result);!errors.Is(err,ErrJournalLeaseLost){t.Fatalf("complete expired claim error=%v",err)}
}


func TestPostgresClientConfigurationJournalClaimsExpiredOperationForReadOnlyReconciliation(t *testing.T) {
 journal:=openRegionAgentJournalIntegration(t)
 ctx:=context.Background()
 configID:=journalUniqueUUID(t)
 t.Cleanup(func(){
  _,_=journal.pool.Exec(context.Background(),"DELETE FROM region_agent_operations WHERE configuration_id=$1::uuid",configID)
  _,_=journal.pool.Exec(context.Background(),"DELETE FROM region_agent_config_versions WHERE configuration_id=$1::uuid",configID)
 })
 in:=ClientConfigurationOperation{OperationID:journalUniqueUUID(t),ConfigurationID:configID,AccountID:journalUniqueUUID(t),DeviceID:journalUniqueUUID(t),RegionID:"journal-reconcile-claim-test",ProtocolMode:"srtp-wrap-a",ConfigVersion:1}
 execution,err:=journal.Reserve(ctx,"prepare",in)
 if err!=nil{t.Fatalf("reserve execution claim: %v",err)}
 if _,err:=journal.ClaimExpiredForReconciliation(ctx,configID,in.OperationID);!errors.Is(err,ErrJournalReconciliationNotEligible){
  t.Fatalf("unexpired execution claim was taken for reconciliation: %v",err)
 }
 if _,err:=journal.pool.Exec(ctx,"UPDATE region_agent_operations SET execution_lease_expires_at=now()-interval '1 second' WHERE operation_id=$1::uuid",in.OperationID);err!=nil{t.Fatal(err)}
 claim,err:=journal.ClaimExpiredForReconciliation(ctx,configID,in.OperationID)
 if err!=nil{t.Fatalf("claim expired operation for reconciliation: %v",err)}
 if claim.OperationID!=in.OperationID||claim.ConfigurationID!=configID||claim.Operation!="prepare"||claim.ConfigVersion!=1||claim.ExecutionToken==""||claim.ExecutionGeneration!=execution.ExecutionGeneration+1||claim.Input.OperationID!=in.OperationID||claim.Input.ConfigurationID!=configID||claim.Input.AccountID!=in.AccountID||claim.Input.DeviceID!=in.DeviceID||claim.Input.RegionID!=in.RegionID||claim.Input.ProtocolMode!=in.ProtocolMode||claim.Input.ConfigVersion!=in.ConfigVersion||string(claim.Input.Metadata)!="{}"{
  t.Fatalf("unexpected reconciliation claim: %+v (execution=%+v)",claim,execution)
 }
 result:=ClientConfigurationOperationResult{Status:"prepared",AdapterVersion:"test-1"}
 if err:=journal.Complete(ctx,in.OperationID,execution.ExecutionToken,execution.ExecutionGeneration,result);!errors.Is(err,ErrJournalLeaseLost){
  t.Fatalf("stale execution claim completed after reconciliation claim: %v",err)
 }
 if err:=journal.RenewReconciliationLease(ctx,in.OperationID,claim.ExecutionToken,claim.ExecutionGeneration,journalExecutionLease);err!=nil{
  t.Fatalf("renew reconciliation lease: %v",err)
 }
 if err:=journal.Complete(ctx,in.OperationID,claim.ExecutionToken,claim.ExecutionGeneration,result);!errors.Is(err,ErrJournalLeaseLost){
  t.Fatalf("execution completion accepted reconciliation claim: %v",err)
 }
 if err:=journal.ResolveReconciliation(ctx,in.OperationID,claim.ExecutionToken,claim.ExecutionGeneration,ReconciliationApplied,result);err!=nil{
  t.Fatalf("complete applied reconciliation: %v",err)
 }
 replay,err:=journal.Reserve(ctx,"prepare",in)
 if err!=nil||!replay.Completed||replay.Result!=result{t.Fatalf("completed reconciliation replay=%+v err=%v",replay,err)}
}

func TestPostgresClientConfigurationJournalDoesNotAdoptLegacyUnclaimedPendingOperation(t *testing.T) {
 journal:=openRegionAgentJournalIntegration(t)
 ctx:=context.Background()
 configID:=journalUniqueUUID(t)
 t.Cleanup(func(){
  _,_=journal.pool.Exec(context.Background(),"DELETE FROM region_agent_operations WHERE configuration_id=$1::uuid",configID)
  _,_=journal.pool.Exec(context.Background(),"DELETE FROM region_agent_config_versions WHERE configuration_id=$1::uuid",configID)
 })
 in:=ClientConfigurationOperation{OperationID:journalUniqueUUID(t),ConfigurationID:configID,AccountID:journalUniqueUUID(t),DeviceID:journalUniqueUUID(t),RegionID:"journal-legacy-pending-test",ProtocolMode:"srtp-wrap-a",ConfigVersion:1}
 if _,err:=journal.Reserve(ctx,"prepare",in);err!=nil{t.Fatalf("reserve operation: %v",err)}
 if _,err:=journal.pool.Exec(ctx,"UPDATE region_agent_operations SET execution_token=NULL,execution_generation=0,execution_lease_expires_at=NULL,execution_purpose=NULL WHERE operation_id=$1::uuid",in.OperationID);err!=nil{t.Fatal(err)}
 if _,err:=journal.ClaimExpiredForReconciliation(ctx,configID,in.OperationID);!errors.Is(err,ErrJournalReconciliationNotEligible){
  t.Fatalf("legacy unclaimed pending operation was adopted automatically: %v",err)
 }
}


func TestPostgresClientConfigurationJournalNonAppliedReconciliationOutcomesStayPending(t *testing.T) {
 journal:=openRegionAgentJournalIntegration(t)
 ctx:=context.Background()
 configID:=journalUniqueUUID(t)
 t.Cleanup(func(){
  _,_=journal.pool.Exec(context.Background(),"DELETE FROM region_agent_operations WHERE configuration_id=$1::uuid",configID)
  _,_=journal.pool.Exec(context.Background(),"DELETE FROM region_agent_config_versions WHERE configuration_id=$1::uuid",configID)
 })
 in:=ClientConfigurationOperation{OperationID:journalUniqueUUID(t),ConfigurationID:configID,AccountID:journalUniqueUUID(t),DeviceID:journalUniqueUUID(t),RegionID:"journal-reconcile-outcomes-test",ProtocolMode:"srtp-wrap-a",ConfigVersion:1}
 execution,err:=journal.Reserve(ctx,"prepare",in)
 if err!=nil{t.Fatalf("reserve execution claim: %v",err)}
 if _,err:=journal.pool.Exec(ctx,"UPDATE region_agent_operations SET execution_lease_expires_at=now()-interval '1 second' WHERE operation_id=$1::uuid",in.OperationID);err!=nil{t.Fatal(err)}
 claim,err:=journal.ClaimExpiredForReconciliation(ctx,configID,in.OperationID)
 if err!=nil{t.Fatalf("claim expired operation: %v",err)}
 result:=ClientConfigurationOperationResult{Status:"prepared",AdapterVersion:"test-1"}
 if err:=journal.ResolveReconciliation(ctx,in.OperationID,claim.ExecutionToken,claim.ExecutionGeneration,ReconciliationNotApplied,result);!errors.Is(err,ErrJournalReconciliationNotApplied){
  t.Fatalf("NotApplied outcome error=%v",err)
 }
 if err:=journal.ResolveReconciliation(ctx,in.OperationID,claim.ExecutionToken,claim.ExecutionGeneration,ReconciliationUnknown,result);!errors.Is(err,ErrJournalReconciliationUnknown){
  t.Fatalf("Unknown outcome error=%v",err)
 }
 if err:=journal.Complete(ctx,in.OperationID,execution.ExecutionToken,execution.ExecutionGeneration,result);!errors.Is(err,ErrJournalLeaseLost){
  t.Fatalf("stale executor completed after reconciliation: %v",err)
 }
 var state string
 if err:=journal.pool.QueryRow(ctx,"SELECT state FROM region_agent_operations WHERE operation_id=$1::uuid",in.OperationID).Scan(&state);err!=nil{t.Fatal(err)}
 if state!="pending"{t.Fatalf("non-applied outcome changed journal state to %q",state)}
 replay,err:=journal.Reserve(ctx,"prepare",in)
 if err!=nil||!replay.Pending{t.Fatalf("non-applied outcome did not remain pending: %+v err=%v",replay,err)}
 if _,err:=journal.ClaimExpiredForReconciliation(ctx,configID,in.OperationID);!errors.Is(err,ErrJournalReconciliationNotEligible){
  t.Fatalf("active reconciliation lease unexpectedly re-claimed: %v",err)
 }
}


func TestPostgresClientConfigurationJournalDoesNotAdoptPendingWithoutReconciliationContext(t *testing.T) {
 journal:=openRegionAgentJournalIntegration(t)
 ctx:=context.Background()
 configID:=journalUniqueUUID(t)
 t.Cleanup(func(){
  _,_=journal.pool.Exec(context.Background(),"DELETE FROM region_agent_operations WHERE configuration_id=$1::uuid",configID)
  _,_=journal.pool.Exec(context.Background(),"DELETE FROM region_agent_config_versions WHERE configuration_id=$1::uuid",configID)
 })
 in:=ClientConfigurationOperation{OperationID:journalUniqueUUID(t),ConfigurationID:configID,AccountID:journalUniqueUUID(t),DeviceID:journalUniqueUUID(t),RegionID:"journal-missing-context-test",ProtocolMode:"srtp-wrap-a",ConfigVersion:1}
 if _,err:=journal.Reserve(ctx,"prepare",in);err!=nil{t.Fatalf("reserve operation: %v",err)}
 // Simulate a pre-migration pending row: the original request descriptor was
 // never persisted, so an authoritative read-only query cannot be constructed.
 if _,err:=journal.pool.Exec(ctx,"UPDATE region_agent_operations SET account_id=NULL,device_id=NULL,region_id=NULL,protocol_mode=NULL,metadata=NULL,execution_lease_expires_at=now()-interval '1 second' WHERE operation_id=$1::uuid",in.OperationID);err!=nil{t.Fatal(err)}
 if _,err:=journal.ClaimExpiredForReconciliation(ctx,configID,in.OperationID);!errors.Is(err,ErrJournalReconciliationNotEligible){
  t.Fatalf("pending operation without persisted request context was adopted: %v",err)
 }
}
