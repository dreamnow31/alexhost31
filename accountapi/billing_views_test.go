package accountapi

import (
 "errors"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
)

type billingViewsTestStore struct{
 *Store
 summary BillingSummary
 invoices InvoiceList
 err error
 token string
 limit,offset int
}
func(s *billingViewsTestStore)BillingSummaryForToken(token string)(BillingSummary,error){s.token=token;return s.summary,s.err}
func(s *billingViewsTestStore)InvoicesForToken(token string,limit,offset int)(InvoiceList,error){s.token=token;s.limit=limit;s.offset=offset;return s.invoices,s.err}
func newBillingViewsHandler(t *testing.T)(http.Handler,*billingViewsTestStore){
 t.Helper();base,err:=OpenStore(privateTempPath(t,"billing-views.json"));if err!=nil{t.Fatal(err)}
 store:=&billingViewsTestStore{Store:base,summary:BillingSummary{BalanceKopecks:12345,Currency:"RUB",DeviceCount:2,
  Subscription:&SubscriptionView{ID:"sub-1",PlanID:"personal",PlanName:"Personal",Status:"active",MonthlyPriceKopecks:14900,IncludedDevices:5,MaxDevices:100}},
  invoices:InvoiceList{Invoices:[]InvoiceView{{ID:"invoice-1",AmountKopecks:56700,Currency:"RUB",Status:"paid",CreatedAt:time.Now(),Lines:[]InvoiceLineView{{Type:"plan",Quantity:3,AmountKopecks:44700}}}},Limit:20}}
 return NewHTTPHandler(store),store
}
func TestAccountBillingSummaryEndpoint(t *testing.T){
 h,s:=newBillingViewsHandler(t)
 req:=httptest.NewRequest(http.MethodGet,"/api/v1/account/billing",nil);req.Header.Set("Authorization","Bearer account-token")
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusOK{t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String())}
 if s.token!="account-token"||!strings.Contains(rec.Body.String(),`"balance_kopecks":12345`){t.Fatalf("unexpected billing summary: %s",rec.Body.String())}
}
func TestInvoiceHistoryPaginationAndAuthentication(t *testing.T){
 h,s:=newBillingViewsHandler(t)
 req:=httptest.NewRequest(http.MethodGet,"/api/v1/account/invoices?limit=10&offset=30",nil)
 req.Header.Set("Authorization","Bearer account-token")
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusOK{t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String())}
 if s.limit!=10||s.offset!=30||s.token!="account-token"{t.Fatalf("pagination not passed: %+v",s)}
 req=httptest.NewRequest(http.MethodGet,"/api/v1/account/invoices?limit=100",nil);req.Header.Set("Authorization","Bearer account-token")
 rec=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusBadRequest{t.Fatalf("invalid limit status=%d",rec.Code)}
 req=httptest.NewRequest(http.MethodGet,"/api/v1/account/invoices",nil)
 rec=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusUnauthorized{t.Fatalf("unauthenticated status=%d",rec.Code)}
}
func TestBillingViewsMapExpiredSession(t *testing.T){
 h,s:=newBillingViewsHandler(t);s.err=ErrBillingViewSessionInvalid
 req:=httptest.NewRequest(http.MethodGet,"/api/v1/account/billing",nil);req.Header.Set("Authorization","Bearer expired")
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusUnauthorized{t.Fatalf("status=%d",rec.Code)}
 h,s=newBillingViewsHandler(t);s.err=errors.New("database down")
 req=httptest.NewRequest(http.MethodGet,"/api/v1/account/invoices",nil);req.Header.Set("Authorization","Bearer account-token")
 rec=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusServiceUnavailable{t.Fatalf("storage error status=%d",rec.Code)}
}
