package regionagent

import (
 "context"
 "errors"
 "fmt"
 "os"
 "strings"
 "testing"
 "time"

 "github.com/jackc/pgx/v5/pgxpool"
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

func journalUUID(n int)string{return fmt.Sprintf("123e4567-e89b-12d3-a456-%012x",n)}

func TestPostgresClientConfigurationJournalReplayAndVersionFencing(t *testing.T){
 journal:=openRegionAgentJournalIntegration(t)
 ctx:=context.Background()
 configID:=journalUUID(time.Now().UnixNano()&0xffffff)
 in:=ClientConfigurationOperation{
  OperationID:journalUUID(101),ConfigurationID:configID,
  AccountID:journalUUID(102),DeviceID:journalUUID(103),RegionID:"journal-test",
  ProtocolMode:"srtp-wrap-a",ConfigVersion:1,
 }
 delegate:=&journalTestAdapter{}
 adapter:=&JournaledClientConfigurationAdapter{Journal:journal,Delegate:delegate}
 first,err:=adapter.Execute(ctx,"prepare",in)
 if err!=nil{t.Fatalf("first operation: %v",err)}
 if first.Status!="prepared"||delegate.calls!=1{t.Fatalf("first result=%+v calls=%d",first,delegate.calls)}

 // A completed replay is served from PostgreSQL, not re-executed.
	replayed,err:=adapter.Execute(ctx,"prepare",in)
 if err!=nil{t.Fatalf("completed replay: %v",err)}
 if replayed!=first||delegate.calls!=1{t.Fatalf("replay=%+v first=%+v calls=%d",replayed,first,delegate.calls)}

 // Operation IDs are bound to the exact operation and payload.
 if _,err:=adapter.Execute(ctx,"validate",in);!errors.Is(err,ErrJournalOperationConflict){t.Fatalf("changed operation replay error=%v",err)}

 // A configuration revision cannot be changed in place.
 changed:=in
 changed.OperationID=journalUUID(104)
 changed.DeviceID=journalUUID(105)
 if _,err:=adapter.Execute(ctx,"prepare",changed);!errors.Is(err,ErrJournalVersionConflict){t.Fatalf("same-version content change error=%v",err)}

 // Advancing the revision is allowed; an older revision is rejected afterwards.
 newer:=in
 newer.OperationID=journalUUID(106)
 newer.ConfigVersion=2
 if _,err:=adapter.Execute(ctx,"prepare",newer);err!=nil{t.Fatalf("advance config version: %v",err)}
 older:=in
 older.OperationID=journalUUID(107)
 if _,err:=adapter.Execute(ctx,"prepare",older);!errors.Is(err,ErrJournalStaleConfigVersion){t.Fatalf("stale config version error=%v",err)}
 if delegate.calls!=2{t.Fatalf("rejected journal operations reached delegate; calls=%d",delegate.calls)}

 // Reopen the pool to prove completed results and the high-water mark survive process-like restart.
 dsn:=os.Getenv("ALEXHOST31_TEST_DATABASE_URL")
 reopened,err:=OpenPostgresClientConfigurationJournal(ctx,dsn);if err!=nil{t.Fatal(err)}
 defer reopened.Close()
 afterRestart:=&journalTestAdapter{}
 restartedAdapter:=&JournaledClientConfigurationAdapter{Journal:reopened,Delegate:afterRestart}
 replayed,err=restartedAdapter.Execute(ctx,"prepare",in)
 if !errors.Is(err,ErrJournalOperationConflict){t.Fatalf("old operation after higher version should remain identity-bound, got %v",err)}
 if afterRestart.calls!=0{t.Fatalf("restart replay unexpectedly called delegate %d times",afterRestart.calls)}
 _=strings.TrimSpace
}
