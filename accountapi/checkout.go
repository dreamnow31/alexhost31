package accountapi

import (
 "crypto/sha256"
 "database/sql"
 "encoding/json"
 "errors"
 "fmt"
 "regexp"
 "strings"
 "time"
)

var (
 ErrCheckoutInvalidSession = errors.New("invalid or expired account session")
 ErrCheckoutQuoteNotFound = errors.New("quote not found")
 ErrCheckoutQuoteExpired = errors.New("quote expired")
 ErrCheckoutQuoteConsumed = errors.New("quote already consumed")
 ErrCheckoutQuoteStale = errors.New("quote no longer matches account state")
 ErrCheckoutActiveSubscription = errors.New("account already has an active subscription")
 ErrCheckoutIdempotencyConflict = errors.New("checkout idempotency key conflict")
)

var checkoutUUIDPattern=regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type InsufficientBalanceError struct{
 Required int64
 Available int64
}
func(e *InsufficientBalanceError)Error()string{return "insufficient account balance for checkout"}

type CheckoutResult struct{
 InvoiceID string `json:"invoice_id"`
 SubscriptionID string `json:"subscription_id"`
 PlanID string `json:"plan_id"`
 PlanName string `json:"plan_name"`
 PlanVersion int `json:"plan_version"`
 Status string `json:"status"`
 AmountKopecks int64 `json:"amount_kopecks"`
 Currency string `json:"currency"`
 PeriodStart time.Time `json:"period_start"`
 PeriodEnd time.Time `json:"period_end"`
 PeriodCount int `json:"period_count"`
 AutoRenew bool `json:"auto_renew"`
 AlreadyPurchased bool `json:"already_purchased"`
}

type SubscriptionCheckoutStore interface{
 CheckoutSubscription(token,quoteID,idempotencyKey string,autoRenew bool)(CheckoutResult,error)
}

func(s *PostgresStore)CheckoutSubscription(token,quoteID,idempotencyKey string,autoRenew bool)(CheckoutResult,error){
 if !checkoutUUIDPattern.MatchString(quoteID){return CheckoutResult{},ErrCheckoutQuoteNotFound}
 quoteID=strings.ToLower(quoteID)
 idempotencyKey=strings.TrimSpace(idempotencyKey)
 if len(idempotencyKey)<8||len(idempotencyKey)>128{return CheckoutResult{},errors.New("invalid idempotency key")}
 tokenHash:=sha256.Sum256([]byte(token))
 tx,err:=s.db.Begin();if err!=nil{return CheckoutResult{},fmt.Errorf("begin subscription checkout: %w",err)}
 defer tx.Rollback()
 var accountID string
 err=tx.QueryRow(`SELECT a.id::text FROM account_sessions x JOIN accounts a ON a.id=x.account_id
 WHERE x.token_hash=$1 AND x.revoked_at IS NULL AND x.expires_at>now() AND a.is_active=TRUE
 FOR UPDATE OF a`,tokenHash[:]).Scan(&accountID)
 if err!=nil{return CheckoutResult{},ErrCheckoutInvalidSession}

 var existingInvoice,existingSubscription,existingQuote,status string
 var existingAmount int64
 var existingStart,existingEnd time.Time
 err=tx.QueryRow(`SELECT id::text,COALESCE(subscription_id::text,''),COALESCE(quote_id::text,''),status,
 amount_kopecks,period_start,period_end FROM billing_invoices
 WHERE account_id=$1::uuid AND idempotency_key=$2 FOR UPDATE`,accountID,idempotencyKey).Scan(
 &existingInvoice,&existingSubscription,&existingQuote,&status,&existingAmount,&existingStart,&existingEnd)
 if err==nil{
  if existingQuote!=quoteID{return CheckoutResult{},ErrCheckoutIdempotencyConflict}
  if status!="paid"||existingSubscription==""{return CheckoutResult{},ErrCheckoutQuoteConsumed}
  var result CheckoutResult
  err=tx.QueryRow(`SELECT s.plan_id,p.name,pv.version,s.auto_renew FROM subscriptions s
   JOIN plans p ON p.id=s.plan_id JOIN plan_versions pv ON pv.id=s.plan_version_id
   WHERE s.id=$1::uuid`,existingSubscription).Scan(&result.PlanID,&result.PlanName,&result.PlanVersion,&result.AutoRenew)
  if err!=nil{return CheckoutResult{},fmt.Errorf("load idempotent checkout subscription: %w",err)}
  result.InvoiceID=existingInvoice;result.SubscriptionID=existingSubscription;result.Status=status
  result.AmountKopecks=existingAmount;result.Currency="RUB";result.PeriodStart=existingStart;result.PeriodEnd=existingEnd
  result.AlreadyPurchased=true
  var snapshot []byte
  if err=tx.QueryRow(`SELECT quote_snapshot FROM billing_quotes WHERE id=$1::uuid`,quoteID).Scan(&snapshot);err==nil{
   var q BillingQuote;if json.Unmarshal(snapshot,&q)==nil{result.PeriodCount=q.PeriodCount}
  }
  return result,nil
 }
 if !errors.Is(err,sql.ErrNoRows){return CheckoutResult{},fmt.Errorf("check checkout idempotency: %w",err)}

 var planID,versionID string
 var deviceCount,periodCount int
 var total,planSubtotal,deviceSubtotal int64
 var quoteRaw []byte
 var expiresAt time.Time
 var consumedAt sql.NullTime
 err=tx.QueryRow(`SELECT plan_id,plan_version_id::text,device_count,period_count,total_kopecks,
 plan_subtotal_kopecks,device_subtotal_kopecks,quote_snapshot,expires_at,consumed_at
 FROM billing_quotes WHERE id=$1::uuid AND account_id=$2::uuid FOR UPDATE`,quoteID,accountID).Scan(
 &planID,&versionID,&deviceCount,&periodCount,&total,&planSubtotal,&deviceSubtotal,&quoteRaw,&expiresAt,&consumedAt)
 if errors.Is(err,sql.ErrNoRows){return CheckoutResult{},ErrCheckoutQuoteNotFound}
 if err!=nil{return CheckoutResult{},fmt.Errorf("load checkout quote: %w",err)}
 if consumedAt.Valid{return CheckoutResult{},ErrCheckoutQuoteConsumed}
 if !expiresAt.After(time.Now().UTC()){return CheckoutResult{},ErrCheckoutQuoteExpired}
 var quote BillingQuote
 if err=json.Unmarshal(quoteRaw,&quote);err!=nil{return CheckoutResult{},fmt.Errorf("decode checkout quote: %w",err)}
 if quote.PlanID!=planID||quote.PlanVersionID!=versionID||quote.PeriodCount!=periodCount||quote.TotalKopecks!=total{return CheckoutResult{},ErrCheckoutQuoteStale}

 var currentDevices int
 if err=tx.QueryRow(`SELECT COUNT(*) FROM account_devices WHERE account_id=$1::uuid AND revoked_at IS NULL`,accountID).Scan(&currentDevices);err!=nil{return CheckoutResult{},fmt.Errorf("count checkout devices: %w",err)}
 if currentDevices!=deviceCount{return CheckoutResult{},ErrCheckoutQuoteStale}

 var monthlyPrice,deviceFee int64
 var included,maxDevices int
 var priceOnRequest bool
 err=tx.QueryRow(`SELECT monthly_price_kopecks,extra_device_monthly_kopecks,included_devices,max_devices,price_on_request
 FROM plan_versions WHERE id=$1::uuid AND plan_id=$2`,versionID,planID).Scan(&monthlyPrice,&deviceFee,&included,&maxDevices,&priceOnRequest)
 if errors.Is(err,sql.ErrNoRows){return CheckoutResult{},ErrCheckoutQuoteStale}
 if err!=nil{return CheckoutResult{},fmt.Errorf("load immutable checkout plan: %w",err)}
 if priceOnRequest||currentDevices>maxDevices{return CheckoutResult{},ErrCheckoutQuoteStale}
 expectedPlan,expectedDevices,expectedTotal,paidDevices,err:=calculateQuoteAmounts(monthlyPrice,deviceFee,currentDevices,included,periodCount)
 if err!=nil{return CheckoutResult{},err}
 if expectedPlan!=planSubtotal||expectedDevices!=deviceSubtotal||expectedTotal!=total||paidDevices!=quote.PaidDeviceCount{return CheckoutResult{},ErrCheckoutQuoteStale}

 _,err=tx.Exec(`UPDATE subscriptions SET status='expired',updated_at=now()
  WHERE account_id=$1::uuid AND status IN ('active','cancelled') AND auto_renew=FALSE
   AND ends_at IS NOT NULL AND ends_at<=now()`,accountID)
 if err!=nil{return CheckoutResult{},fmt.Errorf("expire previous non-renewing subscription: %w",err)}
 var activePaidSub string
 err=tx.QueryRow(`SELECT id::text FROM subscriptions
 WHERE account_id=$1::uuid AND status IN ('active','past_due','cancelled')
 AND (status='past_due' OR auto_renew=TRUE OR ends_at IS NULL OR ends_at>now())
 ORDER BY starts_at DESC LIMIT 1 FOR UPDATE`,accountID).Scan(&activePaidSub)
 if err==nil{return CheckoutResult{},ErrCheckoutActiveSubscription}
 if !errors.Is(err,sql.ErrNoRows){return CheckoutResult{},fmt.Errorf("check active paid subscription: %w",err)}
 var activeSubID string
 err=tx.QueryRow(`SELECT id::text FROM subscriptions
 WHERE account_id=$1::uuid AND status='trial'
 ORDER BY starts_at DESC LIMIT 1 FOR UPDATE`,accountID).Scan(&activeSubID)
 if err!=nil&&!errors.Is(err,sql.ErrNoRows){return CheckoutResult{},fmt.Errorf("check active trial subscription: %w",err)}
 if errors.Is(err,sql.ErrNoRows){activeSubID=""}

 var balance int64
 if err=tx.QueryRow(`SELECT COALESCE(SUM(amount_kopecks),0) FROM account_ledger WHERE account_id=$1::uuid`,accountID).Scan(&balance);err!=nil{return CheckoutResult{},fmt.Errorf("load checkout balance: %w",err)}
 if balance<total{return CheckoutResult{},&InsufficientBalanceError{Required:total,Available:balance}}

 var periodStart,periodEnd time.Time
 if err=tx.QueryRow(`SELECT now(),now()+($1::int*interval '1 month')`,periodCount).Scan(&periodStart,&periodEnd);err!=nil{return CheckoutResult{},fmt.Errorf("calculate subscription period: %w",err)}
 subscriptionID,err:=newUUID();if err!=nil{return CheckoutResult{},err}
 invoiceID,err:=newUUID();if err!=nil{return CheckoutResult{},err}
 if activeSubID!=""{
  _,err=tx.Exec(`UPDATE subscriptions SET status='expired',auto_renew=FALSE,updated_at=$2 WHERE id=$1::uuid`,activeSubID,periodStart)
  if err!=nil{return CheckoutResult{},fmt.Errorf("close trial before paid checkout: %w",err)}
  _,err=tx.Exec(`UPDATE trial_grants SET expired_at=COALESCE(expired_at,$2) WHERE subscription_id=$1::uuid`,activeSubID,periodStart)
  if err!=nil{return CheckoutResult{},fmt.Errorf("close trial grant: %w",err)}
  auditID,err:=newUUID();if err!=nil{return CheckoutResult{},err}
  _,err=tx.Exec(`INSERT INTO account_audit_events(id,account_id,actor_type,actor_id,event_type,event_data)
   VALUES($1::uuid,$2::uuid,'system','subscription-checkout','trial.upgraded',jsonb_build_object('old_subscription_id',$3))`,auditID,accountID,activeSubID)
  if err!=nil{return CheckoutResult{},fmt.Errorf("audit trial upgrade: %w",err)}
 }

 _,err=tx.Exec(`INSERT INTO subscriptions(
 id,account_id,plan_id,status,starts_at,ends_at,traffic_quota_bytes,auto_renew,billing_mode,
 plan_version_id,price_snapshot_kopecks,included_devices_snapshot,max_devices_snapshot,
 extra_device_price_snapshot_kopecks,billing_interval_snapshot,updated_at)
 VALUES($1::uuid,$2::uuid,$3,'active',$4,$5,NULL,$6,'invoice',$7::uuid,$8,$9,$10,$11,$12,$4)`,
 subscriptionID,accountID,planID,periodStart,periodEnd,autoRenew,versionID,monthlyPrice,included,maxDevices,deviceFee,"month")
 if err!=nil{return CheckoutResult{},fmt.Errorf("create paid subscription: %w",err)}

 _,err=tx.Exec(`INSERT INTO billing_invoices(id,account_id,subscription_id,quote_id,plan_version_id,period_start,period_end,
 amount_kopecks,currency,status,quote_snapshot,idempotency_key,paid_at)
 VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5::uuid,$6,$7,$8,'RUB','paid',$9::jsonb,$10,$6)`,
 invoiceID,accountID,subscriptionID,quoteID,versionID,periodStart,periodEnd,total,string(quoteRaw),idempotencyKey)
 if err!=nil{return CheckoutResult{},fmt.Errorf("create paid checkout invoice: %w",err)}

 planLine,err:=newUUID();if err!=nil{return CheckoutResult{},err}
 _,err=tx.Exec(`INSERT INTO billing_invoice_lines(id,invoice_id,line_type,quantity,unit_amount_kopecks,amount_kopecks,description,metadata)
 VALUES($1::uuid,$2::uuid,'plan',$3,$4,$5,$6,jsonb_build_object('plan_id',$7,'plan_version_id',$8))`,
 planLine,invoiceID,periodCount,monthlyPrice,planSubtotal,quote.PlanName,planID,versionID)
 if err!=nil{return CheckoutResult{},fmt.Errorf("create checkout plan line: %w",err)}
 if paidDevices>0{
  deviceLine,err:=newUUID();if err!=nil{return CheckoutResult{},err}
  _,err=tx.Exec(`INSERT INTO billing_invoice_lines(id,invoice_id,line_type,quantity,unit_amount_kopecks,amount_kopecks,description,metadata)
   VALUES($1::uuid,$2::uuid,'addon_device',$3,$4,$5,'Additional device slots',jsonb_build_object('period_count',$6,'device_count',$7))`,
   deviceLine,invoiceID,paidDevices*periodCount,deviceFee,deviceSubtotal,periodCount,currentDevices)
  if err!=nil{return CheckoutResult{},fmt.Errorf("create checkout device line: %w",err)}
 }
 if total>0{
  ledgerID,err:=newUUID();if err!=nil{return CheckoutResult{},err}
  _,err=tx.Exec(`INSERT INTO account_ledger(id,account_id,entry_type,amount_kopecks,currency,reference_type,reference_id,description)
   VALUES($1::uuid,$2::uuid,'invoice_charge',$3,'RUB','invoice',$4,'Subscription purchase invoice')`,
   ledgerID,accountID,-total,invoiceID)
  if err!=nil{return CheckoutResult{},fmt.Errorf("debit checkout invoice: %w",err)}
 }
 _,err=tx.Exec(`UPDATE billing_quotes SET consumed_at=$2 WHERE id=$1::uuid AND consumed_at IS NULL`,quoteID,periodStart)
 if err!=nil{return CheckoutResult{},fmt.Errorf("consume checkout quote: %w",err)}
 auditID,err:=newUUID();if err!=nil{return CheckoutResult{},err}
 _,err=tx.Exec(`INSERT INTO account_audit_events(id,account_id,actor_type,actor_id,event_type,event_data)
  VALUES($1::uuid,$2::uuid,'account',$3,'subscription.purchased',jsonb_build_object('subscription_id',$4,'invoice_id',$5,'plan_id',$6,'amount_kopecks',$7))`,
  auditID,accountID,accountID,subscriptionID,invoiceID,planID,total)
 if err!=nil{return CheckoutResult{},fmt.Errorf("audit subscription purchase: %w",err)}
 _,err=tx.Exec(`UPDATE account_devices SET billing_period_ends_at=NULL,billing_status='active'
  WHERE account_id=$1::uuid AND revoked_at IS NULL`,accountID)
 if err!=nil{return CheckoutResult{},fmt.Errorf("disable legacy device periods after checkout: %w",err)}
 if err=tx.Commit();err!=nil{return CheckoutResult{},fmt.Errorf("commit subscription checkout: %w",err)}
 return CheckoutResult{InvoiceID:invoiceID,SubscriptionID:subscriptionID,PlanID:planID,PlanName:quote.PlanName,
  PlanVersion:quote.PlanVersion,Status:"paid",AmountKopecks:total,Currency:"RUB",PeriodStart:periodStart,
  PeriodEnd:periodEnd,PeriodCount:periodCount,AutoRenew:autoRenew},nil
}
