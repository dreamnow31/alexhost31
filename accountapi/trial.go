package accountapi

import (
 "context"
 "crypto/sha256"
 "database/sql"
 "encoding/json"
 "errors"
 "fmt"
 "strings"
 "time"
)

var (
 ErrTrialInvalidSession = errors.New("invalid or expired account session")
 ErrTrialUnavailable = errors.New("trial is not currently available")
 ErrTrialAlreadyGranted = errors.New("trial was already granted to this account")
 ErrTrialActiveSubscription = errors.New("account already has an active subscription")
)

type TrialGrant struct {
 SubscriptionID string `json:"subscription_id"`
 PlanID string `json:"plan_id"`
 PlanName string `json:"plan_name"`
 Status string `json:"status"`
 GrantedAt time.Time `json:"granted_at"`
 StartsAt time.Time `json:"starts_at"`
 EndsAt time.Time `json:"ends_at"`
 DeviceLimit int `json:"device_limit"`
 AutoRenew bool `json:"auto_renew"`
 PolicyVersion int64 `json:"policy_version"`
 AlreadyGranted bool `json:"already_granted"`
}

type TrialGrantStore interface {
 CreateTrialGrant(token string)(TrialGrant,error)
}

func (s *PostgresStore) CreateTrialGrant(token string)(TrialGrant,error){
 tokenHash:=sha256.Sum256([]byte(token))
 tx,err:=s.db.Begin();if err!=nil{return TrialGrant{},fmt.Errorf("begin trial grant: %w",err)}
 defer tx.Rollback()
 var accountID string
 err=tx.QueryRow(`SELECT a.id::text FROM account_sessions x JOIN accounts a ON a.id=x.account_id
 WHERE x.token_hash=$1 AND x.revoked_at IS NULL AND x.expires_at>now() AND a.is_active=TRUE
 FOR UPDATE OF a`,tokenHash[:]).Scan(&accountID)
 if err!=nil{return TrialGrant{},ErrTrialInvalidSession}

 existing,err:=loadExistingTrialGrant(tx,accountID)
 if err==nil{existing.AlreadyGranted=true;return existing,nil}
 if !errors.Is(err,sql.ErrNoRows){return TrialGrant{},fmt.Errorf("load existing trial grant: %w",err)}

 var raw []byte
 var policyVersion int64
 err=tx.QueryRow(`SELECT value,version FROM billing_settings WHERE key='trial_policy'`).Scan(&raw,&policyVersion)
 if err!=nil{return TrialGrant{},ErrTrialUnavailable}
 var policy TrialPolicy
 if err=json.Unmarshal(raw,&policy);err!=nil{return TrialGrant{},fmt.Errorf("decode trial policy: %w",err)}
 if !policy.Enabled||policy.PlanID==""||policy.DurationDays<1||policy.DurationDays>90||policy.DeviceLimit<1||policy.DeviceLimit>maximumDeviceCount{return TrialGrant{},ErrTrialUnavailable}

 var active bool
 err=tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM subscriptions WHERE account_id=$1::uuid
 AND status IN ('trial','active','past_due','cancelled')
 AND (status='past_due' OR ends_at IS NULL OR ends_at>now()))`,accountID).Scan(&active)
 if err!=nil{return TrialGrant{},fmt.Errorf("check existing subscription: %w",err)}
 if active{return TrialGrant{},ErrTrialActiveSubscription}

 var planName,planVersionID string
 var maxDevices,planVersion int
 var monthlyPrice int64
 var priceOnRequest bool
 err=tx.QueryRow(`SELECT p.name,p.max_devices,pv.id::text,pv.version,pv.monthly_price_kopecks,pv.price_on_request
 FROM plans p JOIN plan_versions pv ON pv.plan_id=p.id AND pv.version=p.version
 WHERE p.id=$1 AND p.is_active=TRUE AND p.archived_at IS NULL`,policy.PlanID).Scan(
 &planName,&maxDevices,&planVersionID,&planVersion,&monthlyPrice,&priceOnRequest)
 if errors.Is(err,sql.ErrNoRows){return TrialGrant{},ErrTrialPlanUnavailable}
 if err!=nil{return TrialGrant{},fmt.Errorf("load trial plan: %w",err)}
 if policy.DeviceLimit>maxDevices||(policy.AutoRenew&&(priceOnRequest||monthlyPrice<=0)){return TrialGrant{},ErrTrialUnavailable}

 now:=time.Now().UTC()
 ends:=now.Add(time.Duration(policy.DurationDays)*24*time.Hour)
 subscriptionID,err:=newUUID();if err!=nil{return TrialGrant{},err}
 priceSnapshot:=int64(0)
 if policy.AutoRenew{priceSnapshot=monthlyPrice}
 _,err=tx.Exec(`INSERT INTO subscriptions(
 id,account_id,plan_id,status,starts_at,ends_at,traffic_quota_bytes,auto_renew,billing_mode,
 plan_version_id,price_snapshot_kopecks,included_devices_snapshot,max_devices_snapshot,
 extra_device_price_snapshot_kopecks,billing_interval_snapshot,updated_at)
 VALUES($1::uuid,$2::uuid,$3,'trial',$4,$5,NULL,$6,'invoice',$7::uuid,$8,$9,$9,0,'month',now())`,
 subscriptionID,accountID,policy.PlanID,now,ends,policy.AutoRenew,planVersionID,priceSnapshot,policy.DeviceLimit)
 if err!=nil{return TrialGrant{},fmt.Errorf("create trial subscription: %w",err)}

 _,err=tx.Exec(`INSERT INTO trial_grants(account_id,subscription_id,granted_at,ends_at,policy_version,granted_by)
 VALUES($1::uuid,$2::uuid,$3,$4,$5,'account')`,accountID,subscriptionID,now,ends,policyVersion)
 if err!=nil{
  if stringsContainsUnique(err.Error()){return TrialGrant{},ErrTrialAlreadyGranted}
  return TrialGrant{},fmt.Errorf("record trial grant: %w",err)
 }
 auditID,err:=newUUID();if err!=nil{return TrialGrant{},err}
 details,_:=json.Marshal(map[string]any{"subscription_id":subscriptionID,"plan_id":policy.PlanID,"plan_version":planVersion,"duration_days":policy.DurationDays,"device_limit":policy.DeviceLimit,"auto_renew":policy.AutoRenew,"policy_version":policyVersion})
 _,err=tx.Exec(`INSERT INTO account_audit_events(id,account_id,actor_type,actor_id,event_type,event_data)
 VALUES($1::uuid,$2::uuid,'account',$3,'trial.granted',$4::jsonb)`,auditID,accountID,accountID,string(details))
 if err!=nil{return TrialGrant{},fmt.Errorf("audit trial grant: %w",err)}
 if err=tx.Commit();err!=nil{return TrialGrant{},fmt.Errorf("commit trial grant: %w",err)}
 return TrialGrant{SubscriptionID:subscriptionID,PlanID:policy.PlanID,PlanName:planName,Status:"trial",GrantedAt:now,StartsAt:now,EndsAt:ends,DeviceLimit:policy.DeviceLimit,AutoRenew:policy.AutoRenew,PolicyVersion:policyVersion},nil
}

func loadExistingTrialGrant(tx *sql.Tx,accountID string)(TrialGrant,error){
 var grant TrialGrant
 err:=tx.QueryRow(`SELECT s.id::text,s.plan_id,p.name,s.status,t.granted_at,s.starts_at,s.ends_at,
 COALESCE(s.max_devices_snapshot,1),s.auto_renew,t.policy_version
 FROM trial_grants t JOIN subscriptions s ON s.id=t.subscription_id
 JOIN plans p ON p.id=s.plan_id WHERE t.account_id=$1::uuid`,accountID).Scan(
 &grant.SubscriptionID,&grant.PlanID,&grant.PlanName,&grant.Status,&grant.GrantedAt,&grant.StartsAt,&grant.EndsAt,
 &grant.DeviceLimit,&grant.AutoRenew,&grant.PolicyVersion)
 return grant,err
}

func stringsContainsUnique(message string)bool{
 return strings.Contains(message,"duplicate key")||strings.Contains(message,"unique constraint")
}

// ExpireTrials is a one-shot worker operation. Trials configured for explicit
// auto-renew are left to the billing worker; unpaid non-renewing trials expire.
func (s *PostgresStore) ExpireTrials(ctx context.Context,now time.Time)(int,error){
 var count int
 err:=s.db.QueryRowContext(ctx,`WITH expired AS (
  UPDATE subscriptions s SET status='expired',updated_at=$1
  FROM trial_grants g
  WHERE g.subscription_id=s.id AND s.status='trial' AND s.auto_renew=FALSE AND s.ends_at<=$1
  RETURNING s.id,s.account_id
 ), marked AS (
  UPDATE trial_grants g SET expired_at=COALESCE(g.expired_at,$1)
  FROM expired e WHERE g.subscription_id=e.id
  RETURNING g.subscription_id
 ), audited AS (
  INSERT INTO account_audit_events(id,account_id,actor_type,actor_id,event_type,event_data)
  SELECT gen_random_uuid(),e.account_id,'system','trial-expiry-worker','trial.expired',
   jsonb_build_object('subscription_id',e.id::text)
  FROM expired e RETURNING id
 )
 SELECT COUNT(*) FROM expired`,now.UTC()).Scan(&count)
 if err!=nil{return 0,fmt.Errorf("expire trial subscriptions: %w",err)}
 return count,nil
}
