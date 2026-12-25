package accountapi

import (
 "encoding/json"
 "errors"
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
type API struct { store AccountStore; limiter *loginLimiter; yooMoney YooMoneyConfig }

func NewHTTPHandler(store AccountStore)http.Handler{return NewHTTPHandlerWithYooMoney(store,YooMoneyConfig{})}
func NewHTTPHandlerWithYooMoney(store AccountStore,cfg YooMoneyConfig)http.Handler{
 a:=&API{store:store,limiter:newLoginLimiter(),yooMoney:cfg}
 m:=http.NewServeMux()
 m.HandleFunc("GET /healthz",a.health)
 m.HandleFunc("POST /api/v1/auth/login",a.login)
 m.HandleFunc("POST /api/v1/auth/logout",a.logout)
 m.HandleFunc("GET /api/v1/account/summary",a.summary)
 m.HandleFunc("GET /api/v1/account/subscriptions",a.listAccountTariffs)
 m.HandleFunc("PATCH /api/v1/account/subscriptions/{subscriptionID}/auto-renew",a.setSubscriptionAutoRenew)
 m.HandleFunc("POST /api/v1/account/tariff-purchases",a.purchaseTariff)
 m.HandleFunc("POST /api/v1/account/tariff-purchases/{purchaseID}/activate",a.activateTariffPurchase)
 m.HandleFunc("POST /api/v1/account/tariff-purchases/{purchaseID}/cancel",a.cancelTariffPurchase)
 m.HandleFunc("PATCH /api/v1/account/subscription/auto-renew",a.setAutoRenew)
 m.HandleFunc("GET /api/v1/account/locations",a.listLocations)
 m.HandleFunc("GET /api/v1/account/devices",a.listDevices)
 m.HandleFunc("POST /api/v1/account/devices",a.registerDevice)
 m.HandleFunc("DELETE /api/v1/account/devices/{deviceID}",a.revokeDevice)
 m.HandleFunc("POST /api/v1/account/payments/yoomoney",a.createYooMoneyPayment)
 m.HandleFunc("POST /api/v1/payments/yoomoney/notify",a.yooMoneyNotification)
 m.HandleFunc("POST /api/v1/admin/tarvis-imports",a.adminStageTarvisImport)
 m.HandleFunc("GET /api/v1/admin/tarvis-imports/{operationID}",a.adminGetTarvisImportStatus)
 m.HandleFunc("GET /api/v1/admin/tarvis-import-regions",a.adminListTarvisImportRegions)
 m.HandleFunc("GET /api/v1/admin/me",a.adminMe)
 m.HandleFunc("GET /api/v1/admin/accounts",a.adminListAccounts)
 m.HandleFunc("POST /api/v1/admin/accounts",a.adminCreateAccount)
 m.HandleFunc("GET /api/v1/admin/accounts/{accountID}",a.adminGetAccount)
 m.HandleFunc("PATCH /api/v1/admin/accounts/{accountID}",a.adminUpdateAccount)
 m.HandleFunc("DELETE /api/v1/admin/accounts/{accountID}",a.adminDeleteAccount)
 m.HandleFunc("PUT /api/v1/admin/accounts/{accountID}/password",a.adminResetPassword)
 m.HandleFunc("GET /api/v1/admin/plans",a.adminListPlans)
 m.HandleFunc("POST /api/v1/admin/plans",a.adminCreatePlan)
 m.HandleFunc("PATCH /api/v1/admin/plans/{planID}",a.adminUpdatePlan)
 m.HandleFunc("DELETE /api/v1/admin/plans/{planID}",a.adminDeletePlan)
 m.HandleFunc("POST /api/v1/admin/accounts/{accountID}/subscriptions",a.adminAssignSubscription)
 m.HandleFunc("PATCH /api/v1/admin/subscriptions/{subscriptionID}",a.adminUpdateSubscription)
 m.HandleFunc("GET /api/v1/admin/addons",a.adminListAddons)
 m.HandleFunc("POST /api/v1/admin/addons",a.adminCreateAddon)
 m.HandleFunc("PATCH /api/v1/admin/addons/{addonID}",a.adminUpdateAddon)
 m.HandleFunc("DELETE /api/v1/admin/addons/{addonID}",a.adminDeleteAddon)
 m.HandleFunc("GET /api/v1/admin/accounts/{accountID}/addons",a.adminListAccountAddons)
 m.HandleFunc("POST /api/v1/admin/accounts/{accountID}/addons/{addonID}",a.adminAssignAddon)
 m.HandleFunc("DELETE /api/v1/admin/accounts/{accountID}/addons/assignments/{addonInstanceID}",a.adminRevokeAddon)
 return securityHeaders(m)
}
func securityHeaders(next http.Handler)http.Handler{return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.Header().Set("X-Content-Type-Options","nosniff");w.Header().Set("Cache-Control","no-store");w.Header().Set("Referrer-Policy","no-referrer");next.ServeHTTP(w,r)})}
func(a *API)health(w http.ResponseWriter,_ *http.Request){writeJSON(w,http.StatusOK,map[string]string{"status":"ok"})}
func(a *API)login(w http.ResponseWriter,r *http.Request){
 ip:=clientIP(r); if retry,limited:=a.limiter.blocked(ip);limited{w.Header().Set("Retry-After",retry.String());writeError(w,http.StatusTooManyRequests,"too many login attempts");return}
 var in struct{Username string `json:"username"`;Password string `json:"password"`}
 if decodeBody(w,r,&in)!=nil{a.limiter.fail(ip);writeError(w,http.StatusBadRequest,"invalid request");return}
 if strings.TrimSpace(in.Username)==""||in.Password==""{a.limiter.fail(ip);writeError(w,http.StatusUnauthorized,"invalid credentials");return}
 token,e:=a.store.Authenticate(in.Username,in.Password);if e!=nil{a.limiter.fail(ip);writeError(w,http.StatusUnauthorized,"invalid credentials");return}
 a.limiter.success(ip);writeJSON(w,http.StatusOK,map[string]string{"access_token":token,"token_type":"Bearer"})
}
func(a *API)summary(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 s,e:=a.store.SummaryForToken(token);if e!=nil{writeError(w,http.StatusUnauthorized,"session expired or revoked");return};writeJSON(w,http.StatusOK,s)
}
func(a *API)logout(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 if a.store.RevokeToken(token)!=nil{writeError(w,http.StatusInternalServerError,"could not revoke session");return};writeJSON(w,http.StatusOK,map[string]bool{"ok":true})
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

func(a *API)listLocations(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 store,ok:=a.store.(LocationStore);if !ok{writeError(w,http.StatusNotImplemented,"location discovery requires PostgreSQL storage");return}
 result,e:=store.ListLocations(token)
 if e!=nil{
  if errors.Is(e, ErrInvalidAccountSession){writeError(w,http.StatusUnauthorized,"session expired or revoked");return}
  writeError(w,http.StatusInternalServerError,"could not list account locations");return
 }
 writeJSON(w,http.StatusOK,result)
}

func(a *API)listDevices(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 store,ok:=a.store.(DeviceStore);if !ok{writeError(w,http.StatusNotImplemented,"device management requires PostgreSQL storage");return}
 devices,e:=store.ListDevices(token);if e!=nil{writeError(w,http.StatusUnauthorized,"session expired or revoked");return}
 policy:=DevicePolicy{IncludedDevices:includedDeviceCount,MaxDevices:maximumDeviceCount,ExtraDeviceMonthlyKopecks:extraDeviceMonthlyKopecks}
 if policyStore,ok:=a.store.(DevicePolicyStore);ok {
  if accountPolicy,policyErr:=policyStore.GetDevicePolicy(token);policyErr==nil{policy=accountPolicy}
 }
 writeJSON(w,http.StatusOK,map[string]any{"devices":devices,"included_devices":policy.IncludedDevices,"max_devices":policy.MaxDevices,"extra_device_monthly_kopecks":policy.ExtraDeviceMonthlyKopecks})
}
func(a *API)registerDevice(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 store,ok:=a.store.(DeviceStore);if !ok{writeError(w,http.StatusNotImplemented,"device management requires PostgreSQL storage");return}
 var in struct{DeviceKey string `json:"device_key"`;DisplayName string `json:"display_name"`;Platform string `json:"platform"`}
 if decodeBody(w,r,&in)!=nil{writeError(w,http.StatusBadRequest,"invalid request");return}
 d,e:=store.RegisterDevice(token,in.DeviceKey,in.DisplayName,in.Platform)
 if errors.Is(e,ErrDevicePaymentRequired){writeJSON(w,http.StatusPaymentRequired,map[string]any{"code":"insufficient_balance","message":"an additional device costs 20 RUB for its first month; top up your balance","monthly_price_kopecks":extraDeviceMonthlyKopecks});return}
 if errors.Is(e,ErrDeviceLimitReached){writeError(w,http.StatusConflict,"maximum of 50 active devices reached");return}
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


func(a *API)listAccountTariffs(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 store,ok:=a.store.(interface{ListAccountTariffs(string)(AccountTariffs,error)});if !ok{writeError(w,http.StatusNotImplemented,"subscription management requires PostgreSQL storage");return}
 result,e:=store.ListAccountTariffs(token);if e!=nil{writeError(w,http.StatusUnauthorized,"session expired or revoked");return}
 writeJSON(w,http.StatusOK,result)
}
func(a *API)setSubscriptionAutoRenew(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 store,ok:=a.store.(interface{SetSubscriptionAutoRenew(string,string,bool)error});if !ok{writeError(w,http.StatusNotImplemented,"subscription management requires PostgreSQL storage");return}
 var in struct{Enabled *bool `json:"enabled"`}
 if decodeBody(w,r,&in)!=nil||in.Enabled==nil{writeError(w,http.StatusBadRequest,"enabled must be a boolean");return}
 e:=store.SetSubscriptionAutoRenew(token,r.PathValue("subscriptionID"),*in.Enabled)
 if errors.Is(e,ErrSubscriptionNotFound){writeError(w,http.StatusNotFound,"subscription not found");return}
 if e!=nil{writeError(w,http.StatusInternalServerError,"could not update subscription");return}
 writeJSON(w,http.StatusOK,map[string]any{"subscription_id":r.PathValue("subscriptionID"),"auto_renew":*in.Enabled})
}
func(a *API)purchaseTariff(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 store,ok:=a.store.(interface{PurchaseTariff(string,string,string,bool)(TariffPurchase,error)});if !ok{writeError(w,http.StatusNotImplemented,"tariff purchases require PostgreSQL storage");return}
 var in struct{PlanID string `json:"plan_id"`;IdempotencyKey string `json:"idempotency_key"`;ActivateNow bool `json:"activate_now"`}
 if decodeBody(w,r,&in)!=nil{writeError(w,http.StatusBadRequest,"invalid request");return}
 result,e:=store.PurchaseTariff(token,in.PlanID,in.IdempotencyKey,in.ActivateNow)
 switch {case errors.Is(e,ErrInsufficientBalance):writeError(w,http.StatusPaymentRequired,"insufficient balance")
 case errors.Is(e,ErrTariffUnavailable):writeError(w,http.StatusNotFound,"tariff unavailable")
 case errors.Is(e,ErrIdempotencyConflict):writeError(w,http.StatusConflict,"idempotency key already used")
 case e!=nil:if strings.Contains(e.Error(),"session"){writeError(w,http.StatusUnauthorized,"session expired or revoked")}else{writeError(w,http.StatusInternalServerError,"could not purchase tariff")};return
 default:writeJSON(w,http.StatusCreated,result)}
}

func(a *API)cancelTariffPurchase(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 purchaseID:=r.PathValue("purchaseID")
 if !isCanonicalUUID(purchaseID){writeError(w,http.StatusBadRequest,"invalid purchase id");return}
 store,ok:=a.store.(interface{CancelPendingTariffPurchase(string,string)(TariffPurchase,error)});if !ok{writeError(w,http.StatusNotImplemented,"tariff cancellation requires PostgreSQL storage");return}
 result,e:=store.CancelPendingTariffPurchase(token,r.PathValue("purchaseID"))
 if errors.Is(e,ErrTariffPurchaseNotFound){writeError(w,http.StatusNotFound,"pending tariff purchase not found");return}
 if errors.Is(e,ErrTariffPurchaseAlreadyActivated){writeError(w,http.StatusConflict,"activated tariff purchase cannot be cancelled");return}
 if errors.Is(e,ErrTariffRefundIntegrity){writeError(w,http.StatusInternalServerError,"tariff refund ledger is inconsistent");return}
 if e!=nil{if strings.Contains(e.Error(),"session"){writeError(w,http.StatusUnauthorized,"session expired or revoked")}else{writeError(w,http.StatusInternalServerError,"could not cancel tariff purchase")};return}
 writeJSON(w,http.StatusOK,result)
}

func(a *API)activateTariffPurchase(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 store,ok:=a.store.(interface{ActivateTariffPurchase(string,string)(TariffPurchase,error)});if !ok{writeError(w,http.StatusNotImplemented,"tariff activation requires PostgreSQL storage");return}
 result,e:=store.ActivateTariffPurchase(token,r.PathValue("purchaseID"))
 if errors.Is(e,ErrTariffPurchaseNotFound){writeError(w,http.StatusNotFound,"pending tariff purchase not found");return}
 if errors.Is(e,ErrTariffPurchaseNotNext){writeError(w,http.StatusConflict,"activate prepaid tariffs in purchase order");return}
 if errors.Is(e,ErrTariffPurchaseCancelled){writeError(w,http.StatusConflict,"tariff purchase was cancelled");return}
 if e!=nil{if strings.Contains(e.Error(),"session"){writeError(w,http.StatusUnauthorized,"session expired or revoked")}else{writeError(w,http.StatusInternalServerError,"could not activate tariff")};return}
 writeJSON(w,http.StatusOK,result)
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
func isCanonicalUUID(value string) bool {
 if len(value)!=36 { return false }
 for i,c:=range value {
  if i==8||i==13||i==18||i==23 { if c!=45 { return false }; continue }
  if !strings.ContainsRune("0123456789abcdefABCDEF",c) { return false }
 }
 return true
}

func bearerToken(r *http.Request)(string,bool){const prefix="Bearer ";v:=r.Header.Get("Authorization");if !strings.HasPrefix(v,prefix){return "",false};t:=strings.TrimSpace(strings.TrimPrefix(v,prefix));return t,t!=""&&len(t)<=256}
func decodeBody(w http.ResponseWriter,r *http.Request,target any)error{r.Body=http.MaxBytesReader(w,r.Body,16<<10);defer r.Body.Close();d:=json.NewDecoder(r.Body);d.DisallowUnknownFields();if e:=d.Decode(target);e!=nil{return e};var extra any;if e:=d.Decode(&extra);!errors.Is(e,io.EOF){return errors.New("request must contain one JSON object")};return nil}
func writeJSON(w http.ResponseWriter,status int,v any){w.Header().Set("Content-Type","application/json; charset=utf-8");w.WriteHeader(status);_=json.NewEncoder(w).Encode(v)}
func writeError(w http.ResponseWriter,status int,msg string){writeJSON(w,status,map[string]string{"message":msg})}
func clientIP(r *http.Request)string{host,_,e:=net.SplitHostPort(r.RemoteAddr);if e==nil{ip:=net.ParseIP(host);if ip!=nil&&ip.IsLoopback(){if forwarded:=net.ParseIP(strings.TrimSpace(r.Header.Get("X-Real-IP")));forwarded!=nil{return forwarded.String()}};return host};return r.RemoteAddr}
type attemptState struct{count int;start time.Time;blockedUntil time.Time}
type loginLimiter struct{mu sync.Mutex;attempts map[string]attemptState}
func newLoginLimiter()*loginLimiter{return &loginLimiter{attempts:make(map[string]attemptState)}}
func(l *loginLimiter)blocked(ip string)(time.Duration,bool){l.mu.Lock();defer l.mu.Unlock();now:=time.Now();s:=l.attempts[ip];if now.Before(s.blockedUntil){return time.Until(s.blockedUntil).Round(time.Second),true};if !s.start.IsZero()&&now.Sub(s.start)>15*time.Minute{delete(l.attempts,ip)};return 0,false}
func(l *loginLimiter)fail(ip string){l.mu.Lock();defer l.mu.Unlock();now:=time.Now();if len(l.attempts)>4096{for k,v:=range l.attempts{if now.Sub(v.start)>15*time.Minute&&now.After(v.blockedUntil){delete(l.attempts,k)}}};s:=l.attempts[ip];if s.start.IsZero()||now.Sub(s.start)>15*time.Minute{s=attemptState{start:now}};s.count++;if s.count>=5{s.blockedUntil=now.Add(15*time.Minute)};l.attempts[ip]=s}
func(l *loginLimiter)success(ip string){l.mu.Lock();delete(l.attempts,ip);l.mu.Unlock()}
