package accountapi

import (
 "context"
 "database/sql"
 "crypto/sha256"
 "fmt"
 "time"
)

type BillingReport struct {
 AccountsProcessed int
 SubscriptionPeriodsCharged int
 SubscriptionPeriodsPastDue int
 DevicePeriodsCharged int
 DevicesPastDue int
 TrialsExpired int
 SubscriptionsExpired int
}

type BillingProcessor interface {
 ProcessDueBilling(ctx context.Context, now time.Time) (BillingReport,error)
}

func extraDeviceFee(activeDevices int) int64 {
 if activeDevices<=includedDeviceCount{return 0}
 if activeDevices>maximumDeviceCount{activeDevices=maximumDeviceCount}
 return int64(activeDevices-includedDeviceCount)*extraDeviceMonthlyKopecks
}

// ProcessDueBilling settles one due period per subscription/device per pass.
// Account rows are locked first, giving registration and billing a consistent
// lock order and preventing concurrent workers from charging the same period.
func(s *PostgresStore)ProcessDueBilling(ctx context.Context,now time.Time)(BillingReport,error){
 report:=BillingReport{}
 rows,e:=s.db.QueryContext(ctx,`SELECT account_id::text FROM subscriptions
 WHERE billing_mode='legacy' AND auto_renew=TRUE AND status IN ('trial','active','past_due') AND ends_at<= $1
 UNION
 SELECT d.account_id::text FROM account_devices d
 WHERE d.revoked_at IS NULL AND d.billing_period_ends_at IS NOT NULL AND d.billing_period_ends_at<=$1
 AND NOT EXISTS (SELECT 1 FROM subscriptions s WHERE s.account_id=d.account_id AND s.billing_mode='invoice'
  AND s.status IN ('trial','active','past_due','cancelled')
  AND (s.status IN ('past_due','trial') OR s.ends_at IS NULL OR s.ends_at>$1))
 ORDER BY 1`,now.UTC())
 if e!=nil{return report,fmt.Errorf("find due billing accounts: %w",e)}
 ids:=make([]string,0)
 for rows.Next(){var id string;if e:=rows.Scan(&id);e!=nil{rows.Close();return report,fmt.Errorf("read due account: %w",e)};ids=append(ids,id)}
 if e:=rows.Err();e!=nil{rows.Close();return report,fmt.Errorf("iterate due accounts: %w",e)}
 if e:=rows.Close();e!=nil{return report,fmt.Errorf("close due accounts: %w",e)}
 for _,id:=range ids{
  if e:=ctx.Err();e!=nil{return report,e}
  one,e:=s.processAccountBilling(ctx,id,now.UTC())
  if e!=nil{return report,fmt.Errorf("process billing for account %s: %w",id,e)}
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

func(s *PostgresStore)processAccountBilling(ctx context.Context,accountID string,now time.Time)(BillingReport,error){
 report:=BillingReport{}
 tx,e:=s.db.BeginTx(ctx,nil);if e!=nil{return report,fmt.Errorf("begin billing transaction: %w",e)}
 defer tx.Rollback()
 var active bool
 e=tx.QueryRowContext(ctx,`SELECT is_active FROM accounts WHERE id=$1::uuid FOR UPDATE`,accountID).Scan(&active)
 if e==sql.ErrNoRows{return report,nil};if e!=nil{return report,fmt.Errorf("lock billing account: %w",e)}
 if !active{return report,tx.Commit()}
 var balance int64
 if e=tx.QueryRowContext(ctx,`SELECT COALESCE(SUM(amount_kopecks),0) FROM account_ledger WHERE account_id=$1::uuid`,accountID).Scan(&balance);e!=nil{return report,fmt.Errorf("load billing balance: %w",e)}

 subs,e:=tx.QueryContext(ctx,`SELECT s.id::text,s.plan_id,s.status,s.ends_at,
 COALESCE(s.price_snapshot_kopecks,p.monthly_price_kopecks),p.monthly_price_kopecks,
 pv.id::text,p.included_devices,p.max_devices,p.extra_device_monthly_kopecks,p.billing_interval
 FROM subscriptions s JOIN plans p ON p.id=s.plan_id
 JOIN plan_versions pv ON pv.plan_id=p.id AND pv.version=p.version
 WHERE s.account_id=$1::uuid AND s.billing_mode='legacy' AND s.auto_renew=TRUE AND s.status IN ('trial','active','past_due')
 AND s.ends_at<=$2 ORDER BY s.ends_at FOR UPDATE OF s`,accountID,now)
 if e!=nil{return report,fmt.Errorf("load due subscriptions: %w",e)}
 type dueSub struct{id,plan,status string;ends time.Time;price,nextPrice int64;nextVersionID string;included,max int;extra int64;interval string}
 due:=make([]dueSub,0)
 for subs.Next(){var x dueSub;if e:=subs.Scan(&x.id,&x.plan,&x.status,&x.ends,&x.price,&x.nextPrice,&x.nextVersionID,&x.included,&x.max,&x.extra,&x.interval);e!=nil{subs.Close();return report,fmt.Errorf("read due subscription: %w",e)};due=append(due,x)}
 if e:=subs.Err();e!=nil{subs.Close();return report,fmt.Errorf("iterate due subscriptions: %w",e)}
 if e:=subs.Close();e!=nil{return report,fmt.Errorf("close due subscriptions: %w",e)}
 for _,sub:=range due{
  if sub.price<0||sub.nextPrice<0{return report,fmt.Errorf("subscription %s has a negative plan price",sub.id)}
  periodRef:=sub.id+":"+sub.ends.UTC().Format(time.RFC3339Nano)
  if balance<sub.price{
   _,e=tx.ExecContext(ctx,`UPDATE subscriptions SET status='past_due',updated_at=now() WHERE id=$1::uuid`,sub.id)
   if e!=nil{return report,fmt.Errorf("mark subscription past due: %w",e)}
   report.SubscriptionPeriodsPastDue++
   continue
  }
  if sub.price>0{
   ledgerID,e:=newUUID();if e!=nil{return report,e}
   _,e=tx.ExecContext(ctx,`INSERT INTO account_ledger(id,account_id,entry_type,amount_kopecks,currency,reference_type,reference_id,description)
   VALUES($1::uuid,$2::uuid,'subscription_charge',$3,'RUB','subscription_period',$4,'Automatic subscription renewal')`,
    ledgerID,accountID,-sub.price,periodRef)
   if e!=nil{return report,fmt.Errorf("record subscription charge: %w",e)}
   balance-=sub.price
  }
  _,e=tx.ExecContext(ctx,`UPDATE subscriptions SET status='active',ends_at=ends_at+interval '1 month',
   plan_version_id=$2::uuid,price_snapshot_kopecks=$3,included_devices_snapshot=$4,
   max_devices_snapshot=$5,extra_device_price_snapshot_kopecks=$6,
   billing_interval_snapshot=$7,updated_at=now() WHERE id=$1::uuid`,
   sub.id,sub.nextVersionID,sub.nextPrice,sub.included,sub.max,sub.extra,sub.interval)
  if e!=nil{return report,fmt.Errorf("extend subscription and refresh price snapshot: %w",e)}
  var trialAccountID string
  e=tx.QueryRowContext(ctx,`UPDATE trial_grants SET expired_at=COALESCE(expired_at,$2)
   WHERE subscription_id=$1::uuid AND expired_at IS NULL RETURNING account_id::text`,sub.id,now).Scan(&trialAccountID)
  if e==nil{
   auditID,err:=newUUID();if err!=nil{return report,err}
   _,err=tx.ExecContext(ctx,`INSERT INTO account_audit_events(id,account_id,actor_type,actor_id,event_type,event_data)
    VALUES($1::uuid,$2::uuid,'system','billing-worker','trial.converted',jsonb_build_object('subscription_id',$3))`,auditID,trialAccountID,sub.id)
   if err!=nil{return report,fmt.Errorf("audit trial conversion: %w",err)}
  }else if e!=sql.ErrNoRows{return report,fmt.Errorf("mark trial converted: %w",e)}
  report.SubscriptionPeriodsCharged++
 }

 devicePolicy,e:=loadDevicePolicy(tx,accountID)
 if e!=nil{return report,e}
 deviceFee:=devicePolicy.ExtraDeviceMonthlyKopecks
 devices,e:=tx.QueryContext(ctx,`SELECT d.id::text,d.billing_period_ends_at FROM account_devices d
 WHERE d.account_id=$1::uuid AND d.revoked_at IS NULL AND d.billing_period_ends_at IS NOT NULL
 AND d.billing_period_ends_at<=$2
 AND NOT EXISTS (SELECT 1 FROM subscriptions s WHERE s.account_id=d.account_id AND s.billing_mode='invoice'
  AND s.status IN ('trial','active','past_due','cancelled')
  AND (s.status IN ('past_due','trial') OR s.ends_at IS NULL OR s.ends_at>$2))
 ORDER BY d.billing_period_ends_at,d.id FOR UPDATE OF d`,accountID,now)
 if e!=nil{return report,fmt.Errorf("load due devices: %w",e)}
 type dueDevice struct{id string;ends time.Time}
 dueDevices:=make([]dueDevice,0)
 for devices.Next(){var d dueDevice;if e:=devices.Scan(&d.id,&d.ends);e!=nil{devices.Close();return report,fmt.Errorf("read due device: %w",e)};dueDevices=append(dueDevices,d)}
 if e:=devices.Err();e!=nil{devices.Close();return report,fmt.Errorf("iterate due devices: %w",e)}
 if e:=devices.Close();e!=nil{return report,fmt.Errorf("close due devices: %w",e)}
 for _,device:=range dueDevices{
  if balance<deviceFee{
   _,e=tx.ExecContext(ctx,`UPDATE account_devices SET billing_status='past_due' WHERE id=$1::uuid`,device.id)
   if e!=nil{return report,fmt.Errorf("mark device past due: %w",e)}
   report.DevicesPastDue++
   continue
  }
  if deviceFee>0{
   ledgerID,e:=newUUID();if e!=nil{return report,e}
   periodRef:=device.id+":"+device.ends.UTC().Format(time.RFC3339Nano)
   _,e=tx.ExecContext(ctx,`INSERT INTO account_ledger(id,account_id,entry_type,amount_kopecks,currency,reference_type,reference_id,description)
   VALUES($1::uuid,$2::uuid,'extra_device_charge',$3,'RUB','device_period',$4,'Automatic additional device renewal')`,
    ledgerID,accountID,-deviceFee,periodRef)
   if e!=nil{return report,fmt.Errorf("record device charge: %w",e)}
   balance-=deviceFee
  }
  _,e=tx.ExecContext(ctx,`UPDATE account_devices SET billing_status='active',billing_period_ends_at=billing_period_ends_at+interval '1 month' WHERE id=$1::uuid`,device.id)
  if e!=nil{return report,fmt.Errorf("extend device billing period: %w",e)}
  report.DevicePeriodsCharged++
 }
 if e=tx.Commit();e!=nil{return report,fmt.Errorf("commit billing transaction: %w",e)}
 return report,nil
}

var ErrSubscriptionNotFound = fmt.Errorf("active subscription not found")

func(s *PostgresStore)SetAutoRenew(token string,enabled bool)error{
 hash:=sha256.Sum256([]byte(token))
 result,e:=s.db.Exec(`UPDATE subscriptions sub SET auto_renew=$1
 FROM account_sessions x JOIN accounts a ON a.id=x.account_id
 WHERE sub.account_id=x.account_id AND x.token_hash=$2 AND x.revoked_at IS NULL
 AND x.expires_at>now() AND a.is_active=TRUE
 AND sub.status IN ('trial','active','past_due')`,enabled,hash[:])
 if e!=nil{return fmt.Errorf("update subscription auto-renew: %w",e)}
 count,e:=result.RowsAffected();if e!=nil{return fmt.Errorf("check subscription auto-renew: %w",e)}
 if count==0{return ErrSubscriptionNotFound}
 return nil
}
