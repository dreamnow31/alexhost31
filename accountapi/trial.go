package accountapi

import (
 "crypto/sha256"
 "database/sql"
 "encoding/json"
 "errors"
 "fmt"
 "net/http"
 "time"
 "strings"
)

var (
 ErrTrialDisabled = errors.New("trial is disabled")
 ErrTrialAlreadyGranted = errors.New("trial already granted")
 ErrTrialPlanUnavailable = errors.New("trial plan unavailable")
 ErrTrialSessionInvalid = errors.New("invalid or expired account session")
 ErrTrialSubscriptionActive = errors.New("account already has an active subscription")
)

type TrialGrant struct {
 SubscriptionID string `json:"subscription_id"`
 PlanID string `json:"plan_id"`
 Status string `json:"status"`
 GrantedAt time.Time `json:"granted_at"`
 EndsAt time.Time `json:"ends_at"`
 DeviceLimit int `json:"device_limit"`
}

type TrialStore interface {
 GrantTrial(token,planID string)(TrialGrant,error)
}

func (s *PostgresStore) GrantTrial(token,planID string)(TrialGrant,error) {
 if len(planID)<2||len(planID)>64||!planIDPattern.MatchString(planID) { return TrialGrant{},errors.New("invalid plan id") }
 sessionHash:=sha256.Sum256([]byte(token))
 tx,err:=s.db.Begin()
 if err!=nil{return TrialGrant{},fmt.Errorf("begin trial grant: %w",err)}
 defer tx.Rollback()

 var accountID string
 err=tx.QueryRow(`SELECT a.id::text FROM account_sessions x JOIN accounts a ON a.id=x.account_id
 WHERE x.token_hash=$1 AND x.revoked_at IS NULL AND x.expires_at>now() AND a.is_active=TRUE
 FOR UPDATE OF a`,sessionHash[:]).Scan(&accountID)
 if errors.Is(err,sql.ErrNoRows){return TrialGrant{},ErrTrialSessionInvalid}
 if err!=nil{return TrialGrant{},fmt.Errorf("validate trial account session: %w",err)}

 var policyJSON []byte
 var policyVersion int64
 err=tx.QueryRow(`SELECT value,version FROM billing_settings WHERE key='trial_policy' FOR SHARE`).Scan(&policyJSON,&policyVersion)
 if err!=nil{return TrialGrant{},fmt.Errorf("load trial policy: %w",err)}
 var policy TrialPolicy
 if err=json.Unmarshal(policyJSON,&policy);err!=nil{return TrialGrant{},fmt.Errorf("decode trial policy: %w",err)}
 if !policy.Enabled{return TrialGrant{},ErrTrialDisabled}
 if policy.DurationDays<1||policy.DurationDays>90||policy.DeviceLimit<1||policy.DeviceLimit>maximumDeviceCount{return TrialGrant{},errors.New("stored trial policy outside supported limits")}

 var maxDevices int
 err=tx.QueryRow(`SELECT max_devices FROM plans WHERE id=$1 AND is_active=TRUE AND is_public=TRUE AND archived_at IS NULL FOR SHARE`,planID).Scan(&maxDevices)
 if errors.Is(err,sql.ErrNoRows){return TrialGrant{},ErrTrialPlanUnavailable}
 if err!=nil{return TrialGrant{},fmt.Errorf("load trial plan: %w",err)}
 deviceLimit:=policy.DeviceLimit
 if deviceLimit>maxDevices{deviceLimit=maxDevices}

 var already bool
 if err=tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM trial_grants WHERE account_id=$1::uuid)`,accountID).Scan(&already);err!=nil{return TrialGrant{},fmt.Errorf("check existing trial grant: %w",err)}
 if already{return TrialGrant{},ErrTrialAlreadyGranted}

 var active bool
 if err=tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM subscriptions WHERE account_id=$1::uuid AND status IN ('trial','active','past_due'))`,accountID).Scan(&active);err!=nil{return TrialGrant{},fmt.Errorf("check active subscription: %w",err)}
 if active{return TrialGrant{},ErrTrialSubscriptionActive}

 subscriptionID,err:=newUUID()
 if err!=nil{return TrialGrant{},err}
 var result TrialGrant
 err=tx.QueryRow(`INSERT INTO subscriptions(id,account_id,plan_id,status,starts_at,ends_at,device_limit_snapshot)
 VALUES($1::uuid,$2::uuid,$3,'trial',now(),now()+($4 * interval '1 day'),$5)
 RETURNING id::text,plan_id,status,starts_at,ends_at,device_limit_snapshot`,
 subscriptionID,accountID,planID,policy.DurationDays,deviceLimit).Scan(
 &result.SubscriptionID,&result.PlanID,&result.Status,&result.GrantedAt,&result.EndsAt,&result.DeviceLimit)
 if err!=nil{return TrialGrant{},fmt.Errorf("create trial subscription: %w",err)}

 _,err=tx.Exec(`INSERT INTO trial_grants(account_id,subscription_id,ends_at,policy_version,device_limit,granted_by)
 VALUES($1::uuid,$2::uuid,$3,$4,$5,'account')`,accountID,result.SubscriptionID,result.EndsAt,policyVersion,deviceLimit)
 if err!=nil{
  // Unique account_id is the final concurrency guard if two independent sessions
  // race before taking the account row lock.
  return TrialGrant{},fmt.Errorf("record one-time trial grant: %w",err)
 }
 auditID,err:=newUUID()
 if err!=nil{return TrialGrant{},err}
 _,err=tx.Exec(`INSERT INTO account_audit_events(id,account_id,actor_type,actor_id,event_type,event_data)
 VALUES($1::uuid,$2::uuid,'account',$2::text,'trial.granted',jsonb_build_object(
 'subscription_id',$3::text,'plan_id',$4::text,'policy_version',$5::bigint,'device_limit',$6::int,'ends_at',$7::timestamptz))`,
 auditID,accountID,result.SubscriptionID,result.PlanID,policyVersion,deviceLimit,result.EndsAt)
 if err!=nil{return TrialGrant{},fmt.Errorf("write trial grant audit event: %w",err)}
 if err=tx.Commit();err!=nil{return TrialGrant{},fmt.Errorf("commit trial grant: %w",err)}
 return result,nil
}

func(a *API)grantTrial(w http.ResponseWriter,r *http.Request){
 token,ok:=bearerToken(r)
 if !ok{writeError(w,http.StatusUnauthorized,"authentication required");return}
 var in struct{PlanID string `json:"plan_id"`}
 if decodeBody(w,r,&in)!=nil||strings.TrimSpace(in.PlanID)==""{
  writeError(w,http.StatusBadRequest,"plan_id is required");return
 }
 store,ok:=a.store.(TrialStore)
 if !ok{writeError(w,http.StatusNotImplemented,"trial grants require PostgreSQL storage");return}
 grant,err:=store.GrantTrial(token,in.PlanID)
 switch {
 case errors.Is(err,ErrTrialSessionInvalid):
  writeError(w,http.StatusUnauthorized,"session expired or revoked");return
 case errors.Is(err,ErrTrialDisabled):
  writeError(w,http.StatusConflict,"trial is currently disabled");return
 case errors.Is(err,ErrTrialAlreadyGranted):
  writeError(w,http.StatusConflict,"trial has already been used for this account");return
 case errors.Is(err,ErrTrialPlanUnavailable):
  writeError(w,http.StatusNotFound,"selected plan is not available for trial");return
 case errors.Is(err,ErrTrialSubscriptionActive):
  writeError(w,http.StatusConflict,"account already has an active subscription");return
 case err!=nil:
  if strings.Contains(err.Error(),"invalid plan id"){writeError(w,http.StatusBadRequest,"invalid plan id")}else{writeError(w,http.StatusInternalServerError,"could not grant trial")}
  return
 }
 writeJSON(w,http.StatusCreated,grant)
}
