package accountapi

import (
 "context"
 "crypto/sha256"
 "errors"
 "fmt"
 "os"
 "strings"
 "sync"
 "testing"
 "time"
)

func openRegistrationIntegrationStore(t *testing.T)*PostgresStore{
 t.Helper()
 dsn:=os.Getenv("ALEXHOST31_TEST_DATABASE_URL")
 if dsn==""{t.Skip("ALEXHOST31_TEST_DATABASE_URL is not set")}
 store,err:=OpenPostgresStore(context.Background(),dsn);if err!=nil{t.Fatal(err)}
 t.Cleanup(func(){_ = store.Close()})
 return store
}

func uniqueRegistrationIdentity(t *testing.T)(string,string){
 t.Helper()
 id,err:=newUUID();if err!=nil{t.Fatal(err)}
 compact:=strings.ReplaceAll(id,"-","")
 return fmt.Sprintf("%s@example.test",compact), "u"+compact[:20]
}

func TestPostgresRegistrationIntegrationLifecycleAndOutbox(t *testing.T){
 store:=openRegistrationIntegrationStore(t)
 cipher,err:=NewRegistrationDeliveryCipher("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=");if err!=nil{t.Fatal(err)}
 email,username:=uniqueRegistrationIdentity(t)
 t.Cleanup(func(){_,_ = store.db.Exec("DELETE FROM pending_account_registrations WHERE email_normalized=$1",strings.ToLower(email))})
 registrationID,err:=store.CreatePendingRegistrationForDelivery(context.Background(),email,username,"correct-horse-battery-42",cipher)
 if err!=nil{t.Fatal(err)}
 var pendingCount,outboxCount int
 if err:=store.db.QueryRow("SELECT count(*) FROM pending_account_registrations WHERE id=$1::uuid",registrationID).Scan(&pendingCount);err!=nil{t.Fatal(err)}
 if err:=store.db.QueryRow("SELECT count(*) FROM registration_email_outbox WHERE registration_id=$1::uuid AND status='pending' AND octet_length(encrypted_token)>=29",registrationID).Scan(&outboxCount);err!=nil{t.Fatal(err)}
 if pendingCount!=1||outboxCount!=1{t.Fatalf("pending=%d outbox=%d",pendingCount,outboxCount)}
 if _,err:=store.CreatePendingRegistrationForDelivery(context.Background(),email,username,"correct-horse-battery-42",cipher);!errors.Is(err,ErrRegistrationUnavailable){t.Fatalf("duplicate registration error=%v",err)}
 var stillOne int
 if err:=store.db.QueryRow("SELECT count(*) FROM pending_account_registrations WHERE email_normalized=$1",strings.ToLower(email)).Scan(&stillOne);err!=nil{t.Fatal(err)}
 if stillOne!=1{t.Fatalf("duplicate request changed pending row count to %d",stillOne)}
 if _,err:=store.CompletePendingRegistration(context.Background(),"invalid-token");!errors.Is(err,ErrRegistrationUnavailable){t.Fatalf("invalid token error=%v",err)}
}

func TestPostgresRegistrationIntegrationConcurrentRedemption(t *testing.T){
 store:=openRegistrationIntegrationStore(t)
 email,username:=uniqueRegistrationIdentity(t)
 t.Cleanup(func(){_,_ = store.db.Exec("DELETE FROM pending_account_registrations WHERE email_normalized=$1",strings.ToLower(email))})
 _,token,err:=store.createPendingRegistration(context.Background(),email,username,"correct-horse-battery-42",nil)
 if err!=nil{t.Fatal(err)}
 const contenders=8
 start:=make(chan struct{})
 var wg sync.WaitGroup
 var mu sync.Mutex
 successes:=0
 for i:=0;i<contenders;i++{wg.Add(1);go func(){defer wg.Done();<-start;_,e:=store.CompletePendingRegistration(context.Background(),token);if e==nil{mu.Lock();successes++;mu.Unlock()}else if !errors.Is(e,ErrRegistrationUnavailable){t.Errorf("unexpected redemption error: %v",e)}}()}
 close(start);wg.Wait()
 if successes!=1{t.Fatalf("successful redemptions=%d, want exactly one",successes)}
}

func TestPostgresRegistrationIntegrationExpiredTokenRejected(t *testing.T){
 store:=openRegistrationIntegrationStore(t)
 email,username:=uniqueRegistrationIdentity(t)
 t.Cleanup(func(){_,_ = store.db.Exec("DELETE FROM pending_account_registrations WHERE email_normalized=$1",strings.ToLower(email))})
 _,token,err:=store.createPendingRegistration(context.Background(),email,username,"correct-horse-battery-42",nil)
 if err!=nil{t.Fatal(err)}
 hash:=sha256.Sum256([]byte(token))
 result,err:=store.db.Exec("UPDATE pending_account_registrations SET created_at=now()-interval '2 hours', expires_at=now()-interval '1 hour' WHERE verification_token_hash=$1",hash[:])
 if err!=nil{t.Fatal(err)}
 if n,_:=result.RowsAffected();n!=1{t.Fatalf("expired rows updated=%d",n)}
 if _,err:=store.CompletePendingRegistration(context.Background(),token);!errors.Is(err,ErrRegistrationUnavailable){t.Fatalf("expired token error=%v",err)}
 var accounts int
 if err:=store.db.QueryRow("SELECT count(*) FROM accounts WHERE email_normalized=$1",strings.ToLower(email)).Scan(&accounts);err!=nil{t.Fatal(err)}
 if accounts!=0{t.Fatalf("expired registration created %d active accounts",accounts)}
}

func TestPostgresRegistrationIntegrationOutboxLeaseAndCompletion(t *testing.T){
 store:=openRegistrationIntegrationStore(t)
 cipher,err:=NewRegistrationDeliveryCipher("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=");if err!=nil{t.Fatal(err)}
 email,username:=uniqueRegistrationIdentity(t)
 t.Cleanup(func(){_,_ = store.db.Exec("DELETE FROM pending_account_registrations WHERE email_normalized=$1",strings.ToLower(email))})
 registrationID,err:=store.CreatePendingRegistrationForDelivery(context.Background(),email,username,"correct-horse-battery-42",cipher)
 if err!=nil{t.Fatal(err)}
 first,err:=store.ClaimRegistrationEmail(context.Background(),"worker-a",30*time.Second);if err!=nil{t.Fatal(err)}
 if first.RegistrationID!=registrationID{t.Fatalf("claimed registration %s, want %s",first.RegistrationID,registrationID)}
 if _,err:=store.ClaimRegistrationEmail(context.Background(),"worker-b",30*time.Second);!errors.Is(err,ErrRegistrationEmailOutboxEmpty){t.Fatalf("second worker unexpectedly claimed same row: %v",err)}
 if err:=store.CompleteRegistrationEmail(context.Background(),registrationID,"worker-a");err!=nil{t.Fatal(err)}
 var status string
 var ciphertextLength int
 if err:=store.db.QueryRow("SELECT status,octet_length(encrypted_token) FROM registration_email_outbox WHERE registration_id=$1::uuid",registrationID).Scan(&status,&ciphertextLength);err!=nil{t.Fatal(err)}
 if status!="completed"||ciphertextLength!=0{t.Fatalf("status=%s ciphertext length=%d",status,ciphertextLength)}
 if err:=store.CompleteRegistrationEmail(context.Background(),registrationID,"worker-a");!errors.Is(err,ErrRegistrationEmailLeaseLost){t.Fatalf("stale completion error=%v",err)}
}
