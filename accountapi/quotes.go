package accountapi

import (
 "crypto/sha256"
 "database/sql"
 "encoding/json"
 "errors"
 "fmt"
 "math"
 "strings"
 "time"
)

var (
 ErrQuoteInvalidSession = errors.New("invalid or expired account session")
 ErrQuotePlanUnavailable = errors.New("plan is not available")
 ErrQuotePriceOnRequest = errors.New("plan requires a custom quote")
 ErrQuoteDeviceLimit = errors.New("current device count exceeds plan limit")
 ErrQuoteIdempotencyConflict = errors.New("idempotency key was already used with a different request")
 ErrQuoteAmountOverflow = errors.New("quote amount exceeds supported range")
)

const billingQuoteTTL = 15*time.Minute

type BillingQuote struct {
 ID string `json:"id"`
 PlanID string `json:"plan_id"`
 PlanName string `json:"plan_name"`
 PlanVersion int `json:"plan_version"`
 PlanVersionID string `json:"plan_version_id"`
 DeviceCount int `json:"device_count"`
 IncludedDevices int `json:"included_devices"`
 PaidDeviceCount int `json:"paid_device_count"`
 PeriodCount int `json:"period_count"`
 Currency string `json:"currency"`
 PlanSubtotalKopecks int64 `json:"plan_subtotal_kopecks"`
 DeviceSubtotalKopecks int64 `json:"device_subtotal_kopecks"`
 DiscountKopecks int64 `json:"discount_kopecks"`
 TotalKopecks int64 `json:"total_kopecks"`
 ExpiresAt time.Time `json:"expires_at"`
}

type SubscriptionQuoteStore interface {
 CreateSubscriptionQuote(token,planID string,periodCount int,idempotencyKey string)(BillingQuote,error)
}

func checkedNonnegativeMul(a,b int64)(int64,bool){
 if a<0||b<0{return 0,false}
 if a==0||b==0{return 0,true}
 if a>math.MaxInt64/b{return 0,false}
 return a*b,true
}

func calculateQuoteAmounts(monthlyPrice,deviceFee int64,deviceCount,included,periodCount int)(planSubtotal,deviceSubtotal,total int64,paidDevices int,err error){
 if monthlyPrice<0||deviceFee<0||deviceCount<0||included<0||periodCount<1{return 0,0,0,0,ErrQuoteAmountOverflow}
 paidDevices=deviceCount-included;if paidDevices<0{paidDevices=0}
 planSubtotal,ok:=checkedNonnegativeMul(monthlyPrice,int64(periodCount));if !ok{return 0,0,0,0,ErrQuoteAmountOverflow}
 devicePeriods,ok:=checkedNonnegativeMul(int64(paidDevices),deviceFee);if !ok{return 0,0,0,0,ErrQuoteAmountOverflow}
 deviceSubtotal,ok=checkedNonnegativeMul(devicePeriods,int64(periodCount));if !ok{return 0,0,0,0,ErrQuoteAmountOverflow}
 if planSubtotal>math.MaxInt64-deviceSubtotal{return 0,0,0,0,ErrQuoteAmountOverflow}
 total=planSubtotal+deviceSubtotal
 return planSubtotal,deviceSubtotal,total,paidDevices,nil
}

func (s *PostgresStore) CreateSubscriptionQuote(token,planID string,periodCount int,idempotencyKey string)(BillingQuote,error){
 if !planIDPattern.MatchString(planID)||periodCount<1||periodCount>12{return BillingQuote{},errors.New("invalid plan or billing period")}
 idempotencyKey=strings.TrimSpace(idempotencyKey)
 if len(idempotencyKey)<8||len(idempotencyKey)>128{return BillingQuote{},errors.New("idempotency key must contain 8-128 characters")}
 payloadHash:=sha256.Sum256([]byte(fmt.Sprintf("%s:%d",planID,periodCount)))
 tokenHash:=sha256.Sum256([]byte(token))
 tx,err:=s.db.Begin();if err!=nil{return BillingQuote{},fmt.Errorf("begin subscription quote: %w",err)}
 defer tx.Rollback()
 var accountID string
 err=tx.QueryRow(`SELECT a.id::text FROM account_sessions x JOIN accounts a ON a.id=x.account_id
 WHERE x.token_hash=$1 AND x.revoked_at IS NULL AND x.expires_at>now() AND a.is_active=TRUE
 FOR UPDATE OF a`,tokenHash[:]).Scan(&accountID)
 if err!=nil{return BillingQuote{},ErrQuoteInvalidSession}

 var snapshot []byte
 var storedHash []byte
 err=tx.QueryRow(`SELECT quote_snapshot,payload_sha256 FROM billing_quotes WHERE account_id=$1::uuid AND idempotency_key=$2`,accountID,idempotencyKey).Scan(&snapshot,&storedHash)
 if err==nil{
  if !equalBytes(storedHash,payloadHash[:]){return BillingQuote{},ErrQuoteIdempotencyConflict}
  var quote BillingQuote
  if err=json.Unmarshal(snapshot,&quote);err!=nil{return BillingQuote{},fmt.Errorf("decode existing quote: %w",err)}
  return quote,nil
 }
 if !errors.Is(err,sql.ErrNoRows){return BillingQuote{},fmt.Errorf("check quote idempotency: %w",err)}

 var plan BillingQuote
 var monthlyPrice,deviceFee int64
 var priceOnRequest bool
 var maxDevices int
 err=tx.QueryRow(`SELECT p.id,p.name,pv.version,pv.id::text,pv.monthly_price_kopecks,
 pv.price_on_request,pv.included_devices,pv.max_devices,pv.extra_device_monthly_kopecks
 FROM plans p JOIN plan_versions pv ON pv.plan_id=p.id AND pv.version=p.version
 WHERE p.id=$1 AND p.is_public=TRUE AND p.is_active=TRUE AND p.archived_at IS NULL`,planID).Scan(
 &plan.PlanID,&plan.PlanName,&plan.PlanVersion,&plan.PlanVersionID,&monthlyPrice,&priceOnRequest,&plan.IncludedDevices,&maxDevices,&deviceFee)
 if errors.Is(err,sql.ErrNoRows){return BillingQuote{},ErrQuotePlanUnavailable}
 if err!=nil{return BillingQuote{},fmt.Errorf("load quote plan: %w",err)}
 if priceOnRequest{return BillingQuote{},ErrQuotePriceOnRequest}
 if err=tx.QueryRow(`SELECT COUNT(*) FROM account_devices WHERE account_id=$1::uuid AND revoked_at IS NULL`,accountID).Scan(&plan.DeviceCount);err!=nil{return BillingQuote{},fmt.Errorf("count devices for quote: %w",err)}
 if plan.DeviceCount>maxDevices{return BillingQuote{},ErrQuoteDeviceLimit}
 plan.PeriodCount=periodCount
 plan.Currency="RUB"
 plan.PlanSubtotalKopecks,plan.DeviceSubtotalKopecks,plan.TotalKopecks,plan.PaidDeviceCount,err=calculateQuoteAmounts(monthlyPrice,deviceFee,plan.DeviceCount,plan.IncludedDevices,periodCount)
 if err!=nil{return BillingQuote{},err}
 plan.ExpiresAt=time.Now().UTC().Add(billingQuoteTTL)
 raw,err:=json.Marshal(plan);if err!=nil{return BillingQuote{},fmt.Errorf("encode quote snapshot: %w",err)}
 plan.ID,err=newUUID();if err!=nil{return BillingQuote{},err}
 // Include the generated quote ID in the immutable snapshot returned to the caller.
 raw,err=json.Marshal(plan);if err!=nil{return BillingQuote{},fmt.Errorf("encode quote snapshot: %w",err)}
 _,err=tx.Exec(`INSERT INTO billing_quotes(id,account_id,plan_id,plan_version_id,device_count,period_count,
 plan_subtotal_kopecks,device_subtotal_kopecks,discount_kopecks,total_kopecks,payload_sha256,idempotency_key,quote_snapshot,expires_at)
 VALUES($1::uuid,$2::uuid,$3,$4::uuid,$5,$6,$7,$8,0,$9,$10,$11,$12::jsonb,$13)`,
 plan.ID,accountID,plan.PlanID,plan.PlanVersionID,plan.DeviceCount,periodCount,plan.PlanSubtotalKopecks,
 plan.DeviceSubtotalKopecks,plan.TotalKopecks,payloadHash[:],idempotencyKey,string(raw),plan.ExpiresAt)
 if err!=nil{return BillingQuote{},fmt.Errorf("save subscription quote: %w",err)}
 if err=tx.Commit();err!=nil{return BillingQuote{},fmt.Errorf("commit subscription quote: %w",err)}
 return plan,nil
}

func equalBytes(a,b []byte)bool{
 if len(a)!=len(b){return false}
 var diff byte
 for i:=range a{diff|=a[i]^b[i]}
 return diff==0
}
