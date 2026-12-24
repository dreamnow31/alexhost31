package wdttimport

import (
 "context"
 "math"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
)

func testPolicy()ImportPolicy{return ImportPolicy{Now:time.Unix(1_900_000_000,0),SourceNamespace:"wdtt-prod-eu",FingerprintKey:[]byte(strings.Repeat("k",32))}}
func TestBuildPreviewMapsWithoutLegacyCredential(t *testing.T) {
 active:=true
 p,err:=BuildPreview([]User{{PasswordKey:"legacy-secret",Comment:" Imported ",DeviceIDs:[]string{"d1","d1","d2"},DevicesBound:2,MaxDevices:8,Active:&active,ExpiresAt:2_000_000_000,TotalGB:10,DownBytes:1_000_000_000,UpBytes:2_000_000_000,MaxDownMbps:15,MaxUpMbps:5}},testPolicy())
 if err!=nil{t.Fatal(err)}
 if p.Total!=1||p.Importable!=1{t.Fatalf("counts: %+v",p)}
 u:=p.Users[0]
 if u.Username=="legacy-secret"||strings.Contains(u.SourceKey,"legacy-secret")||!u.RequiresPasswordReset||u.TargetDeviceLimit!=8||u.BoundDevices!=2{t.Fatalf("mapping: %+v",u)}
 if u.QuotaBytes!=10_000_000_000||u.TrafficUsedBytes!=3_000_000_000||!u.TrafficUsedKnown{t.Fatalf("traffic: %+v",u)}
 raw,_:=json.Marshal(p);if strings.Contains(string(raw),"legacy-secret"){t.Fatal("legacy credential leaked")}
}
func TestBuildPreviewDuplicatesAndHumanExpiry(t *testing.T) {
 active:=true;u:=User{PasswordKey:"same-id",MaxDevices:2,Active:&active,ExpiresLabel:"31.12.2027"}
 p,err:=BuildPreview([]User{u,u},testPolicy());if err!=nil{t.Fatal(err)}
 if p.Duplicates!=1||p.Importable!=0||!p.Users[0].ExpiryNeedsReview||p.Users[0].Importable||p.Users[1].Importable{t.Fatalf("preview: %+v",p)}
}
func TestBuildPreviewRequiresFingerprintSecretAndNamespace(t *testing.T) {
 if _,err:=BuildPreview(nil,ImportPolicy{});err==nil{t.Fatal("missing fingerprint secret accepted")}
 p:=testPolicy();p.SourceNamespace=""
 if _,err:=BuildPreview(nil,p);err==nil{t.Fatal("missing namespace accepted")}
}
func TestBuildPreviewRejectsInvalidSourceRecord(t *testing.T) {
 active:=true;p,err:=BuildPreview([]User{{PasswordKey:"x",MaxDevices:21,Active:&active}},testPolicy());if err!=nil{t.Fatal(err)}
 if p.Invalid!=1||p.Importable!=0{t.Fatalf("preview: %+v",p)}
}
func TestBuildPreviewFailsClosedWhenActiveStatusMissing(t *testing.T) {
 p,err:=BuildPreview([]User{{PasswordKey:"x",MaxDevices:1}},testPolicy());if err!=nil{t.Fatal(err)}
 if p.Importable!=0||p.Users[0].Active||p.Users[0].ActiveKnown{t.Fatalf("preview: %+v",p)}
}
func TestClientFetchUsersUsesSessionCookie(t *testing.T) {
 var login,cookie bool
 srv:=httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("Content-Type","application/json")
  switch r.URL.Path {
  case "/wdtt/login":
   if r.Method!=http.MethodPost{t.Fatalf("method %s",r.Method)}
   if err:=r.ParseForm();err!=nil{t.Fatal(err)}
   if r.Form.Get("username")!="admin"||r.Form.Get("password")!="secret"{t.Fatal("bad login form")}
   login=true;http.SetCookie(w,&http.Cookie{Name:"wdtt-panel",Value:"session",Path:"/wdtt",Secure:true,HttpOnly:true})
   _,_=w.Write([]byte(`{"success":true,"obj":{}}`))
  case "/wdtt/panel/api/users":
   c,e:=r.Cookie("wdtt-panel");cookie=e==nil&&c.Value=="session"
   _,_=w.Write([]byte(`{"success":true,"obj":{"users":[{"password":"***","password_key":"legacy-key","comment":"A","max_devices":2,"active":true}]}}`))
  default:t.Fatalf("path %s",r.URL.Path)
  }
 }))
 defer srv.Close()
 c,err:=NewClient(srv.URL+"/wdtt","admin","secret",srv.Client());if err!=nil{t.Fatal(err)}
 users,err:=c.FetchUsers(context.Background());if err!=nil{t.Fatal(err)}
 if !login||!cookie||len(users)!=1||users[0].Comment!="A"{t.Fatalf("users: %+v",users)}
}
func TestClientRejectsUnsafeURLs(t *testing.T) {
 for _,v:=range []string{"http://example.test","https://user:pass@example.test","https://example.test/p?token=x","https://example.test/#x"}{if _,e:=NewClient(v,"u","p",nil);e==nil{t.Fatalf("accepted %s",v)}}
}
func TestClientRejectsCrossOriginRedirect(t *testing.T) {
 target:=httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){_,_=w.Write([]byte(`{"success":true,"obj":{}}`))}));defer target.Close()
 source:=httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){http.Redirect(w,r,target.URL+"/login",http.StatusFound)}));defer source.Close()
 hc:=source.Client();hc.CheckRedirect=func(*http.Request,[]*http.Request)error{return nil}
 c,err:=NewClient(source.URL,"u","p",hc);if err!=nil{t.Fatal(err)}
 if _,err=c.FetchUsers(context.Background());err==nil{t.Fatal("cross-origin redirect accepted")}
}

func TestBuildPreviewEstimatesExtraDevicePricing(t *testing.T) {
 active:=true
 ids:=[]string{"d1","d2","d3","d4","d5","d6","d7","d8"}
 p,err:=BuildPreview([]User{{PasswordKey:"eight-devices",DeviceIDs:ids,MaxDevices:10,Active:&active}},testPolicy())
 if err!=nil{t.Fatal(err)}
 u:=p.Users[0]
 if u.BillableDevices!=3||u.ExtraDeviceMonthlyKopecks!=6000{t.Fatalf("unexpected additional-device estimate: %+v",u)}
}

func TestBuildPreviewSkipsWDTTMainAccount(t *testing.T) {
 active:=true
 p,err:=BuildPreview([]User{{Password:"masked",PasswordKey:"actual-main-secret",IsMain:true,MaxDevices:0,Active:&active}},testPolicy())
 if err!=nil{t.Fatal(err)}
 if p.Total!=1||p.SkippedMain!=1||p.Importable!=0||p.Invalid!=0{t.Fatalf("main row was not skipped: %+v",p)}
}
func TestBuildPreviewNeverUsesMaskedPasswordField(t *testing.T) {
 active:=true
 p,err:=BuildPreview([]User{{Password:"masked-value",MaxDevices:1,Active:&active}},testPolicy())
 if err!=nil{t.Fatal(err)}
 if p.Invalid!=1||p.Importable!=0{t.Fatalf("record without password_key should be rejected: %+v",p)}
}

func TestBuildPreviewRejectsInvalidTrafficAndSpeedCounters(t *testing.T) {
 active:=true
 cases:=[]User{
  {PasswordKey:"negative-traffic",MaxDevices:1,Active:&active,TrafficUsed:-1},
  {PasswordKey:"nan-speed",MaxDevices:1,Active:&active,MaxDownMbps:math.NaN()},
  {PasswordKey:"infinite-speed",MaxDevices:1,Active:&active,MaxUpMbps:math.Inf(1)},
  {PasswordKey:"negative-device-count",MaxDevices:1,Active:&active,DevicesBound:-1},
 }
 for _,u:=range cases {p,err:=BuildPreview([]User{u},testPolicy());if err!=nil{t.Fatal(err)};if p.Invalid!=1||p.Importable!=0{t.Fatalf("invalid source values accepted: %+v",p)}}
}

func TestBuildPreviewRequiresKnownExpirySemantics(t *testing.T) {
 active:=true
 p,err:=BuildPreview([]User{{PasswordKey:"unknown-expiry",MaxDevices:1,Active:&active}},testPolicy())
 if err!=nil{t.Fatal(err)}
 if p.Importable!=0||!p.Users[0].ExpiryNeedsReview{t.Fatalf("missing expiry was not held for review: %+v",p)}
 p,err=BuildPreview([]User{{PasswordKey:"unlimited-expiry",MaxDevices:1,Active:&active,ExpiresLabel:"бессрочно"}},testPolicy())
 if err!=nil{t.Fatal(err)}
 if p.Importable!=1||p.Users[0].ExpiryNeedsReview{t.Fatalf("explicit unlimited expiry was rejected: %+v",p)}
}

func TestBuildPreviewSanitizesControlCharactersInDisplayName(t *testing.T) {
 active:=true
 p,err:=BuildPreview([]User{{PasswordKey:"display-name",Comment:"Alice\n\x1b[31madmin",MaxDevices:1,Active:&active,ExpiresLabel:"бессрочно"}},testPolicy())
 if err!=nil{t.Fatal(err)}
 if p.Importable!=1{t.Fatalf("safe display name should remain importable: %+v",p)}
 if strings.ContainsAny(p.Users[0].DisplayName,"\r\n\t\x1b"){t.Fatalf("control characters were not removed: %q",p.Users[0].DisplayName)}
}

func TestBuildPreviewRejectsControlCharactersInDeviceIDs(t *testing.T) {
 active:=true
 p,err:=BuildPreview([]User{{PasswordKey:"device-control",DeviceIDs:[]string{"device\nforged"},MaxDevices:2,Active:&active,ExpiresLabel:"бессрочно"}},testPolicy())
 if err!=nil{t.Fatal(err)}
 if p.Invalid!=1||p.Importable!=0{t.Fatalf("unsafe device identifier accepted: %+v",p)}
}
