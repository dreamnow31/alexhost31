package accountapi

import (
 "errors"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
)

func TestCalculateQuoteAmounts(t *testing.T){
 plan,devices,total,paid,err:=calculateQuoteAmounts(14900,2000,8,5,3)
 if err!=nil{t.Fatal(err)}
 if plan!=44700||devices!=18000||total!=62700||paid!=3{t.Fatalf("quote totals=%d/%d/%d paid=%d",plan,devices,total,paid)}
 plan,devices,total,paid,err=calculateQuoteAmounts(14900,2000,4,5,1)
 if err!=nil{t.Fatal(err)}
 if plan!=14900||devices!=0||total!=14900||paid!=0{t.Fatalf("included device quote=%d/%d/%d paid=%d",plan,devices,total,paid)}
}
func TestCalculateQuoteRejectsOverflowAndNegativeAmounts(t *testing.T){
 if _,_,_,_,err:=calculateQuoteAmounts(int64(^uint64(0)>>1),1,100,5,12);!errors.Is(err,ErrQuoteAmountOverflow){t.Fatalf("overflow error=%v",err)}
 if _,_,_,_,err:=calculateQuoteAmounts(-1,0,1,1,1);!errors.Is(err,ErrQuoteAmountOverflow){t.Fatalf("negative error=%v",err)}
}
func TestCheckedNonnegativeMul(t *testing.T){
 if got,ok:=checkedNonnegativeMul(7,9);!ok||got!=63{t.Fatalf("got=%d ok=%v",got,ok)}
 if _,ok:=checkedNonnegativeMul(int64(^uint64(0)>>1),2);ok{t.Fatal("overflow accepted")}
 if _,ok:=checkedNonnegativeMul(-1,2);ok{t.Fatal("negative value accepted")}
}

type quoteTestStore struct{*Store;quote BillingQuote;err error;gotToken,gotPlan,key string;period int}
func(s *quoteTestStore)CreateSubscriptionQuote(token,plan string,period int,key string)(BillingQuote,error){
 s.gotToken,s.gotPlan,s.period,s.key=token,plan,period,key
 return s.quote,s.err
}
func newQuoteHandler(t *testing.T,err error)(http.Handler,*quoteTestStore){
 t.Helper();base,e:=OpenStore(privateTempPath(t,"quote-api.json"));if e!=nil{t.Fatal(e)}
 store:=&quoteTestStore{Store:base,quote:BillingQuote{ID:"quote-1",PlanID:"personal",PlanName:"Personal",PlanVersion:2,DeviceCount:8,IncludedDevices:5,PaidDeviceCount:3,PeriodCount:3,Currency:"RUB",PlanSubtotalKopecks:44700,DeviceSubtotalKopecks:18000,TotalKopecks:62700,ExpiresAt:time.Now().UTC().Add(15*time.Minute)},err:err}
 return NewHTTPHandler(store),store
}
func TestCreateSubscriptionQuoteEndpoint(t *testing.T){
 h,s:=newQuoteHandler(t,nil)
 req:=httptest.NewRequest(http.MethodPost,"/api/v1/account/subscription/quote",strings.NewReader(`{"plan_id":"personal","period_count":3}`))
 req.Header.Set("Authorization","Bearer account-token");req.Header.Set("Idempotency-Key","quote-request-001")
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusCreated{t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String())}
 if s.gotToken!="account-token"||s.gotPlan!="personal"||s.period!=3||s.key!="quote-request-001"{t.Fatalf("unexpected store args: %+v",s)}
 if !strings.Contains(rec.Body.String(),`"total_kopecks":62700`){t.Fatalf("quote total missing: %s",rec.Body.String())}
}
func TestCreateSubscriptionQuoteRequiresAuthAndIdempotency(t *testing.T){
 h,_:=newQuoteHandler(t,nil)
 req:=httptest.NewRequest(http.MethodPost,"/api/v1/account/subscription/quote",strings.NewReader(`{"plan_id":"personal","period_count":1}`))
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusUnauthorized{t.Fatalf("unauthenticated status=%d",rec.Code)}
 req=httptest.NewRequest(http.MethodPost,"/api/v1/account/subscription/quote",strings.NewReader(`{"plan_id":"personal","period_count":1}`))
 req.Header.Set("Authorization","Bearer account-token")
 rec=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusBadRequest{t.Fatalf("missing idempotency status=%d",rec.Code)}
}
func TestCreateSubscriptionQuoteMapsIdempotencyConflict(t *testing.T){
 h,_:=newQuoteHandler(t,ErrQuoteIdempotencyConflict)
 req:=httptest.NewRequest(http.MethodPost,"/api/v1/account/subscription/quote",strings.NewReader(`{"plan_id":"personal","period_count":1}`))
 req.Header.Set("Authorization","Bearer account-token");req.Header.Set("Idempotency-Key","quote-request-002")
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusConflict{t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String())}
}
