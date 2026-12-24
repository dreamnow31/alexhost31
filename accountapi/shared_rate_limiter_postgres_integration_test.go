package accountapi

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

func TestPostgresSharedRateLimiterAcrossInstances(t *testing.T) {
	first := openRegistrationIntegrationStore(t)
	second, err := OpenPostgresStore(context.Background(), os.Getenv("ALEXHOST31_TEST_DATABASE_URL"))
	if err != nil { t.Fatal(err) }
	t.Cleanup(func(){ _ = second.Close() })
	key := []byte("0123456789abcdef0123456789abcdef")
	a, err := NewSharedRateLimiter(first,key); if err != nil { t.Fatal(err) }
	b, err := NewSharedRateLimiter(second,key); if err != nil { t.Fatal(err) }
	subject := fmt.Sprintf("integration-%d",time.Now().UnixNano())
	t.Cleanup(func(){ h,_:=a.subjectHash("customer-login",subject); _,_ = first.db.Exec("DELETE FROM api_rate_limits WHERE scope=$1 AND subject_hash=$2","customer-login",h) })
	for i:=0;i<RateLimitMaxAttempts;i++ { if err:=a.Fail(context.Background(),"customer-login",subject);err!=nil{t.Fatal(err)} }
	_,blocked,err:=b.Check(context.Background(),"customer-login",subject)
	if err!=nil{t.Fatal(err)}
	if !blocked{t.Fatal("second store did not observe shared cooldown")}
	if err:=b.Success(context.Background(),"customer-login",subject);err!=nil{t.Fatal(err)}
	_,blocked,err=a.Check(context.Background(),"customer-login",subject)
	if err!=nil||blocked{t.Fatalf("successful reset: blocked=%v err=%v",blocked,err)}
}

func TestPostgresSharedRateLimiterConcurrentIncrements(t *testing.T) {
	store:=openRegistrationIntegrationStore(t)
	key:=[]byte("abcdef0123456789abcdef0123456789")
	limiter,err:=NewSharedRateLimiter(store,key);if err!=nil{t.Fatal(err)}
	subject:=fmt.Sprintf("concurrent-%d",time.Now().UnixNano())
	hash,_:=limiter.subjectHash("registration-ip",subject)
	t.Cleanup(func(){_,_ = store.db.Exec("DELETE FROM api_rate_limits WHERE scope=$1 AND subject_hash=$2","registration-ip",hash)})
	const attempts=32
	var wg sync.WaitGroup
	errs:=make(chan error,attempts)
	for i:=0;i<attempts;i++{wg.Add(1);go func(){defer wg.Done();errs<-limiter.Fail(context.Background(),"registration-ip",subject)}()}
	wg.Wait();close(errs)
	for err:=range errs{if err!=nil{t.Fatal(err)}}
	var count int
	if err:=store.db.QueryRow("SELECT attempt_count FROM api_rate_limits WHERE scope=$1 AND subject_hash=$2","registration-ip",hash).Scan(&count);err!=nil{t.Fatal(err)}
	if count!=attempts{t.Fatalf("attempt_count=%d, want %d",count,attempts)}
}
