package accountapi

import (
 "context"
 "database/sql"
 "encoding/json"
 "errors"
 "fmt"
 "time"
)

// ProcessDueInvoiceBilling handles only subscriptions explicitly marked invoice.
// Legacy subscriptions continue through ProcessDueBilling; the two workers never
// settle the same subscription or device period.
func (s *PostgresStore) ProcessDueInvoiceBilling(ctx context.Context,now time.Time)(BillingReport,error){
 report:=BillingReport{}
 expired,err:=s.expireNonRenewingInvoiceSubscriptions(ctx,now.UTC())
 if err!=nil{return report,err}
 report.SubscriptionsExpired=expired
 rows,err:=s.db.QueryContext(ctx,`SELECT DISTINCT account_id::text FROM subscriptions
 WHERE billing_mode='invoice' AND auto_renew=TRUE
 AND status IN ('trial','active','past_due') AND ends_at<=$1 ORDER BY 1`,now.UTC())
 if err!=nil{return report,fmt.Errorf("find due invoice accounts: %w",err)}
 ids:=make([]string,0)
 for rows.Next(){var id string;if err:=rows.Scan(&id);err!=nil{rows.Close();return report,err};ids=append(ids,id)}
 if err:=rows.Err();err!=nil{rows.Close();return report,err}
 if err:=rows.Close();err!=nil{return report,err}
 for _,id:=range ids{
  if err:=ctx.Err();err!=nil{return report,err}
  one,err:=s.processInvoiceAccountBilling(ctx,id,now.UTC())
  if err!=nil{return report,fmt.Errorf("process invoice billing for account %s: %w",id,err)}
  report.AccountsProcessed++
  report.SubscriptionPeriodsCharged+=one.SubscriptionPeriodsCharged
  report.SubscriptionPeriodsPastDue+=one.SubscriptionPeriodsPastDue
  report.DevicePeriodsCharged+=one.DevicePeriodsCharged
  report.DevicesPastDue+=one.DevicesPastDue
  report.TrialsExpired+=one.TrialsExpired
  report.SubscriptionsExpired+=one.SubscriptionsExpired
 }
 return report,nil
}

func (s *PostgresStore) processInvoiceAccountBilling(ctx context.Context,accountID string,now time.Time)(BillingReport,error){
 report:=BillingReport{}
 tx,err:=s.db.BeginTx(ctx,nil);if err!=nil{return report,fmt.Errorf("begin invoice billing transaction: %w",err)}
 defer tx.Rollback()
 var active bool
 err=tx.QueryRowContext(ctx,`SELECT is_active FROM accounts WHERE id=$1::uuid FOR UPDATE`,accountID).Scan(&active)
 if err==sql.ErrNoRows{return report,nil};if err!=nil{return report,fmt.Errorf("lock invoice billing account: %w",err)}
 if !active{return report,tx.Commit()}
 var balance int64
 if err=tx.QueryRowContext(ctx,`SELECT COALESCE(SUM(amount_kopecks),0) FROM account_ledger WHERE account_id=$1::uuid`,accountID).Scan(&balance);err!=nil{return report,fmt.Errorf("load invoice billing balance: %w",err)}

 rows,err:=tx.QueryContext(ctx,`SELECT s.id::text,s.plan_id,s.status,s.ends_at,s.ends_at+interval '1 month',
 COALESCE(s.price_snapshot_kopecks,pv.monthly_price_kopecks),
 COALESCE(s.included_devices_snapshot,pv.included_devices),
 COALESCE(s.max_devices_snapshot,pv.max_devices),
 COALESCE(s.extra_device_price_snapshot_kopecks,pv.extra_device_monthly_kopecks),
 COALESCE(s.plan_version_id,pv.id)::text,pv.id::text,pv.version,
 pv.monthly_price_kopecks,pv.included_devices,pv.max_devices,pv.extra_device_monthly_kopecks,
 pv.billing_interval,pv.price_on_request,
 EXISTS(SELECT 1 FROM trial_grants tg WHERE tg.subscription_id=s.id AND tg.expired_at IS NULL)
 FROM subscriptions s JOIN plans p ON p.id=s.plan_id
 JOIN plan_versions pv ON pv.plan_id=p.id AND pv.version=p.version
 WHERE s.account_id=$1::uuid AND s.billing_mode='invoice' AND s.auto_renew=TRUE
 AND s.status IN ('trial','active','past_due') AND s.ends_at<=$2
 ORDER BY s.ends_at FOR UPDATE OF s`,accountID,now)
 if err!=nil{return report,fmt.Errorf("load due invoice subscriptions: %w",err)}
 type dueInvoiceSub struct{
  id,planID,status string
  periodStart,periodEnd time.Time
  price int64
  included,max int
  extra int64
  snapshotVersionID,currentVersionID string
  currentVersion int
  currentPrice int64
  currentIncluded,currentMax int
  currentExtra int64
  interval string
  priceOnRequest,pendingTrial bool
 }
 due:=make([]dueInvoiceSub,0)
 for rows.Next(){
  var x dueInvoiceSub
  if err:=rows.Scan(&x.id,&x.planID,&x.status,&x.periodStart,&x.periodEnd,&x.price,&x.included,&x.max,&x.extra,
   &x.snapshotVersionID,&x.currentVersionID,&x.currentVersion,&x.currentPrice,&x.currentIncluded,&x.currentMax,&x.currentExtra,
   &x.interval,&x.priceOnRequest,&x.pendingTrial);err!=nil{rows.Close();return report,fmt.Errorf("read due invoice subscription: %w",err)}
  due=append(due,x)
 }
 if err=rows.Err();err!=nil{rows.Close();return report,err}
 if err=rows.Close();err!=nil{return report,err}
 var deviceCount int
 if err=tx.QueryRowContext(ctx,`SELECT COUNT(*) FROM account_devices WHERE account_id=$1::uuid AND revoked_at IS NULL`,accountID).Scan(&deviceCount);err!=nil{return report,fmt.Errorf("count invoice devices: %w",err)}

 for _,sub:=range due{
  trialConversion:=sub.status=="trial"||sub.pendingTrial
  price,included,maxDevices,extra:=sub.price,sub.included,sub.max,sub.extra
  versionID:=sub.snapshotVersionID
  interval:=sub.interval
  if trialConversion{
   if sub.priceOnRequest||sub.currentPrice<=0{
    _,err=tx.ExecContext(ctx,`UPDATE subscriptions SET status='expired',auto_renew=FALSE,updated_at=$2 WHERE id=$1::uuid`,sub.id,now)
    if err!=nil{return report,fmt.Errorf("expire trial with unbillable plan: %w",err)}
    _,err=tx.ExecContext(ctx,`UPDATE trial_grants SET expired_at=COALESCE(expired_at,$2) WHERE subscription_id=$1::uuid`,sub.id,now)
    if err!=nil{return report,fmt.Errorf("mark unbillable trial expired: %w",err)}
    auditID,err:=newUUID();if err!=nil{return report,err}
    _,err=tx.ExecContext(ctx,`INSERT INTO account_audit_events(id,account_id,actor_type,actor_id,event_type,event_data)
     VALUES($1::uuid,$2::uuid,'system','invoice-billing-worker','trial.expired',jsonb_build_object('subscription_id',$3,'reason','plan_requires_manual_quote'))`,auditID,accountID,sub.id)
    if err!=nil{return report,fmt.Errorf("audit unbillable trial expiry: %w",err)}
    report.TrialsExpired++
    continue
   }
   price,included,maxDevices,extra=sub.currentPrice,sub.currentIncluded,sub.currentMax,sub.currentExtra
   versionID=sub.currentVersionID
  }
  if price<0||extra<0||included<1||maxDevices<included{return report,fmt.Errorf("subscription %s has invalid invoice snapshot",sub.id)}
  planSubtotal,deviceSubtotal,total,paidDevices,err:=calculateQuoteAmounts(price,extra,deviceCount,included,1)
  if err!=nil{return report,err}
  snapshot:=map[string]any{
   "subscription_id":sub.id,"plan_id":sub.planID,"plan_version_id":versionID,
   "period_start":sub.periodStart,"period_end":sub.periodEnd,"device_count":deviceCount,
   "included_devices":included,"max_devices":maxDevices,"paid_device_count":paidDevices,
   "monthly_price_kopecks":price,"extra_device_monthly_kopecks":extra,
   "plan_subtotal_kopecks":planSubtotal,"device_subtotal_kopecks":deviceSubtotal,
   "total_kopecks":total,"trial_conversion":trialConversion,
  }
  raw,err:=json.Marshal(snapshot);if err!=nil{return report,err}
  invoiceID,invoiceStatus,err:=loadRenewalInvoice(tx,sub.id,sub.periodStart)
  if err!=nil{return report,err}
  if invoiceStatus=="paid"{return report,fmt.Errorf("subscription %s has a paid invoice but its period was not advanced",sub.id)}
  if invoiceID==""{
   invoiceID,err=newUUID();if err!=nil{return report,err}
   idem:=fmt.Sprintf("renewal:%s:%d",sub.id,sub.periodStart.UTC().UnixNano())
   _,err=tx.ExecContext(ctx,`INSERT INTO billing_invoices(id,account_id,subscription_id,plan_version_id,period_start,period_end,
    amount_kopecks,currency,status,quote_snapshot,idempotency_key)
    VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,$6,$7,'RUB','draft',$8::jsonb,$9)`,
    invoiceID,accountID,sub.id,versionID,sub.periodStart,sub.periodEnd,total,string(raw),idem)
   if err!=nil{return report,fmt.Errorf("create renewal invoice: %w",err)}
  }else{
   _,err=tx.ExecContext(ctx,`UPDATE billing_invoices SET plan_version_id=$2::uuid,period_end=$3,
    amount_kopecks=$4,status='draft',quote_snapshot=$5::jsonb,paid_at=NULL
    WHERE id=$1::uuid`,invoiceID,versionID,sub.periodEnd,total,string(raw))
   if err!=nil{return report,fmt.Errorf("refresh unpaid renewal invoice: %w",err)}
   if _,err=tx.ExecContext(ctx,`DELETE FROM billing_invoice_lines WHERE invoice_id=$1::uuid`,invoiceID);err!=nil{return report,fmt.Errorf("replace unpaid invoice lines: %w",err)}
  }
  if err=insertRenewalInvoiceLines(tx,invoiceID,price,paidDevices,extra,planSubtotal,deviceSubtotal);err!=nil{return report,err}
  if total>0&&balance<total{
   _,err=tx.ExecContext(ctx,`UPDATE billing_invoices SET status='past_due' WHERE id=$1::uuid`,invoiceID)
   if err!=nil{return report,fmt.Errorf("mark invoice past due: %w",err)}
   _,err=tx.ExecContext(ctx,`UPDATE subscriptions SET status='past_due',updated_at=$2 WHERE id=$1::uuid`,sub.id,now)
   if err!=nil{return report,fmt.Errorf("mark invoice subscription past due: %w",err)}
   report.SubscriptionPeriodsPastDue++
   if paidDevices>0{report.DevicesPastDue+=paidDevices}
   continue
  }
  _,err=tx.ExecContext(ctx,`UPDATE billing_invoices SET status='paid',paid_at=$2 WHERE id=$1::uuid`,invoiceID,now)
  if err!=nil{return report,fmt.Errorf("mark renewal invoice paid: %w",err)}
  if total>0{
   ledgerID,err:=newUUID();if err!=nil{return report,err}
   _,err=tx.ExecContext(ctx,`INSERT INTO account_ledger(id,account_id,entry_type,amount_kopecks,currency,reference_type,reference_id,description)
    VALUES($1::uuid,$2::uuid,'invoice_charge',$3,'RUB','invoice',$4,'Automatic subscription renewal invoice')`,
    ledgerID,accountID,-total,invoiceID)
   if err!=nil{return report,fmt.Errorf("debit renewal invoice: %w",err)}
  }
  nextVersionID:=versionID
  nextPrice,nextIncluded,nextMax,nextExtra:=price,included,maxDevices,extra
  nextInterval:=interval
  if !sub.priceOnRequest{
   nextVersionID=sub.currentVersionID;nextPrice=sub.currentPrice;nextIncluded=sub.currentIncluded
   nextMax=sub.currentMax;nextExtra=sub.currentExtra;nextInterval=interval
  }
  _,err=tx.ExecContext(ctx,`UPDATE subscriptions SET status='active',ends_at=$2,plan_version_id=$3::uuid,
   price_snapshot_kopecks=$4,included_devices_snapshot=$5,max_devices_snapshot=$6,
   extra_device_price_snapshot_kopecks=$7,billing_interval_snapshot=$8,updated_at=$9
   WHERE id=$1::uuid`,sub.id,sub.periodEnd,nextVersionID,nextPrice,nextIncluded,nextMax,nextExtra,nextInterval,now)
  if err!=nil{return report,fmt.Errorf("advance invoice subscription period: %w",err)}
  _,err=tx.ExecContext(ctx,`UPDATE account_devices SET billing_period_ends_at=NULL,billing_status='active'
   WHERE account_id=$1::uuid AND revoked_at IS NULL`,accountID)
  if err!=nil{return report,fmt.Errorf("disable legacy device periods: %w",err)}
  if trialConversion{
   _,err=tx.ExecContext(ctx,`UPDATE trial_grants SET expired_at=COALESCE(expired_at,$2) WHERE subscription_id=$1::uuid`,sub.id,now)
   if err!=nil{return report,fmt.Errorf("mark trial converted: %w",err)}
   auditID,err:=newUUID();if err!=nil{return report,err}
   _,err=tx.ExecContext(ctx,`INSERT INTO account_audit_events(id,account_id,actor_type,actor_id,event_type,event_data)
    VALUES($1::uuid,$2::uuid,'system','invoice-billing-worker','trial.converted',jsonb_build_object('subscription_id',$3,'invoice_id',$4))`,auditID,accountID,sub.id,invoiceID)
   if err!=nil{return report,fmt.Errorf("audit trial conversion: %w",err)}
  }
  balance-=total
  report.SubscriptionPeriodsCharged++
  report.DevicePeriodsCharged+=paidDevices
 }
 if err=tx.Commit();err!=nil{return report,fmt.Errorf("commit invoice billing transaction: %w",err)}
 return report,nil
}

func loadRenewalInvoice(tx *sql.Tx,subscriptionID string,periodStart time.Time)(string,string,error){
 var id,status string
 err:=tx.QueryRow(`SELECT id::text,status FROM billing_invoices WHERE subscription_id=$1::uuid AND period_start=$2 FOR UPDATE`,subscriptionID,periodStart).Scan(&id,&status)
 if errors.Is(err,sql.ErrNoRows){return "","",nil}
 if err!=nil{return "","",fmt.Errorf("load existing renewal invoice: %w",err)}
 return id,status,nil
}

func insertRenewalInvoiceLines(tx *sql.Tx,invoiceID string,planPrice int64,paidDevices int,deviceFee,planAmount,deviceAmount int64)error{
 planLine,err:=newUUID();if err!=nil{return err}
 _,err=tx.Exec(`INSERT INTO billing_invoice_lines(id,invoice_id,line_type,quantity,unit_amount_kopecks,amount_kopecks,description,metadata)
 VALUES($1::uuid,$2::uuid,'plan',1,$3,$4,'Subscription plan period',jsonb_build_object('period_count',1))`,planLine,invoiceID,planPrice,planAmount)
 if err!=nil{return fmt.Errorf("insert plan invoice line: %w",err)}
 if paidDevices>0{
  deviceLine,err:=newUUID();if err!=nil{return err}
  _,err=tx.Exec(`INSERT INTO billing_invoice_lines(id,invoice_id,line_type,quantity,unit_amount_kopecks,amount_kopecks,description,metadata)
   VALUES($1::uuid,$2::uuid,'addon_device',$3,$4,$5,'Additional device slots for subscription period',jsonb_build_object('period_count',1))`,
   deviceLine,invoiceID,paidDevices,deviceFee,deviceAmount)
  if err!=nil{return fmt.Errorf("insert device invoice line: %w",err)}
 }
 return nil
}

// createDeviceAddonInvoice charges a new paid device slot for the remainder of
// an invoice-managed subscription period. The key is stable for that device and
// subscription period, so refreshing or reactivating the same device cannot
// debit the balance twice.
func createDeviceAddonInvoice(tx *sql.Tx,accountID,deviceID string,policy DevicePolicy)error{
 if policy.SubscriptionID==""||policy.PlanVersionID==""{return errors.New("invoice-managed device has no subscription snapshot")}
 start:=time.Now().UTC()
 end:=start.AddDate(0,1,0)
 if policy.SubscriptionEndsAt!=nil&&policy.SubscriptionEndsAt.After(start){end=*policy.SubscriptionEndsAt}
 idem:=fmt.Sprintf("device-addon:%s:%s:%d",deviceID,policy.SubscriptionID,end.UTC().UnixNano())
 var existing string
 err:=tx.QueryRow(`SELECT id::text FROM billing_invoices WHERE account_id=$1::uuid AND idempotency_key=$2`,accountID,idem).Scan(&existing)
 if err==nil{return nil}
 if !errors.Is(err,sql.ErrNoRows){return fmt.Errorf("check device add-on invoice idempotency: %w",err)}
 invoiceID,err:=newUUID();if err!=nil{return err}
 snapshot,err:=json.Marshal(map[string]any{"device_id":deviceID,"subscription_id":policy.SubscriptionID,
  "plan_version_id":policy.PlanVersionID,"amount_kopecks":policy.ExtraDeviceMonthlyKopecks,
  "period_start":start,"period_end":end,"type":"device_addon"})
 if err!=nil{return err}
 _,err=tx.Exec(`INSERT INTO billing_invoices(id,account_id,plan_version_id,period_start,period_end,amount_kopecks,
 currency,status,quote_snapshot,idempotency_key)
 VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,'RUB','paid',$7::jsonb,$8)`,
 invoiceID,accountID,policy.PlanVersionID,start,end,policy.ExtraDeviceMonthlyKopecks,string(snapshot),idem)
 if err!=nil{return fmt.Errorf("create device add-on invoice: %w",err)}
 lineID,err:=newUUID();if err!=nil{return err}
 _,err=tx.Exec(`INSERT INTO billing_invoice_lines(id,invoice_id,line_type,quantity,unit_amount_kopecks,amount_kopecks,description,metadata)
 VALUES($1::uuid,$2::uuid,'addon_device',1,$3,$3,'Additional device for current subscription period',jsonb_build_object('device_id',$4))`,
 lineID,invoiceID,policy.ExtraDeviceMonthlyKopecks,deviceID)
 if err!=nil{return fmt.Errorf("create device add-on invoice line: %w",err)}
 ledgerID,err:=newUUID();if err!=nil{return err}
 _,err=tx.Exec(`INSERT INTO account_ledger(id,account_id,entry_type,amount_kopecks,currency,reference_type,reference_id,description)
 VALUES($1::uuid,$2::uuid,'invoice_charge',$3,'RUB','invoice',$4,'Additional device invoice')`,
 ledgerID,accountID,-policy.ExtraDeviceMonthlyKopecks,invoiceID)
 if err!=nil{return fmt.Errorf("debit device add-on invoice: %w",err)}
 return nil
}

func(s *PostgresStore)expireNonRenewingInvoiceSubscriptions(ctx context.Context,now time.Time)(int,error){
 var count int
 err:=s.db.QueryRowContext(ctx,`WITH eligible AS (
  SELECT id,account_id,status FROM subscriptions
  WHERE billing_mode='invoice' AND auto_renew=FALSE
   AND status IN ('trial','active','past_due','cancelled')
   AND ends_at IS NOT NULL AND ends_at<=$1
  FOR UPDATE
 ), expired AS (
  UPDATE subscriptions s SET status='expired',updated_at=$1
  FROM eligible e WHERE s.id=e.id
  RETURNING s.id,s.account_id,e.status AS previous_status
 ), marked AS (
  UPDATE trial_grants g SET expired_at=COALESCE(g.expired_at,$1)
  FROM expired e WHERE g.subscription_id=e.id
  RETURNING g.subscription_id
 ), audited AS (
  INSERT INTO account_audit_events(id,account_id,actor_type,actor_id,event_type,event_data)
  SELECT gen_random_uuid(),e.account_id,'system','invoice-billing-worker',
   CASE WHEN e.previous_status='trial' THEN 'trial.expired' ELSE 'subscription.expired' END,
   jsonb_build_object('subscription_id',e.id::text)
  FROM expired e RETURNING id
 )
 SELECT COUNT(*) FROM expired`,now.UTC()).Scan(&count)
 if err!=nil{return 0,fmt.Errorf("expire non-renewing invoice subscriptions: %w",err)}
 return count,nil
}
