package accountapi

import (
 "context"
 "encoding/json"
 "errors"
 "hash/fnv"
 "io"
 "net"
 "net/http"
 "strings"
 "sync"
 "time"
)

type AccountStore interface {
 Authenticate(username,password string)(string,error)
 SummaryForToken(token string)(Summary,error)
 RevokeToken(token string)error
}
type YooMoneyConfig struct { NotificationSecret string; Receiver string }
type API struct { regionMoveCoordinator *RegionMoveCoordinator; speedPolicyAgent RegionalAccountSpeedPolicyAgent; store AccountStore; limiter *loginLimiter; adminLimiter *loginLimiter; registerLimiter *loginLimiter; verifyLimiter *loginLimiter; registrationCipher *RegistrationDeliveryCipher; yooMoney YooMoneyConfig; wdttImportFingerprintKey []byte; sharedLimiter *SharedRateLimiter; requireSharedRateLimiter bool }

func NewHTTPHandler(store AccountStore)http.Handler{return NewHTTPHandlerWithYooMoney(store,YooMoneyConfig{})}
func NewHTTPHandlerWithYooMoney(store AccountStore,cfg YooMoneyConfig)http.Handler{return NewHTTPHandlerWithAdmin(store,cfg,false)}
func NewHTTPHandlerWithAdmin(store AccountStore,cfg YooMoneyConfig,adminEnabled bool)http.Handler{return NewHTTPHandlerWithAdminAndWDTTImport(store,cfg,adminEnabled,nil)}
func NewHTTPHandlerWithAdminAndWDTTImport(store AccountStore,cfg YooMoneyConfig,adminEnabled bool,fingerprintKey []byte)http.Handler{
 return newHTTPHandler(store,cfg,adminEnabled,fingerprintKey,nil)
}
func NewHTTPHandlerWithRegistration(store AccountStore,cfg YooMoneyConfig,adminEnabled bool,fingerprintKey []byte,cipher *RegistrationDeliveryCipher)http.Handler{
 return newHTTPHandler(store,cfg,adminEnabled,fingerprintKey,cipher)
}
func NewHTTPHandlerWithSharedRateLimiter(store AccountStore,cfg YooMoneyConfig,adminEnabled bool,fingerprintKey []byte,cipher *RegistrationDeliveryCipher, limiter *SharedRateLimiter) http.Handler {
 return newHTTPHandler(store,cfg,adminEnabled,fingerprintKey,cipher,limiter)
}
func newHTTPHandler(store AccountStore,cfg YooMoneyConfig,adminEnabled bool,fingerprintKey []byte,cipher *RegistrationDeliveryCipher, shared ...*SharedRateLimiter)http.Handler{
 a:=&API{store:store,limiter:newLoginLimiter(),adminLimiter:newLoginLimiter(),registerLimiter:newLoginLimiter(),verifyLimiter:newLoginLimiter(),registrationCipher:cipher,yooMoney:cfg,wdttImportFingerprintKey:append([]byte(nil),fingerprintKey...)}
 if _,ok:=store.(*PostgresStore);ok { a.requireSharedRateLimiter=true }
 if len(shared)>0 { a.sharedLimiter=shared[0] }
 m:=http.NewServeMux()
 a.registerCustomerCabinetRoutes(m)
 a.registerPublicAnnouncementRoute(m)
 m.HandleFunc("GET /healthz",a.health)
 m.HandleFunc("GET /api/v1/plans",a.publicPlanCatalog)
 m.HandleFunc("POST /api/v1/auth/login",a.login)
 if cipher!=nil { if _,ok:=store.(interface{CreatePendingRegistrationForDelivery(context.Context,string,string,string,*RegistrationDeliveryCipher)(string,error)});ok {
  if _,ok:=store.(interface{CompletePendingRegistration(context.Context,string)(string,error)});ok {
   m.HandleFunc("POST /api/v1/auth/register",a.register)
   m.HandleFunc("POST /api/v1/auth/verify-email",a.verifyEmail)
   m.HandleFunc("GET /verify-email",a.verifyEmailPage)
  }
 } }
 m.HandleFunc("POST /api/v1/auth/password-setup",a.completeImportedAccountSetup)
 m.HandleFunc("GET /setup-password",a.importedAccountSetupPage)
 m.HandleFunc("GET /setup-password/style.css",a.serveImportedAccountSetupCSS)
 m.HandleFunc("GET /setup-password/app.js",a.serveImportedAccountSetupJS)
 m.HandleFunc("POST /api/v1/auth/logout",a.logout)
 m.HandleFunc("GET /api/v1/account/summary",a.summary)
 m.HandleFunc("POST /api/v1/account/trial",a.grantTrial)
 m.HandleFunc("GET /api/v1/regions",a.listRegions)
 m.HandleFunc("GET /api/v1/account/regions",a.accountRegions)
 a.registerCommunityRoutes(m)
 m.HandleFunc("GET /api/v1/account/region",a.accountRegion)
 m.HandleFunc("POST /internal/v1/regions/{regionID}/heartbeat",a.regionHeartbeat)
 m.HandleFunc("PATCH /api/v1/account/subscription/auto-renew",a.setAutoRenew)
 m.HandleFunc("GET /api/v1/account/devices",a.listDevices)
 m.HandleFunc("POST /api/v1/account/devices",a.registerDevice)
 m.HandleFunc("POST /api/v1/account/configurations",a.requestClientConfiguration)
 m.HandleFunc("DELETE /api/v1/account/devices/{deviceID}",a.revokeDevice)
 m.HandleFunc("POST /api/v1/account/payments/yoomoney",a.createYooMoneyPayment)
 m.HandleFunc("POST /api/v1/payments/yoomoney/notify",a.yooMoneyNotification)
 if adminEnabled { if _,ok:=store.(AdminStore);ok { a.registerAdminRoutes(m) } }
 return securityHeaders(m)
}
func securityHeaders(next http.Handler)http.Handler{return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
 w.Header().Set("X-Content-Type-Options","nosniff");w.Header().Set("Cache-Control","no-store");w.Header().Set("Referrer-Policy","no-referrer")
 sessionCookie,sessionErr:=r.Cookie(customerSessionCookieName)
 if sessionErr==nil && r.Method!="GET" && r.Method!="HEAD" && r.Method!="OPTIONS" && !validCustomerCSRF(r) {
  writeError(w,http.StatusForbidden,"request verification failed");return
 }
 // The cabinet keeps the account token in an HttpOnly cookie. Bridge it to
 // the existing bearer-authenticated account/community handlers without
 // exposing the token to JavaScript or changing the native-client API.
 if sessionErr==nil && sessionCookie.Value!="" && r.Header.Get("Authorization")=="" &&
  (strings.HasPrefix(r.URL.Path,"/api/v1/account/") || strings.HasPrefix(r.URL.Path,"/api/v1/chat/") || r.URL.Path=="/cabinet/auth/logout") {
  cloned:=r.Clone(r.Context())
  cloned.Header=r.Header.Clone()
  cloned.Header.Set("Authorization","Bearer "+sessionCookie.Value)
  r=cloned
 }
 next.ServeHTTP(w,r)
})}
func(a *API)health(w http.ResponseWriter,_ *http.Request){writeJSON(w,http.StatusOK,map[string]string{"status":"ok"})}
func(a *API)publicPlanCatalog(w http.ResponseWriter,_ *http.Request){
 reader,ok:=a.store.(CatalogReader)
 if !ok{writeError(w,http.StatusNotImplemented,"plan catalog requires PostgreSQL storage");return}
 catalog,err:=reader.PublicPlanCatalog()
 if err!=nil{writeError(w,http.StatusServiceUnavailable,"plan catalog is temporarily unavailable");return}
 writeJSON(w,http.StatusOK,catalog)
}
func(a *API)login(w http.ResponseWriter,r *http.Request){
 if !a.rateCheck(w,r,a.limiter,"customer-login"){return}
 var in struct{Username string `json:"username"`;Password string `json:"password"`}
 if decodeBody(w,r,&in)!=nil{if !a.rateFail(w,r,a.limiter,"customer-login"){return};writeError(w,http.StatusBadRequest,"invalid request");return}
 if strings.TrimSpace(in.Username)==""||in.Password==""{if !a.rateFail(w,r,a.limiter,"customer-login"){return};writeError(w,http.StatusUnauthorized,"invalid credentials");return}
 token,e:=a.store.Authenticate(in.Username,in.Password);if e!=nil{if !a.rateFail(w,r,a.limiter,"customer-login"){return};writeError(w,http.StatusUnauthorized,"invalid credentials");return}
 if !a.rateSuccess(w,r,a.limiter,"customer-login"){ _ = a.store.RevokeToken(token); return };writeJSON(w,http.StatusOK,map[string]string{"access_token":token,"token_type":"Bearer"})
}
func(a *API)summary(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 s,e:=a.store.SummaryForToken(token);if e!=nil{writeError(w,http.StatusUnauthorized,"session expired or revoked");return};writeJSON(w,http.StatusOK,s)
}
func(a *API)logout(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 if a.store.RevokeToken(token)!=nil{writeError(w,http.StatusInternalServerError,"could not revoke session");return};writeJSON(w,http.StatusOK,map[string]bool{"ok":true})
}



func(a *API)listRegions(w http.ResponseWriter,r *http.Request){
 store,ok:=a.store.(RegionStore);if !ok{writeError(w,http.StatusNotImplemented,"region registry requires PostgreSQL storage");return}
 regions,e:=store.ListRegions();if e!=nil{writeError(w,http.StatusInternalServerError,"could not load regions");return}
 writeJSON(w,http.StatusOK,map[string]any{"regions":regions,"heartbeat_ttl_seconds":120})
}
// accountRegions returns the public location choices together with the
// authenticated account's current binding in one request for the cabinet UI.
func(a *API)accountRegions(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r)
 if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 store,ok:=a.store.(RegionStore)
 if !ok{writeError(w,http.StatusNotImplemented,"region registry requires PostgreSQL storage");return}
 regions,err:=store.ListRegions()
 if err!=nil{writeError(w,http.StatusInternalServerError,"could not load regions");return}
 current,err:=store.RegionForToken(token)
 if errors.Is(err,ErrRegionSessionInvalid){writeError(w,http.StatusUnauthorized,"session expired or revoked");return}
 if errors.Is(err,ErrRegionBindingNotFound){
  writeJSON(w,http.StatusOK,map[string]any{"regions":regions,"current_region":nil,"heartbeat_ttl_seconds":120})
  return
 }
 if err!=nil{writeError(w,http.StatusInternalServerError,"could not load account region");return}
 writeJSON(w,http.StatusOK,map[string]any{"regions":regions,"current_region":current,"heartbeat_ttl_seconds":120})
}

func(a *API)accountRegion(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 store,ok:=a.store.(RegionStore);if !ok{writeError(w,http.StatusNotImplemented,"region registry requires PostgreSQL storage");return}
 binding,e:=store.RegionForToken(token)
 if errors.Is(e,ErrRegionSessionInvalid){writeError(w,http.StatusUnauthorized,"session expired or revoked");return}
 if errors.Is(e,ErrRegionBindingNotFound){writeError(w,http.StatusNotFound,"account has no active VPN region");return}
 if e!=nil{writeError(w,http.StatusInternalServerError,"could not load account region");return}
 writeJSON(w,http.StatusOK,binding)
}
func(a *API)regionHeartbeat(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"region agent authentication required");return}
 store,ok:=a.store.(RegionStore);if !ok{writeError(w,http.StatusNotImplemented,"region registry requires PostgreSQL storage");return}
 var in RegionHeartbeat
 if decodeBody(w,r,&in)!=nil{writeError(w,http.StatusBadRequest,"invalid heartbeat");return}
 e:=store.RecordRegionHeartbeat(r.PathValue("regionID"),token,in)
 if errors.Is(e,ErrRegionNotFound){writeError(w,http.StatusNotFound,"region not found or disabled");return}
 if errors.Is(e,ErrRegionAgentUnauthorized){writeError(w,http.StatusUnauthorized,"invalid region agent credentials");return}
 if e!=nil{writeError(w,http.StatusBadRequest,"invalid or unprocessable heartbeat");return}
 writeJSON(w,http.StatusOK,map[string]any{"accepted":true,"server_time":time.Now().UTC()})
}

func(a *API)setAutoRenew(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 store,ok:=a.store.(interface{SetAutoRenew(string,bool)error});if !ok{writeError(w,http.StatusNotImplemented,"subscription billing requires PostgreSQL storage");return}
 var in struct{Enabled *bool `json:"enabled"`}
 if decodeBody(w,r,&in)!=nil||in.Enabled==nil{writeError(w,http.StatusBadRequest,"enabled must be a boolean");return}
 e:=store.SetAutoRenew(token,*in.Enabled)
 if errors.Is(e,ErrSubscriptionNotFound){writeError(w,http.StatusNotFound,"active subscription not found");return}
 if e!=nil{writeError(w,http.StatusInternalServerError,"could not update automatic renewal");return}
 writeJSON(w,http.StatusOK,map[string]bool{"auto_renew":*in.Enabled})
}

func(a *API)listDevices(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 store,ok:=a.store.(DeviceStore);if !ok{writeError(w,http.StatusNotImplemented,"device management requires PostgreSQL storage");return}
 devices,e:=store.ListDevices(token);if e!=nil{writeError(w,http.StatusUnauthorized,"session expired or revoked");return}
 maxDevices:=maximumDeviceCount
 if policy,ok:=a.store.(DevicePolicyReader);ok{
  limit,err:=policy.DeviceLimitForToken(token)
  if err!=nil{writeError(w,http.StatusUnauthorized,"session expired or revoked");return}
  maxDevices=limit
 }
 includedDevices:=includedDeviceCount
 if maxDevices<includedDevices{includedDevices=maxDevices}
 writeJSON(w,http.StatusOK,map[string]any{"devices":devices,"included_devices":includedDevices,"max_devices":maxDevices,"extra_device_monthly_kopecks":extraDeviceMonthlyKopecks})
}
func(a *API)registerDevice(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 store,ok:=a.store.(DeviceStore);if !ok{writeError(w,http.StatusNotImplemented,"device management requires PostgreSQL storage");return}
 var in struct{DeviceKey string `json:"device_key"`;DisplayName string `json:"display_name"`;Platform string `json:"platform"`}
 if decodeBody(w,r,&in)!=nil{writeError(w,http.StatusBadRequest,"invalid request");return}
 d,e:=store.RegisterDevice(token,in.DeviceKey,in.DisplayName,in.Platform)
 if errors.Is(e,ErrDevicePaymentRequired){writeJSON(w,http.StatusPaymentRequired,map[string]any{"code":"insufficient_balance","message":"an additional device costs 20 RUB for its first month; top up your balance","monthly_price_kopecks":extraDeviceMonthlyKopecks});return}
 if errors.Is(e,ErrDeviceLimitReached){writeError(w,http.StatusConflict,"subscription device limit reached");return}
 if e!=nil{if strings.Contains(e.Error(),"device_key")||strings.Contains(e.Error(),"display_name")||strings.Contains(e.Error(),"platform"){writeError(w,http.StatusBadRequest,e.Error());return};if strings.Contains(e.Error(),"session"){writeError(w,http.StatusUnauthorized,"session expired or revoked");return};writeError(w,http.StatusInternalServerError,"could not register device");return}
 writeJSON(w,http.StatusCreated,d)
}
func(a *API)revokeDevice(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 store,ok:=a.store.(DeviceStore);if !ok{writeError(w,http.StatusNotImplemented,"device management requires PostgreSQL storage");return}
 e:=store.RevokeDevice(token,r.PathValue("deviceID"))
 if errors.Is(e,ErrDeviceNotFound){writeError(w,http.StatusNotFound,"device not found");return}
 if e!=nil{if strings.Contains(e.Error(),"invalid input syntax"){writeError(w,http.StatusBadRequest,"invalid device id");return};writeError(w,http.StatusInternalServerError,"could not revoke device");return}
 w.WriteHeader(http.StatusNoContent)
}


func(a *API)requestClientConfiguration(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r)
 if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 var in ClientConfigRequest
 if decodeBody(w,r,&in)!=nil{writeError(w,http.StatusBadRequest,"invalid client configuration request");return}
 store,ok:=a.store.(interface{
  RequestClientConfiguration(context.Context,string,ClientConfigRequest)(ClientConfigRequestResult,error)
 })
 if !ok{writeError(w,http.StatusNotImplemented,"client configuration provisioning requires PostgreSQL storage");return}
 result,err:=store.RequestClientConfiguration(r.Context(),token,in)
 switch{
 case errors.Is(err,ErrClientConfigSessionInvalid):
  writeError(w,http.StatusUnauthorized,"session expired or revoked");return
 case errors.Is(err,ErrClientConfigDeviceInvalid):
  writeError(w,http.StatusForbidden,"device is not active for this account");return
 case errors.Is(err,ErrClientConfigDevicePaymentRequired):
  writeError(w,http.StatusPaymentRequired,"additional device billing period is unpaid or expired");return
 case errors.Is(err,ErrClientConfigSubscriptionRequired):
  writeError(w,http.StatusPaymentRequired,"an active subscription or trial is required");return
 case errors.Is(err,ErrDeviceLimitReached):
  writeError(w,http.StatusConflict,"subscription device limit reached");return
 case errors.Is(err,ErrClientConfigRegionUnavailable):
  writeError(w,http.StatusServiceUnavailable,"selected region is unavailable");return
 case errors.Is(err,ErrClientConfigModeUnavailable):
  writeError(w,http.StatusConflict,"protocol mode is not verified for selected region");return
 case errors.Is(err,ErrClientConfigIdempotencyConflict):
  writeError(w,http.StatusConflict,"idempotency key was already used for a different request");return
 case err!=nil:
  if strings.Contains(err.Error(),"invalid client configuration request"){
   writeError(w,http.StatusBadRequest,"invalid client configuration request")
  }else{writeError(w,http.StatusInternalServerError,"could not request client configuration")}
  return
 }
 writeJSON(w,http.StatusAccepted,result)
}

func(a *API)createYooMoneyPayment(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 if strings.TrimSpace(a.yooMoney.Receiver)==""{writeError(w,http.StatusServiceUnavailable,"YooMoney checkout is not configured");return}
 store,ok:=a.store.(PaymentStore);if !ok{writeError(w,http.StatusNotImplemented,"payments require PostgreSQL storage");return}
 var in struct{AmountKopecks int64 `json:"amount_kopecks"`;IdempotencyKey string `json:"idempotency_key"`}
 if decodeBody(w,r,&in)!=nil{writeError(w,http.StatusBadRequest,"invalid request");return}
 p,e:=store.CreateYooMoneyPayment(token,in.AmountKopecks,in.IdempotencyKey)
 if e!=nil{if strings.Contains(e.Error(),"session"){writeError(w,http.StatusUnauthorized,"session expired or revoked")}else{writeError(w,http.StatusBadRequest,e.Error())};return}
 p.Receiver=a.yooMoney.Receiver;writeJSON(w,http.StatusCreated,p)
}
func(a *API)yooMoneyNotification(w http.ResponseWriter,r *http.Request){
 if strings.TrimSpace(a.yooMoney.NotificationSecret)==""{writeError(w,http.StatusServiceUnavailable,"YooMoney notifications are not configured");return}
 if r.Method!=http.MethodPost{writeError(w,http.StatusMethodNotAllowed,"method not allowed");return}
 if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")),"application/x-www-form-urlencoded"){writeError(w,http.StatusUnsupportedMediaType,"form encoding required");return}
 r.Body=http.MaxBytesReader(w,r.Body,16<<10);defer r.Body.Close()
 if e:=r.ParseForm();e!=nil{writeError(w,http.StatusBadRequest,"invalid notification");return}
 values:=r.PostForm
 if !verifyYooMoneySignature(values,a.yooMoney.NotificationSecret){writeError(w,http.StatusUnauthorized,"invalid notification signature");return}
 n,e:=parseYooMoneyNotification(values);if e!=nil{writeError(w,http.StatusBadRequest,"invalid notification");return}
 store,ok:=a.store.(PaymentStore);if !ok{writeError(w,http.StatusNotImplemented,"payments require PostgreSQL storage");return}
 if e=store.ConfirmYooMoneyPayment(n);e!=nil{
  if errors.Is(e,ErrPaymentNotFound)||errors.Is(e,ErrPaymentMismatch)||errors.Is(e,ErrPaymentAlreadyProcessed){writeError(w,http.StatusUnprocessableEntity,"payment notification rejected");return}
  writeError(w,http.StatusInternalServerError,"could not process payment notification");return
 }
 w.WriteHeader(http.StatusOK)
}
func bearerToken(r *http.Request)(string,bool){
 const prefix="Bearer "
 if v:=r.Header.Get("Authorization");strings.HasPrefix(v,prefix){t:=strings.TrimSpace(strings.TrimPrefix(v,prefix));if t!=""&&len(t)<=256{return t,true}}
 cookie,err:=r.Cookie(customerSessionCookieName);if err!=nil{return "",false}
 token:=strings.TrimSpace(cookie.Value);return token,token!=""&&len(token)<=256
}
func decodeBody(w http.ResponseWriter,r *http.Request,target any)error{r.Body=http.MaxBytesReader(w,r.Body,16<<10);defer r.Body.Close();d:=json.NewDecoder(r.Body);d.DisallowUnknownFields();if e:=d.Decode(target);e!=nil{return e};var extra any;if e:=d.Decode(&extra);!errors.Is(e,io.EOF){return errors.New("request must contain one JSON object")};return nil}
func writeJSON(w http.ResponseWriter,status int,v any){w.Header().Set("Content-Type","application/json; charset=utf-8");w.WriteHeader(status);_=json.NewEncoder(w).Encode(v)}
func writeError(w http.ResponseWriter,status int,msg string){writeJSON(w,status,map[string]string{"message":msg})}
func clientIP(r *http.Request)string{host,_,e:=net.SplitHostPort(r.RemoteAddr);if e==nil{return host};return r.RemoteAddr}
type attemptState struct{count int;start time.Time;blockedUntil time.Time}
type loginLimiter struct{
 mu sync.Mutex
 attempts map[string]attemptState
 overflow [256]attemptState
}
func newLoginLimiter()*loginLimiter{return &loginLimiter{attempts:make(map[string]attemptState)}}
const maxLoginLimiterEntries = 4096
const loginLimiterOverflowBuckets = 256

func loginLimiterOverflowIndex(ip string) uint32 {
 h:=fnv.New32a()
 _,_=h.Write([]byte(ip))
 return h.Sum32()%loginLimiterOverflowBuckets
}

func(l *loginLimiter)blocked(ip string)(time.Duration,bool){
 l.mu.Lock()
 defer l.mu.Unlock()
 now:=time.Now()
 s,exists:=l.attempts[ip]
 if !exists {
  // Overflow state remains authoritative even if another IP later frees a
  // per-IP slot; otherwise an address could evade its active cooldown.
  s=l.overflow[loginLimiterOverflowIndex(ip)]
 }
 if now.Before(s.blockedUntil){return time.Until(s.blockedUntil).Round(time.Second),true}
 if exists&&!s.start.IsZero()&&now.Sub(s.start)>15*time.Minute{delete(l.attempts,ip)}
 return 0,false
}

func(l *loginLimiter)fail(ip string){
 l.mu.Lock()
 defer l.mu.Unlock()
 now:=time.Now()
 if _,exists:=l.attempts[ip];!exists {
  idx:=loginLimiterOverflowIndex(ip)
  overflow:=l.overflow[idx]
  if !overflow.start.IsZero()&&now.Sub(overflow.start)<=15*time.Minute {
   // Keep counting in an active overflow window even if capacity becomes
   // available, so moving entries cannot bypass the bucket's cooldown.
   overflow.count++
   if overflow.count>=5{overflow.blockedUntil=now.Add(15*time.Minute)}
   l.overflow[idx]=overflow
   return
  }
 }
 if _,exists:=l.attempts[ip];!exists&&len(l.attempts)>=maxLoginLimiterEntries{
  for key,state:=range l.attempts{
   if !state.start.IsZero()&&now.Sub(state.start)>15*time.Minute&&!now.Before(state.blockedUntil){delete(l.attempts,key)}
  }
  if len(l.attempts)>=maxLoginLimiterEntries{
   // Fixed-size overflow buckets preserve throttling for new IPs without
   // allowing attacker-controlled address cardinality to grow memory.
   idx:=loginLimiterOverflowIndex(ip)
   s:=l.overflow[idx]
   if s.start.IsZero()||now.Sub(s.start)>15*time.Minute{s=attemptState{start:now}}
   s.count++
   if s.count>=5{s.blockedUntil=now.Add(15*time.Minute)}
   l.overflow[idx]=s
   return
  }
 }
 s:=l.attempts[ip]
 if s.start.IsZero()||now.Sub(s.start)>15*time.Minute{s=attemptState{start:now}}
 s.count++
 if s.count>=5{s.blockedUntil=now.Add(15*time.Minute)}
 l.attempts[ip]=s
}
func(l *loginLimiter)success(ip string){
 l.mu.Lock()
 defer l.mu.Unlock()
 if _,exists:=l.attempts[ip];exists{delete(l.attempts,ip)}
 // Do not clear a shared overflow bucket: other addresses may collide there.
}
