package accountapi

import (
 "encoding/json"
 "errors"
 "io"
 "net"
 "net/http"
 "strings"
 "strconv"
 "sync"
 "time"
)

type AccountStore interface {
 Authenticate(username,password string)(string,error)
 SummaryForToken(token string)(Summary,error)
 RevokeToken(token string)error
}
type YooMoneyConfig struct { NotificationSecret string; Receiver string }
type API struct { store AccountStore; limiter *loginLimiter; adminLimiter *loginLimiter; yooMoney YooMoneyConfig }

func NewHTTPHandler(store AccountStore)http.Handler{return NewHTTPHandlerWithYooMoney(store,YooMoneyConfig{})}
func NewHTTPHandlerWithYooMoney(store AccountStore,cfg YooMoneyConfig)http.Handler{return NewHTTPHandlerWithAdmin(store,cfg,false)}
func NewHTTPHandlerWithAdmin(store AccountStore,cfg YooMoneyConfig,adminEnabled bool)http.Handler{
 a:=&API{store:store,limiter:newLoginLimiter(),adminLimiter:newLoginLimiter(),yooMoney:cfg}
 m:=http.NewServeMux()
 m.HandleFunc("GET /healthz",a.health)
 m.HandleFunc("GET /api/v1/plans",a.publicPlanCatalog)
 m.HandleFunc("POST /api/v1/auth/login",a.login)
 m.HandleFunc("POST /api/v1/auth/logout",a.logout)
 m.HandleFunc("GET /api/v1/account/summary",a.summary)
 m.HandleFunc("GET /api/v1/account/billing",a.billingSummary)
 m.HandleFunc("GET /api/v1/account/invoices",a.listInvoices)
 m.HandleFunc("GET /api/v1/regions",a.listRegions)
 m.HandleFunc("GET /api/v1/account/region",a.accountRegion)
 m.HandleFunc("POST /internal/v1/regions/{regionID}/heartbeat",a.regionHeartbeat)
 m.HandleFunc("PATCH /api/v1/account/subscription/auto-renew",a.setAutoRenew)
 m.HandleFunc("POST /api/v1/account/subscription/quote",a.createSubscriptionQuote)
 m.HandleFunc("POST /api/v1/account/subscription/checkout",a.checkoutSubscription)
 m.HandleFunc("POST /api/v1/account/trial",a.createTrialGrant)
 m.HandleFunc("GET /api/v1/account/devices",a.listDevices)
 m.HandleFunc("POST /api/v1/account/devices",a.registerDevice)
 m.HandleFunc("DELETE /api/v1/account/devices/{deviceID}",a.revokeDevice)
 m.HandleFunc("POST /api/v1/account/payments/yoomoney",a.createYooMoneyPayment)
 m.HandleFunc("POST /api/v1/payments/yoomoney/notify",a.yooMoneyNotification)
 if adminEnabled { if _,ok:=store.(AdminStore);ok { a.registerAdminRoutes(m) } }
 return securityHeaders(m)
}
func securityHeaders(next http.Handler)http.Handler{return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.Header().Set("X-Content-Type-Options","nosniff");w.Header().Set("Cache-Control","no-store");w.Header().Set("Referrer-Policy","no-referrer");next.ServeHTTP(w,r)})}
func(a *API)health(w http.ResponseWriter,_ *http.Request){writeJSON(w,http.StatusOK,map[string]string{"status":"ok"})}
func(a *API)publicPlanCatalog(w http.ResponseWriter,_ *http.Request){
 reader,ok:=a.store.(CatalogReader)
 if !ok{writeError(w,http.StatusNotImplemented,"plan catalog requires PostgreSQL storage");return}
 catalog,err:=reader.PublicPlanCatalog()
 if err!=nil{writeError(w,http.StatusServiceUnavailable,"plan catalog is temporarily unavailable");return}
 writeJSON(w,http.StatusOK,catalog)
}
func(a *API)login(w http.ResponseWriter,r *http.Request){
 ip:=clientIP(r); if retry,limited:=a.limiter.blocked(ip);limited{w.Header().Set("Retry-After",retry.String());writeError(w,http.StatusTooManyRequests,"too many login attempts");return}
 var in struct{Username string `json:"username"`;Password string `json:"password"`}
 if decodeBody(w,r,&in)!=nil{a.limiter.fail(ip);writeError(w,http.StatusBadRequest,"invalid request");return}
 if strings.TrimSpace(in.Username)==""||in.Password==""{a.limiter.fail(ip);writeError(w,http.StatusUnauthorized,"invalid credentials");return}
 token,e:=a.store.Authenticate(in.Username,in.Password);if e!=nil{a.limiter.fail(ip);writeError(w,http.StatusUnauthorized,"invalid credentials");return}
 a.limiter.success(ip);writeJSON(w,http.StatusOK,map[string]string{"access_token":token,"token_type":"Bearer"})
}
func(a *API)billingSummary(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 store,ok:=a.store.(AccountBillingViewStore);if !ok{writeError(w,http.StatusNotImplemented,"account billing views require PostgreSQL storage");return}
 summary,err:=store.BillingSummaryForToken(token)
 if errors.Is(err,ErrBillingViewSessionInvalid){writeError(w,http.StatusUnauthorized,"session expired or revoked");return}
 if err!=nil{writeError(w,http.StatusServiceUnavailable,"could not load billing summary");return}
 writeJSON(w,http.StatusOK,summary)
}
func(a *API)listInvoices(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 limit:=20;offset:=0
 if value:=r.URL.Query().Get("limit");value!=""{n,err:=strconv.Atoi(value);if err!=nil||n<1||n>50{writeError(w,http.StatusBadRequest,"limit must be between 1 and 50");return};limit=n}
 if value:=r.URL.Query().Get("offset");value!=""{n,err:=strconv.Atoi(value);if err!=nil||n<0||n>10000{writeError(w,http.StatusBadRequest,"offset must be between 0 and 10000");return};offset=n}
 store,ok:=a.store.(AccountBillingViewStore);if !ok{writeError(w,http.StatusNotImplemented,"invoice history requires PostgreSQL storage");return}
 list,err:=store.InvoicesForToken(token,limit,offset)
 if errors.Is(err,ErrBillingViewSessionInvalid){writeError(w,http.StatusUnauthorized,"session expired or revoked");return}
 if err!=nil{writeError(w,http.StatusServiceUnavailable,"could not load invoice history");return}
 writeJSON(w,http.StatusOK,list)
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


func(a *API)createTrialGrant(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 store,ok:=a.store.(TrialGrantStore)
 if !ok{writeError(w,http.StatusNotImplemented,"trial grants require PostgreSQL storage");return}
 grant,err:=store.CreateTrialGrant(token)
 switch{
 case errors.Is(err,ErrTrialInvalidSession):writeError(w,http.StatusUnauthorized,"session expired or revoked")
 case errors.Is(err,ErrTrialUnavailable):writeError(w,http.StatusForbidden,"trial is disabled or not configured")
 case errors.Is(err,ErrTrialAlreadyGranted):writeError(w,http.StatusConflict,"trial was already granted to this account")
 case errors.Is(err,ErrTrialActiveSubscription):writeError(w,http.StatusConflict,"account already has an active subscription")
 case errors.Is(err,ErrTrialPlanUnavailable):writeError(w,http.StatusConflict,"configured trial plan is unavailable")
 case err!=nil:writeError(w,http.StatusServiceUnavailable,"could not create trial grant")
 default:
  status:=http.StatusCreated;if grant.AlreadyGranted{status=http.StatusOK}
  writeJSON(w,status,grant)
 }
}

func(a *API)checkoutSubscription(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 key:=strings.TrimSpace(r.Header.Get("Idempotency-Key"))
 if len(key)<8||len(key)>128{writeError(w,http.StatusBadRequest,"Idempotency-Key header must contain 8-128 characters");return}
 var in struct{QuoteID string `json:"quote_id"`;AutoRenew bool `json:"auto_renew"`}
 if decodeBody(w,r,&in)!=nil||!checkoutUUIDPattern.MatchString(in.QuoteID){writeError(w,http.StatusBadRequest,"valid quote_id is required");return}
 store,ok:=a.store.(SubscriptionCheckoutStore)
 if !ok{writeError(w,http.StatusNotImplemented,"subscription checkout requires PostgreSQL storage");return}
 result,err:=store.CheckoutSubscription(token,in.QuoteID,key,in.AutoRenew)
 var insufficient *InsufficientBalanceError
 switch{
 case errors.Is(err,ErrCheckoutInvalidSession):writeError(w,http.StatusUnauthorized,"session expired or revoked")
 case errors.Is(err,ErrCheckoutQuoteNotFound):writeError(w,http.StatusNotFound,"quote not found")
 case errors.Is(err,ErrCheckoutQuoteExpired):writeError(w,http.StatusGone,"quote expired; create a new quote")
 case errors.Is(err,ErrCheckoutQuoteConsumed):writeError(w,http.StatusConflict,"quote has already been used")
 case errors.Is(err,ErrCheckoutQuoteStale):writeError(w,http.StatusConflict,"quote no longer matches the account or plan; recalculate")
 case errors.Is(err,ErrCheckoutActiveSubscription):writeError(w,http.StatusConflict,"an active subscription already exists")
 case errors.Is(err,ErrCheckoutIdempotencyConflict):writeError(w,http.StatusConflict,"Idempotency-Key was already used for a different quote")
 case errors.As(err,&insufficient):writeJSON(w,http.StatusPaymentRequired,map[string]any{"code":"insufficient_balance","required_kopecks":insufficient.Required,"available_kopecks":insufficient.Available})
 case err!=nil:writeError(w,http.StatusServiceUnavailable,"could not complete subscription checkout")
 default:
  status:=http.StatusCreated;if result.AlreadyPurchased{status=http.StatusOK}
  writeJSON(w,status,result)
 }
}

func(a *API)createSubscriptionQuote(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 key:=strings.TrimSpace(r.Header.Get("Idempotency-Key"))
 if len(key)<8||len(key)>128{writeError(w,http.StatusBadRequest,"Idempotency-Key header must contain 8-128 characters");return}
 var in struct{PlanID string `json:"plan_id"`;PeriodCount int `json:"period_count"`}
 if decodeBody(w,r,&in)!=nil||!planIDPattern.MatchString(in.PlanID)||in.PeriodCount<1||in.PeriodCount>12{writeError(w,http.StatusBadRequest,"plan_id and period_count (1-12) are required");return}
 store,ok:=a.store.(SubscriptionQuoteStore)
 if !ok{writeError(w,http.StatusNotImplemented,"subscription quotes require PostgreSQL storage");return}
 quote,err:=store.CreateSubscriptionQuote(token,in.PlanID,in.PeriodCount,key)
 switch{
 case errors.Is(err,ErrQuoteInvalidSession):writeError(w,http.StatusUnauthorized,"session expired or revoked")
 case errors.Is(err,ErrQuotePlanUnavailable):writeError(w,http.StatusNotFound,"plan is not available")
 case errors.Is(err,ErrQuotePriceOnRequest):writeError(w,http.StatusUnprocessableEntity,"plan requires a custom quote")
 case errors.Is(err,ErrQuoteDeviceLimit):writeError(w,http.StatusConflict,"current device count exceeds this plan's limit")
 case errors.Is(err,ErrQuoteIdempotencyConflict):writeError(w,http.StatusConflict,"Idempotency-Key was already used with a different request")
 case errors.Is(err,ErrQuoteAmountOverflow):writeError(w,http.StatusUnprocessableEntity,"quote amount exceeds supported range")
 case err!=nil:writeError(w,http.StatusServiceUnavailable,"could not create subscription quote")
 default:writeJSON(w,http.StatusCreated,quote)
 }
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
 policy:=DevicePolicy{IncludedDevices:includedDeviceCount,MaxDevices:maximumDeviceCount,ExtraDeviceMonthlyKopecks:extraDeviceMonthlyKopecks}
 if reader,ok:=a.store.(interface{DevicePolicyForToken(string)(DevicePolicy,error)});ok{
  policy,e=reader.DevicePolicyForToken(token)
  if e!=nil{writeError(w,http.StatusInternalServerError,"could not load device policy");return}
 }
 writeJSON(w,http.StatusOK,map[string]any{"devices":devices,"included_devices":policy.IncludedDevices,"max_devices":policy.MaxDevices,"extra_device_monthly_kopecks":policy.ExtraDeviceMonthlyKopecks})
}
func(a *API)registerDevice(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r);if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 store,ok:=a.store.(DeviceStore);if !ok{writeError(w,http.StatusNotImplemented,"device management requires PostgreSQL storage");return}
 var in struct{DeviceKey string `json:"device_key"`;DisplayName string `json:"display_name"`;Platform string `json:"platform"`}
 if decodeBody(w,r,&in)!=nil{writeError(w,http.StatusBadRequest,"invalid request");return}
 d,e:=store.RegisterDevice(token,in.DeviceKey,in.DisplayName,in.Platform)
 if errors.Is(e,ErrSubscriptionPastDue){
  writeJSON(w,http.StatusPaymentRequired,map[string]any{"code":"subscription_past_due","message":"settle the outstanding subscription invoice before adding devices"});return
 }
 if errors.Is(e,ErrDevicePaymentRequired){
  fee:=extraDeviceMonthlyKopecks
  if reader,ok:=a.store.(interface{DevicePolicyForToken(string)(DevicePolicy,error)});ok{if policy,err:=reader.DevicePolicyForToken(token);err==nil{fee=policy.ExtraDeviceMonthlyKopecks}}
  writeJSON(w,http.StatusPaymentRequired,map[string]any{"code":"insufficient_balance","message":"additional device requires a balance top-up","monthly_price_kopecks":fee});return
 }
 if errors.Is(e,ErrDeviceLimitReached){
  limit:=maximumDeviceCount
  if reader,ok:=a.store.(interface{DevicePolicyForToken(string)(DevicePolicy,error)});ok{if policy,err:=reader.DevicePolicyForToken(token);err==nil{limit=policy.MaxDevices}}
  writeJSON(w,http.StatusConflict,map[string]any{"code":"device_limit_reached","message":"plan device limit reached","max_devices":limit});return
 }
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
