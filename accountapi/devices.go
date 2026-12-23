package accountapi

import (
 "crypto/sha256"
 "database/sql"
 "errors"
 "fmt"
 "strings"
 "time"
)

var (
 ErrDevicePaymentRequired = errors.New("additional device requires billing")
 ErrSubscriptionPastDue = errors.New("subscription invoice is past due")
 ErrDeviceLimitReached = errors.New("plan device limit reached")
 ErrDeviceNotFound = errors.New("device not found")
)

const (
 includedDeviceCount = 5
 maximumDeviceCount = 100
 extraDeviceMonthlyKopecks int64 = 2000
)

type DevicePolicy struct {
 IncludedDevices int `json:"included_devices"`
 MaxDevices int `json:"max_devices"`
 ExtraDeviceMonthlyKopecks int64 `json:"extra_device_monthly_kopecks"`
 BillingMode string `json:"-"`
 SubscriptionStatus string `json:"-"`
 SubscriptionID string `json:"-"`
 PlanVersionID string `json:"-"`
 SubscriptionEndsAt *time.Time `json:"-"`
}

func validateDevicePolicy(p DevicePolicy) error {
 if p.IncludedDevices < 1 || p.IncludedDevices > maximumDeviceCount ||
  p.MaxDevices < p.IncludedDevices || p.MaxDevices > maximumDeviceCount ||
  p.ExtraDeviceMonthlyKopecks < 0 {
  return errors.New("stored plan device policy is outside supported limits")
 }
 return nil
}

type devicePolicyQueryer interface {
 QueryRow(query string,args ...any) *sql.Row
}

const devicePolicySQL = `SELECT
 COALESCE(active_sub.included_devices_snapshot,p.included_devices,5),
 COALESCE(active_sub.max_devices_snapshot,p.max_devices,100),
 COALESCE(active_sub.extra_device_price_snapshot_kopecks,p.extra_device_monthly_kopecks,2000),
 COALESCE(active_sub.billing_mode,'legacy'),COALESCE(active_sub.status,''),COALESCE(active_sub.subscription_id,''),COALESCE(active_sub.plan_version_id,''),active_sub.ends_at
 FROM accounts a
 LEFT JOIN LATERAL (
  SELECT s.id::text AS subscription_id,s.plan_id,s.billing_mode,s.status,s.plan_version_id::text AS plan_version_id,
   s.ends_at,s.included_devices_snapshot,s.max_devices_snapshot,s.extra_device_price_snapshot_kopecks FROM subscriptions s
  WHERE s.account_id=a.id AND s.status IN ('trial','active','past_due','cancelled')
   AND (s.status IN ('past_due','trial') OR s.ends_at IS NULL OR s.ends_at>now())
  ORDER BY s.starts_at DESC,s.created_at DESC LIMIT 1
 ) active_sub ON TRUE
 LEFT JOIN plans p ON p.id=active_sub.plan_id
 WHERE a.id=$1::uuid`

func loadDevicePolicy(q devicePolicyQueryer,accountID string)(DevicePolicy,error){
 p:=DevicePolicy{}
 var endsAt sql.NullTime
 if err:=q.QueryRow(devicePolicySQL,accountID).Scan(&p.IncludedDevices,&p.MaxDevices,&p.ExtraDeviceMonthlyKopecks,&p.BillingMode,&p.SubscriptionStatus,&p.SubscriptionID,&p.PlanVersionID,&endsAt);err!=nil{return DevicePolicy{},fmt.Errorf("load plan device policy: %w",err)}
 if endsAt.Valid{v:=endsAt.Time;p.SubscriptionEndsAt=&v}
 if err:=validateDevicePolicy(p);err!=nil{return DevicePolicy{},err}
 return p,nil
}

func (s *PostgresStore) DevicePolicyForToken(token string)(DevicePolicy,error){
 hash:=sha256.Sum256([]byte(token))
 p:=DevicePolicy{}
 var endsAt sql.NullTime
 err:=s.db.QueryRow(`SELECT COALESCE(active_sub.included_devices_snapshot,p.included_devices,5),COALESCE(active_sub.max_devices_snapshot,p.max_devices,100),COALESCE(active_sub.extra_device_price_snapshot_kopecks,p.extra_device_monthly_kopecks,2000),
 COALESCE(active_sub.billing_mode,'legacy'),COALESCE(active_sub.status,''),COALESCE(active_sub.subscription_id,''),COALESCE(active_sub.plan_version_id,''),active_sub.ends_at
 FROM account_sessions x JOIN accounts a ON a.id=x.account_id
 LEFT JOIN LATERAL (SELECT sub.id::text AS subscription_id,sub.plan_id,sub.billing_mode,sub.status,sub.plan_version_id::text AS plan_version_id,
  sub.ends_at,sub.included_devices_snapshot,sub.max_devices_snapshot,sub.extra_device_price_snapshot_kopecks FROM subscriptions sub
  WHERE sub.account_id=a.id AND sub.status IN ('trial','active','past_due','cancelled')
   AND (sub.status IN ('past_due','trial') OR sub.ends_at IS NULL OR sub.ends_at>now())
  ORDER BY sub.starts_at DESC,sub.created_at DESC LIMIT 1) active_sub ON TRUE
 LEFT JOIN plans p ON p.id=active_sub.plan_id
 WHERE x.token_hash=$1 AND x.revoked_at IS NULL AND x.expires_at>now() AND a.is_active=TRUE`,hash[:]).Scan(&p.IncludedDevices,&p.MaxDevices,&p.ExtraDeviceMonthlyKopecks,&p.BillingMode,&p.SubscriptionStatus,&p.SubscriptionID,&p.PlanVersionID,&endsAt)
 if err!=nil{return DevicePolicy{},errors.New("invalid or expired session")}
 if endsAt.Valid{v:=endsAt.Time;p.SubscriptionEndsAt=&v}
 if err=validateDevicePolicy(p);err!=nil{return DevicePolicy{},err}
 return p,nil
}

type Device struct {
 ID string `json:"id"`
 DisplayName string `json:"display_name"`
 Platform string `json:"platform"`
 CreatedAt time.Time `json:"created_at"`
 LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
 BillingStatus string `json:"billing_status"`
 BillingPeriodEndsAt *time.Time `json:"billing_period_ends_at,omitempty"`
}

type DeviceStore interface {
 ListDevices(token string) ([]Device, error)
 RegisterDevice(token, deviceKey, displayName, platform string) (Device, error)
 RevokeDevice(token, deviceID string) error
}

func validDeviceInput(deviceKey, displayName, platform string) error {
 if len(deviceKey)<16||len(deviceKey)>128{return errors.New("device_key must contain 16-128 characters")}
 if strings.TrimSpace(displayName)==""||len(displayName)>64{return errors.New("display_name must contain 1-64 characters")}
 switch platform {case "android","windows","ios","other":default:return errors.New("platform must be android, windows, ios or other")}
 return nil
}

func(s *PostgresStore)ListDevices(token string)([]Device,error){
 hash:=sha256.Sum256([]byte(token))
 rows,e:=s.db.Query(`SELECT d.id::text,d.display_name,d.platform,d.created_at,d.last_seen_at,d.billing_status,d.billing_period_ends_at
 FROM account_devices d WHERE d.revoked_at IS NULL AND EXISTS(
 SELECT 1 FROM account_sessions x JOIN accounts a ON a.id=x.account_id
 WHERE x.account_id=d.account_id AND x.token_hash=$1 AND x.revoked_at IS NULL AND x.expires_at>now() AND a.is_active=TRUE)
 ORDER BY d.created_at ASC`,hash[:])
 if e!=nil{return nil,fmt.Errorf("list account devices: %w",e)}
 defer rows.Close()
 result:=make([]Device,0)
 for rows.Next(){var d Device;var lastSeen,periodEnd sql.NullTime
  if e:=rows.Scan(&d.ID,&d.DisplayName,&d.Platform,&d.CreatedAt,&lastSeen,&d.BillingStatus,&periodEnd);e!=nil{return nil,fmt.Errorf("read account device: %w",e)}
  if lastSeen.Valid{d.LastSeenAt=&lastSeen.Time};if periodEnd.Valid{d.BillingPeriodEndsAt=&periodEnd.Time}
  result=append(result,d)
 }
 if e:=rows.Err();e!=nil{return nil,fmt.Errorf("iterate account devices: %w",e)}
 return result,nil
}

func(s *PostgresStore)RegisterDevice(token,deviceKey,displayName,platform string)(Device,error){
 if e:=validDeviceInput(deviceKey,displayName,platform);e!=nil{return Device{},e}
 sessionHash:=sha256.Sum256([]byte(token));deviceHash:=sha256.Sum256([]byte(deviceKey))
 tx,e:=s.db.Begin();if e!=nil{return Device{},fmt.Errorf("begin device registration: %w",e)};defer tx.Rollback()
 var accountID string
 e=tx.QueryRow(`SELECT a.id::text FROM account_sessions x JOIN accounts a ON a.id=x.account_id
 WHERE x.token_hash=$1 AND x.revoked_at IS NULL AND x.expires_at>now() AND a.is_active=TRUE FOR UPDATE OF a`,sessionHash[:]).Scan(&accountID)
 if e!=nil{return Device{},errors.New("invalid or expired session")}

 var d Device;var lastSeen,revokedAt,periodEnd sql.NullTime
 e=tx.QueryRow(`SELECT id::text,display_name,platform,created_at,last_seen_at,revoked_at,billing_period_ends_at,billing_status
 FROM account_devices WHERE account_id=$1::uuid AND device_key_hash=$2`,accountID,deviceHash[:]).Scan(
 &d.ID,&d.DisplayName,&d.Platform,&d.CreatedAt,&lastSeen,&revokedAt,&periodEnd,&d.BillingStatus)
 found:=e==nil
 if e!=nil&&!errors.Is(e,sql.ErrNoRows){return Device{},fmt.Errorf("find existing device: %w",e)}
 if found&&!revokedAt.Valid{
  e=tx.QueryRow(`UPDATE account_devices SET display_name=$1,platform=$2,last_seen_at=now()
   WHERE id=$3::uuid RETURNING last_seen_at,billing_status,billing_period_ends_at`,
   strings.TrimSpace(displayName),platform,d.ID).Scan(&lastSeen,&d.BillingStatus,&periodEnd)
  if e!=nil{return Device{},fmt.Errorf("refresh existing device: %w",e)}
  d.DisplayName,d.Platform=strings.TrimSpace(displayName),platform
  if lastSeen.Valid{d.LastSeenAt=&lastSeen.Time};if periodEnd.Valid{d.BillingPeriodEndsAt=&periodEnd.Time}
  if e=tx.Commit();e!=nil{return Device{},fmt.Errorf("commit device refresh: %w",e)}
  return d,nil
 }
 var activeCount int
 if e=tx.QueryRow(`SELECT COUNT(*) FROM account_devices WHERE account_id=$1::uuid AND revoked_at IS NULL`,accountID).Scan(&activeCount);e!=nil{return Device{},fmt.Errorf("count active devices: %w",e)}
 policy,e:=loadDevicePolicy(tx,accountID)
 if e!=nil{return Device{},e}
 if policy.BillingMode=="invoice"&&policy.SubscriptionStatus=="past_due"{return Device{},ErrSubscriptionPastDue}
 if activeCount>=policy.MaxDevices{return Device{},ErrDeviceLimitReached}
 paid:=activeCount>=policy.IncludedDevices
 if paid && policy.ExtraDeviceMonthlyKopecks>0{
  var balance int64
  if e=tx.QueryRow(`SELECT COALESCE(SUM(amount_kopecks),0) FROM account_ledger WHERE account_id=$1::uuid`,accountID).Scan(&balance);e!=nil{return Device{},fmt.Errorf("load account balance: %w",e)}
  if balance<policy.ExtraDeviceMonthlyKopecks{return Device{},ErrDevicePaymentRequired}
 }
 if !found{d.ID,e=newUUID();if e!=nil{return Device{},e}}
 if paid{
  e=tx.QueryRow(`INSERT INTO account_devices(id,account_id,device_key_hash,display_name,platform,last_seen_at,billing_period_ends_at,billing_status)
  VALUES($1::uuid,$2::uuid,$3,$4,$5,now(),CASE WHEN $6='invoice' THEN NULL ELSE now()+interval '1 month' END,'active')
  ON CONFLICT(account_id,device_key_hash) DO UPDATE SET display_name=EXCLUDED.display_name,platform=EXCLUDED.platform,
   last_seen_at=now(),revoked_at=NULL,billing_period_ends_at=EXCLUDED.billing_period_ends_at,billing_status='active'
  RETURNING id::text,display_name,platform,created_at,last_seen_at,billing_period_ends_at,billing_status`,
  d.ID,accountID,deviceHash[:],strings.TrimSpace(displayName),platform,policy.BillingMode).Scan(&d.ID,&d.DisplayName,&d.Platform,&d.CreatedAt,&lastSeen,&periodEnd,&d.BillingStatus)
 }else if found{
  e=tx.QueryRow(`UPDATE account_devices SET display_name=$1,platform=$2,last_seen_at=now(),revoked_at=NULL,
   billing_period_ends_at=NULL,billing_status='active' WHERE id=$3::uuid
   RETURNING id::text,display_name,platform,created_at,last_seen_at,billing_period_ends_at,billing_status`,
   strings.TrimSpace(displayName),platform,d.ID).Scan(&d.ID,&d.DisplayName,&d.Platform,&d.CreatedAt,&lastSeen,&periodEnd,&d.BillingStatus)
 }else{
  e=tx.QueryRow(`INSERT INTO account_devices(id,account_id,device_key_hash,display_name,platform,last_seen_at,billing_status)
   VALUES($1::uuid,$2::uuid,$3,$4,$5,now(),'active')
   RETURNING id::text,display_name,platform,created_at,last_seen_at,billing_status`,
   d.ID,accountID,deviceHash[:],strings.TrimSpace(displayName),platform).Scan(&d.ID,&d.DisplayName,&d.Platform,&d.CreatedAt,&lastSeen,&d.BillingStatus)
 }
 if e!=nil{return Device{},fmt.Errorf("activate account device: %w",e)}
 if paid && policy.ExtraDeviceMonthlyKopecks>0{
  if policy.BillingMode=="invoice"{
   if e=createDeviceAddonInvoice(tx,accountID,d.ID,policy);e!=nil{return Device{},e}
  }else{
   activationID,e:=newUUID();if e!=nil{return Device{},e}
   _,e=tx.Exec(`INSERT INTO account_ledger(id,account_id,entry_type,amount_kopecks,currency,reference_type,reference_id,description)
    VALUES($1::uuid,$2::uuid,'extra_device_charge',$3,'RUB','device_activation',$4,'Additional device first month')`,
    activationID,accountID,-policy.ExtraDeviceMonthlyKopecks,d.ID+":"+activationID)
   if e!=nil{return Device{},fmt.Errorf("charge first device month: %w",e)}
  }
 }
 if lastSeen.Valid{d.LastSeenAt=&lastSeen.Time};if periodEnd.Valid{d.BillingPeriodEndsAt=&periodEnd.Time}
 if e=tx.Commit();e!=nil{return Device{},fmt.Errorf("commit device activation: %w",e)}
 return d,nil
}

func(s *PostgresStore)RevokeDevice(token,deviceID string)error{
 hash:=sha256.Sum256([]byte(token))
 result,e:=s.db.Exec(`UPDATE account_devices d SET revoked_at=now()
 FROM account_sessions x JOIN accounts a ON a.id=x.account_id
 WHERE d.account_id=x.account_id AND d.id=$1::uuid AND x.token_hash=$2
 AND x.revoked_at IS NULL AND x.expires_at>now() AND a.is_active=TRUE AND d.revoked_at IS NULL`,deviceID,hash[:])
 if e!=nil{return fmt.Errorf("revoke account device: %w",e)}
 n,e:=result.RowsAffected();if e!=nil{return fmt.Errorf("check revoked device: %w",e)}
 if n!=1{return ErrDeviceNotFound};return nil
}
