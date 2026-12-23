package accountapi

import (
 "net/url"
 "net/http/httptest"
 "strings"
 "testing"
)

func TestYooMoneySignatureMatchesProviderExample(t *testing.T) {
 v:=url.Values{
  "amount":{"98.00"},"codepro":{"false"},"currency":{"643"},
  "datetime":{"2013-12-26T08:28:34Z"},"label":{"ML23045"},
  "notification_type":{"p2p-incoming"},"operation_id":{"441361714955017004"},
  "sender":{"41000000000"},"sha1_hash":{"ac13833bd6ba9eff1fa9e4bed76f3d6ebb57f6c0"},
  "unaccepted":{"false"},"withdraw_amount":{"100.00"},
 }
 got:=yooMoneySignature(v,"secret123")
 want:="a452af731650e2c5b39abcdc7c28dd27db7b3b654c2230ad2c386e64afb98605"
 if got!=want { t.Fatalf("signature mismatch: got %s",got) }
 v.Set("sign",want)
 if !verifyYooMoneySignature(v,"secret123") { t.Fatal("valid signature rejected") }
 v.Set("amount","99.00")
 if verifyYooMoneySignature(v,"secret123") { t.Fatal("tampered notification accepted") }
}
func TestParseRubKopecks(t *testing.T) {
 cases:=map[string]int64{"1":100,"1.2":120,"1.23":123,"0.01":1,"100.00":10000}
 for input,want:=range cases { got,e:=parseRubKopecks(input); if e!=nil||got!=want { t.Fatalf("%s: got %d err %v want %d",input,got,e,want) } }
 for _,input:=range []string{"","-1","1.234","1.","1,20","1e2","+1"} { if _,e:=parseRubKopecks(input);e==nil { t.Errorf("accepted invalid amount %q",input) } }
}
func TestParseYooMoneyNotificationRejectsProtectedAndDuplicateFields(t *testing.T) {
 v:=url.Values{"notification_type":{"card-incoming"},"operation_id":{"123"},"amount":{"97.00"},"withdraw_amount":{"100.00"},"currency":{"643"},"label":{"AH31abc"},"codepro":{"false"},"unaccepted":{"false"}}
 if _,e:=parseYooMoneyNotification(v);e!=nil { t.Fatalf("valid notification rejected: %v",e) }
 v.Set("unaccepted","true")
 if _,e:=parseYooMoneyNotification(v);e==nil { t.Fatal("unaccepted transfer accepted") }
 v=url.Values{"notification_type":{"card-incoming","p2p-incoming"}}
 if _,e:=parseYooMoneyNotification(v);e==nil||!strings.Contains(e.Error(),"duplicate") { t.Fatal("duplicate field accepted") }
}
func TestYooMoneyHandlerRejectsInvalidSignature(t *testing.T) {
 h:=NewHTTPHandlerWithYooMoney(fakePaymentAccountStore{},YooMoneyConfig{NotificationSecret:"secret"})
 r:=httptest.NewRequest("POST","/api/v1/payments/yoomoney/notify",strings.NewReader("sign=bad"))
 r.Header.Set("Content-Type","application/x-www-form-urlencoded")
 w:=httptest.NewRecorder()
 h.ServeHTTP(w,r)
 if w.Code!=401 { t.Fatalf("got %d, want 401",w.Code) }
}
type fakePaymentAccountStore struct{}
func(fakePaymentAccountStore) Authenticate(string,string)(string,error){return "",nil}
func(fakePaymentAccountStore) SummaryForToken(string)(Summary,error){return Summary{},nil}
func(fakePaymentAccountStore) RevokeToken(string)error{return nil}
