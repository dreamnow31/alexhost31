package accountapi

import (
 "context"
 "errors"
 "testing"
 "time"
)

type registrationOutboxFake struct {
 item RegistrationEmailDelivery
 claimErr error
 claimed int
 completed int
 retries []struct{code string;delay time.Duration}
 retryErr error
 completeErr error
}
func (f *registrationOutboxFake) ClaimRegistrationEmail(_ context.Context,worker string,lease time.Duration)(RegistrationEmailDelivery,error){
 f.claimed++
 if f.claimErr!=nil{return RegistrationEmailDelivery{},f.claimErr}
 return f.item,nil
}
func (f *registrationOutboxFake) CompleteRegistrationEmail(_ context.Context,id,worker string)error{
 f.completed++;return f.completeErr
}
func (f *registrationOutboxFake) RetryRegistrationEmail(_ context.Context,id,worker,code string,delay time.Duration)error{
 f.retries=append(f.retries,struct{code string;delay time.Duration}{code,delay});return f.retryErr
}

func TestRegistrationEmailWorkerRejectsBadOriginBeforeClaim(t *testing.T){
 store:=&registrationOutboxFake{claimErr:ErrRegistrationEmailOutboxEmpty}
 cipher,err:=NewRegistrationDeliveryCipher("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=");if err!=nil{t.Fatal(err)}
 worker:=RegistrationEmailWorker{Store:store,Cipher:cipher,WorkerID:"worker-1",PublicHTTPSOrigin:"http://accounts.example.test"}
 if _,err:=worker.RunOne(context.Background());err==nil{t.Fatal("expected invalid origin error")}
 if store.claimed!=0{t.Fatal("worker claimed an email before validating its public origin")}
}

func TestRegistrationEmailWorkerRetriesUnsupportedKeyVersion(t *testing.T){
 store:=&registrationOutboxFake{item:RegistrationEmailDelivery{RegistrationID:"registration-1",Recipient:"user@example.test",KeyVersion:2,AttemptCount:1}}
 cipher,err:=NewRegistrationDeliveryCipher("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=");if err!=nil{t.Fatal(err)}
 worker:=RegistrationEmailWorker{Store:store,Cipher:cipher,WorkerID:"worker-1",PublicHTTPSOrigin:"https://accounts.example.test"}
 worked,err:=worker.RunOne(context.Background())
 if !worked||err==nil{t.Fatalf("worked=%v err=%v; expected retry and unsupported-version error",worked,err)}
 if len(store.retries)!=1||store.retries[0].code!="unsupported_key_version"||store.retries[0].delay!=time.Hour{t.Fatalf("unexpected retries: %+v",store.retries)}
}

func TestRegistrationEmailWorkerRetriesSMTPConnectionFailure(t *testing.T){
 cipher,err:=NewRegistrationDeliveryCipher("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=");if err!=nil{t.Fatal(err)}
 ciphertext,err:=cipher.Seal("registration-1","user@example.test","single-use-token");if err!=nil{t.Fatal(err)}
 store:=&registrationOutboxFake{item:RegistrationEmailDelivery{RegistrationID:"registration-1",Recipient:"user@example.test",Ciphertext:ciphertext,KeyVersion:1,AttemptCount:1}}
 worker:=RegistrationEmailWorker{
  Store:store,Cipher:cipher,WorkerID:"worker-1",PublicHTTPSOrigin:"https://accounts.example.test",
  SMTP:SMTPConfig{Host:"127.0.0.1",Port:1,Username:"mailer",Password:"not-a-real-secret",From:"no-reply@example.test"},
 }
 worked,err:=worker.RunOne(context.Background())
 if !worked||err==nil{t.Fatalf("worked=%v err=%v; expected SMTP failure",worked,err)}
 if len(store.retries)!=1||store.retries[0].code!="smtp_delivery_failed"||store.retries[0].delay!=15*time.Second{t.Fatalf("unexpected retry state: %+v",store.retries)}
 if store.completed!=0{t.Fatal("worker completed an email that SMTP did not accept")}
}

func TestRegistrationEmailWorkerPropagatesRetryPersistenceFailure(t *testing.T){
 store:=&registrationOutboxFake{
  item:RegistrationEmailDelivery{RegistrationID:"registration-1",Recipient:"user@example.test",KeyVersion:7,AttemptCount:1},
  retryErr:errors.New("database unavailable"),
 }
 cipher,err:=NewRegistrationDeliveryCipher("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=");if err!=nil{t.Fatal(err)}
 worker:=RegistrationEmailWorker{Store:store,Cipher:cipher,WorkerID:"worker-1",PublicHTTPSOrigin:"https://accounts.example.test"}
 worked,err:=worker.RunOne(context.Background())
 if !worked||err==nil||err.Error()!="database unavailable"{t.Fatalf("worked=%v err=%v",worked,err)}
}
