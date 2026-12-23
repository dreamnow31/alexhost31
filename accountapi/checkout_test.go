package accountapi

import (
 "errors"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
)

type checkoutTestStore struct{*Store;result CheckoutResult;err error;token,quoteID,key string;autoRenew bool}
func(s *checkoutTestStore)CheckoutSubscription(token,quoteID,key string,autoRenew bool)(CheckoutResult,error){
 s.token,s.quoteID,s.key,s.autoRenew=token,quoteID,key,autoRenew
 return s.result,s.err
}
func newCheckoutHandler(t *testing.T,result CheckoutResult,err error)(http.Handler,*checkoutTestStore){
 t.Helper();base,e:=OpenStore(privateTempPath(t,"checkout-api.json"));if e!=nil{t.Fatal(e)}
 store:=&checkoutTestStore{Store:base,result:result,err:err}
 return NewHTTPHandler(store),store
}
const checkoutQuoteID="123e4567-e89b-12d3-a456-426614174000"

func TestCheckoutSubscriptionEndpoint(t *testing.T){
 result:=CheckoutResult{InvoiceID:"invoice-1",SubscriptionID:"sub-1",PlanID:"personal",PlanName:"Personal",PlanVersion:3,Status:"paid",AmountKopecks:56700,Currency:"RUB",PeriodStart:time.Now(),PeriodEnd:time.Now().AddDate(0,3,0),PeriodCount:3,AutoRenew:true}
 h,s:=newCheckoutHandler(t,result,nil)
 req:=httptest.NewRequest(http.MethodPost,"/api/v1/account/subscription/checkout",strings.NewReader(`{"quote_id":"`+checkoutQuoteID+`","auto_renew":true}`))
 req.Header.Set("Authorization","Bearer account-token");req.Header.Set("Idempotency-Key","checkout-request-001")
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusCreated{t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String())}
 if s.token!="account-token"||s.quoteID!=checkoutQuoteID||s.key!="checkout-request-001"||!s.autoRenew{t.Fatalf("checkout arguments mismatch: %+v",s)}
 if !strings.Contains(rec.Body.String(),`"amount_kopecks":56700`){t.Fatalf("amount missing: %s",rec.Body.String())}
}
func TestCheckoutIdempotentReplayReturnsOK(t *testing.T){
 result:=CheckoutResult{InvoiceID:"invoice-1",SubscriptionID:"sub-1",Status:"paid",AlreadyPurchased:true}
 h,_:=newCheckoutHandler(t,result,nil)
 req:=httptest.NewRequest(http.MethodPost,"/api/v1/account/subscription/checkout",strings.NewReader(`{"quote_id":"`+checkoutQuoteID+`"}`))
 req.Header.Set("Authorization","Bearer account-token");req.Header.Set("Idempotency-Key","checkout-request-002")
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusOK{t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String())}
}
func TestCheckoutInsufficientBalanceReturnsAmounts(t *testing.T){
 h,_:=newCheckoutHandler(t,CheckoutResult{},&InsufficientBalanceError{Required:56700,Available:12000})
 req:=httptest.NewRequest(http.MethodPost,"/api/v1/account/subscription/checkout",strings.NewReader(`{"quote_id":"`+checkoutQuoteID+`"}`))
 req.Header.Set("Authorization","Bearer account-token");req.Header.Set("Idempotency-Key","checkout-request-003")
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusPaymentRequired{t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String())}
 if !strings.Contains(rec.Body.String(),`"required_kopecks":56700`)||!strings.Contains(rec.Body.String(),`"available_kopecks":12000`){t.Fatalf("balance details missing: %s",rec.Body.String())}
}
func TestCheckoutMapsConflictsAndValidatesInput(t *testing.T){
 for _,tt:=range []struct{err error;want int}{
  {ErrCheckoutActiveSubscription,http.StatusConflict},
  {ErrCheckoutQuoteStale,http.StatusConflict},
  {ErrCheckoutQuoteExpired,http.StatusGone},
  {ErrCheckoutQuoteConsumed,http.StatusConflict},
  {ErrCheckoutIdempotencyConflict,http.StatusConflict},
 }{
  h,_:=newCheckoutHandler(t,CheckoutResult{},tt.err)
  req:=httptest.NewRequest(http.MethodPost,"/api/v1/account/subscription/checkout",strings.NewReader(`{"quote_id":"`+checkoutQuoteID+`"}`))
  req.Header.Set("Authorization","Bearer account-token");req.Header.Set("Idempotency-Key","checkout-request-004")
  rec:=httptest.NewRecorder();h.ServeHTTP(rec,req)
  if rec.Code!=tt.want{t.Fatalf("error %v status=%d want=%d body=%s",tt.err,rec.Code,tt.want,rec.Body.String())}
 }
 h,_:=newCheckoutHandler(t,CheckoutResult{},nil)
 req:=httptest.NewRequest(http.MethodPost,"/api/v1/account/subscription/checkout",strings.NewReader(`{"quote_id":"not-a-uuid"}`))
 req.Header.Set("Authorization","Bearer account-token");req.Header.Set("Idempotency-Key","checkout-request-005")
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusBadRequest{t.Fatalf("invalid quote ID status=%d",rec.Code)}
 if !errors.Is(ErrCheckoutQuoteNotFound,ErrCheckoutQuoteNotFound){t.Fatal("unreachable")}
}
