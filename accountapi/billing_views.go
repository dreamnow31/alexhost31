package accountapi

import (
 "crypto/sha256"
 "database/sql"
 "encoding/json"
 "errors"
 "fmt"
 "time"
)

var ErrBillingViewSessionInvalid=errors.New("invalid or expired account session")

type SubscriptionView struct{
 ID string `json:"id"`
 PlanID string `json:"plan_id"`
 PlanName string `json:"plan_name"`
 PlanVersionID string `json:"plan_version_id"`
 PlanVersion int `json:"plan_version"`
 Status string `json:"status"`
 StartsAt time.Time `json:"starts_at"`
 EndsAt *time.Time `json:"ends_at,omitempty"`
 AutoRenew bool `json:"auto_renew"`
 BillingMode string `json:"billing_mode"`
 BillingInterval string `json:"billing_interval"`
 MonthlyPriceKopecks int64 `json:"monthly_price_kopecks"`
 IncludedDevices int `json:"included_devices"`
 MaxDevices int `json:"max_devices"`
 ExtraDeviceMonthlyKopecks int64 `json:"extra_device_monthly_kopecks"`
}

type BillingSummary struct{
 BalanceKopecks int64 `json:"balance_kopecks"`
 Currency string `json:"currency"`
 DeviceCount int `json:"device_count"`
 Subscription *SubscriptionView `json:"subscription,omitempty"`
}

type InvoiceLineView struct{
 Type string `json:"type"`
 Quantity int `json:"quantity"`
 UnitAmountKopecks int64 `json:"unit_amount_kopecks"`
 AmountKopecks int64 `json:"amount_kopecks"`
 Description string `json:"description"`
}
type InvoiceView struct{
 ID string `json:"id"`
 SubscriptionID string `json:"subscription_id,omitempty"`
 QuoteID string `json:"quote_id,omitempty"`
 AmountKopecks int64 `json:"amount_kopecks"`
 Currency string `json:"currency"`
 Status string `json:"status"`
 PeriodStart time.Time `json:"period_start"`
 PeriodEnd time.Time `json:"period_end"`
 PaidAt *time.Time `json:"paid_at,omitempty"`
 CreatedAt time.Time `json:"created_at"`
 Lines []InvoiceLineView `json:"lines"`
}
type InvoiceList struct{
 Invoices []InvoiceView `json:"invoices"`
 Limit int `json:"limit"`
 Offset int `json:"offset"`
 HasMore bool `json:"has_more"`
}

type AccountBillingViewStore interface{
 BillingSummaryForToken(token string)(BillingSummary,error)
 InvoicesForToken(token string,limit,offset int)(InvoiceList,error)
}

func(s *PostgresStore)accountIDForBillingToken(token string)(string,error){
 hash:=sha256.Sum256([]byte(token))
 var accountID string
 err:=s.db.QueryRow(`SELECT a.id::text FROM account_sessions x JOIN accounts a ON a.id=x.account_id
 WHERE x.token_hash=$1 AND x.revoked_at IS NULL AND x.expires_at>now() AND a.is_active=TRUE`,hash[:]).Scan(&accountID)
 if errors.Is(err,sql.ErrNoRows){return "",ErrBillingViewSessionInvalid}
 if err!=nil{return "",fmt.Errorf("validate account billing session: %w",err)}
 return accountID,nil
}

func(s *PostgresStore)BillingSummaryForToken(token string)(BillingSummary,error){
 accountID,err:=s.accountIDForBillingToken(token);if err!=nil{return BillingSummary{},err}
 var result BillingSummary
 result.Currency="RUB"
 err=s.db.QueryRow(`SELECT COALESCE((SELECT SUM(amount_kopecks) FROM account_ledger WHERE account_id=$1::uuid),0),
 (SELECT COUNT(*) FROM account_devices WHERE account_id=$1::uuid AND revoked_at IS NULL)`,accountID).Scan(&result.BalanceKopecks,&result.DeviceCount)
 if err!=nil{return BillingSummary{},fmt.Errorf("load account billing totals: %w",err)}
 var sub SubscriptionView
 var endsAt sql.NullTime
 err=s.db.QueryRow(`SELECT s.id::text,s.plan_id,p.name,COALESCE(s.plan_version_id,pv.id)::text,
 COALESCE(pv.version,1),s.status,s.starts_at,s.ends_at,s.auto_renew,s.billing_mode,
 COALESCE(s.billing_interval_snapshot,pv.billing_interval,'month'),
 COALESCE(s.price_snapshot_kopecks,pv.monthly_price_kopecks,0),
 COALESCE(s.included_devices_snapshot,pv.included_devices,5),
 COALESCE(s.max_devices_snapshot,pv.max_devices,100),
 COALESCE(s.extra_device_price_snapshot_kopecks,pv.extra_device_monthly_kopecks,2000)
 FROM subscriptions s JOIN plans p ON p.id=s.plan_id
 LEFT JOIN plan_versions pv ON pv.id=COALESCE(s.plan_version_id,
  (SELECT id FROM plan_versions WHERE plan_id=s.plan_id ORDER BY version DESC LIMIT 1))
 WHERE s.account_id=$1::uuid ORDER BY s.starts_at DESC LIMIT 1`,accountID).Scan(
 &sub.ID,&sub.PlanID,&sub.PlanName,&sub.PlanVersionID,&sub.PlanVersion,&sub.Status,&sub.StartsAt,&endsAt,
 &sub.AutoRenew,&sub.BillingMode,&sub.BillingInterval,&sub.MonthlyPriceKopecks,&sub.IncludedDevices,
 &sub.MaxDevices,&sub.ExtraDeviceMonthlyKopecks)
 if err==nil{
  if endsAt.Valid{v:=endsAt.Time;sub.EndsAt=&v}
  result.Subscription=&sub
 }else if !errors.Is(err,sql.ErrNoRows){return BillingSummary{},fmt.Errorf("load account subscription view: %w",err)}
 return result,nil
}

func(s *PostgresStore)InvoicesForToken(token string,limit,offset int)(InvoiceList,error){
 if limit<1||limit>50||offset<0||offset>10000{return InvoiceList{},errors.New("invalid invoice pagination")}
 accountID,err:=s.accountIDForBillingToken(token);if err!=nil{return InvoiceList{},err}
 rows,err:=s.db.Query(`SELECT i.id::text,COALESCE(i.subscription_id::text,''),COALESCE(i.quote_id::text,''),
 i.amount_kopecks,i.currency,i.status,i.period_start,i.period_end,i.paid_at,i.created_at,
 COALESCE(json_agg(json_build_object('type',l.line_type,'quantity',l.quantity,
  'unit_amount_kopecks',l.unit_amount_kopecks,'amount_kopecks',l.amount_kopecks,'description',l.description)
  ORDER BY l.id) FILTER(WHERE l.id IS NOT NULL),'[]'::json)
 FROM billing_invoices i LEFT JOIN billing_invoice_lines l ON l.invoice_id=i.id
 WHERE i.account_id=$1::uuid GROUP BY i.id ORDER BY i.created_at DESC,i.id DESC LIMIT $2 OFFSET $3`,accountID,limit+1,offset)
 if err!=nil{return InvoiceList{},fmt.Errorf("query account invoices: %w",err)}
 defer rows.Close()
 list:=InvoiceList{Limit:limit,Offset:offset,Invoices:make([]InvoiceView,0)}
 for rows.Next(){
  var inv InvoiceView
  var paidAt sql.NullTime
  var raw []byte
  if err=rows.Scan(&inv.ID,&inv.SubscriptionID,&inv.QuoteID,&inv.AmountKopecks,&inv.Currency,&inv.Status,
   &inv.PeriodStart,&inv.PeriodEnd,&paidAt,&inv.CreatedAt,&raw);err!=nil{return InvoiceList{},fmt.Errorf("scan account invoice: %w",err)}
  if paidAt.Valid{v:=paidAt.Time;inv.PaidAt=&v}
  if err=json.Unmarshal(raw,&inv.Lines);err!=nil{return InvoiceList{},fmt.Errorf("decode invoice lines: %w",err)}
  if inv.Lines==nil{inv.Lines=[]InvoiceLineView{}}
  list.Invoices=append(list.Invoices,inv)
 }
 if err=rows.Err();err!=nil{return InvoiceList{},fmt.Errorf("iterate account invoices: %w",err)}
 if len(list.Invoices)>limit{list.HasMore=true;list.Invoices=list.Invoices[:limit]}
 return list,nil
}
