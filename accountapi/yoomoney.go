package accountapi

import (
 "crypto/hmac"
 "crypto/sha256"
 "bytes"
 "database/sql"
 "encoding/hex"
 "errors"
 "fmt"
 "net/url"
 "sort"
 "strconv"
 "strings"
 "time"
)

var (
 ErrPaymentNotFound = errors.New("payment not found")
 ErrPaymentMismatch = errors.New("payment notification does not match intent")
 ErrPaymentAlreadyProcessed = errors.New("payment is not pending")
)

type PaymentIntent struct {
 ID string `json:"id"`
 Label string `json:"label"`
 AmountKopecks int64 `json:"amount_kopecks"`
 Currency string `json:"currency"`
 CheckoutURL string `json:"checkout_url"`
 Receiver string `json:"receiver"`
 FormType string `json:"form_type"`
 PaymentTypes []string `json:"payment_types"`
 CreatedAt time.Time `json:"created_at"`
}
type YooMoneyNotification struct {
 NotificationType string
 OperationID string
 AmountKopecks int64
 WithdrawAmountKopecks int64
 Currency string
 Label string
 PayloadSHA256 []byte
}
type PaymentStore interface {
 CreateYooMoneyPayment(token string, amountKopecks int64, idempotencyKey string) (PaymentIntent,error)
 ConfirmYooMoneyPayment(YooMoneyNotification) error
}

func parseRubKopecks(v string)(int64,error){
 v=strings.TrimSpace(v); if v==""||strings.HasPrefix(v,"-")||strings.HasPrefix(v,"+") {return 0,errors.New("invalid amount")}
 p:=strings.Split(v,"."); if len(p)>2||p[0]=="" {return 0,errors.New("invalid amount")}
 for _,c:=range p[0]{if c<'0'||c>'9'{return 0,errors.New("invalid amount")}}
 whole,e:=strconv.ParseInt(p[0],10,64); if e!=nil||whole>(1<<63-1)/100{return 0,errors.New("amount out of range")}
 f:="00"; if len(p)==2 {if len(p[1])==0||len(p[1])>2{return 0,errors.New("invalid precision")}; for _,c:=range p[1]{if c<'0'||c>'9'{return 0,errors.New("invalid amount")}}; f=p[1]; if len(f)==1{f+="0"}}
 cents,_:=strconv.ParseInt(f,10,64); return whole*100+cents,nil
}
func yooMoneySignature(v url.Values,secret string)string{
 keys:=make([]string,0,len(v)); for k:=range v{if k!="sign"{keys=append(keys,k)}}; sort.Strings(keys)
 parts:=make([]string,0,len(keys)); for _,k:=range keys{value:=""; if len(v[k])>0{value=v[k][0]}; enc:=url.QueryEscape(value); enc=strings.ReplaceAll(enc,"+","%20"); enc=strings.ReplaceAll(enc,"%7E","~"); parts=append(parts,k+"="+enc)}
 mac:=hmac.New(sha256.New,[]byte(secret)); _,_=mac.Write([]byte(strings.Join(parts,"&"))); return hex.EncodeToString(mac.Sum(nil))
}
func verifyYooMoneySignature(v url.Values,secret string)bool{
 signs:=v["sign"]; if strings.TrimSpace(secret)==""||len(signs)!=1||len(signs[0])!=64{return false}
 expected,e1:=hex.DecodeString(yooMoneySignature(v,secret)); actual,e2:=hex.DecodeString(signs[0]); return e1==nil&&e2==nil&&hmac.Equal(expected,actual)
}
func parseYooMoneyNotification(v url.Values)(YooMoneyNotification,error){
 for k,vals:=range v{if len(vals)!=1{return YooMoneyNotification{},fmt.Errorf("duplicate field %s",k)}}
 get:=v.Get
 if get("notification_type")!="p2p-incoming"&&get("notification_type")!="card-incoming"{return YooMoneyNotification{},errors.New("unsupported notification type")}
 if get("operation_id")==""||len(get("operation_id"))>128||get("currency")!="643"||get("label")==""||len(get("label"))>64{return YooMoneyNotification{},errors.New("invalid notification identity")}
 if get("codepro")!="false"||get("unaccepted")!="false"{return YooMoneyNotification{},errors.New("protected or unaccepted transfer")}
 amount,e:=parseRubKopecks(get("amount")); if e!=nil||amount<=0{return YooMoneyNotification{},errors.New("invalid credited amount")}
 withdrawn,e:=parseRubKopecks(get("withdraw_amount")); if e!=nil||withdrawn<=0{return YooMoneyNotification{},errors.New("invalid withdrawn amount")}
 sum:=sha256.Sum256([]byte(v.Encode()))
 return YooMoneyNotification{NotificationType:get("notification_type"),OperationID:get("operation_id"),AmountKopecks:amount,WithdrawAmountKopecks:withdrawn,Currency:get("currency"),Label:get("label"),PayloadSHA256:sum[:]},nil
}

func (s *PostgresStore) CreateYooMoneyPayment(token string,amount int64,key string)(PaymentIntent,error){
 if amount<100||amount>100000000{return PaymentIntent{},errors.New("amount must be 1-1000000 RUB")}
 if len(key)<8||len(key)>128{return PaymentIntent{},errors.New("idempotency_key must contain 8-128 characters")}
 hash:=sha256.Sum256([]byte(token)); var accountID string
 e:=s.db.QueryRow(`SELECT a.id::text FROM account_sessions s JOIN accounts a ON a.id=s.account_id WHERE s.token_hash=$1 AND s.revoked_at IS NULL AND s.expires_at>now() AND a.is_active=TRUE`,hash[:]).Scan(&accountID)
 if e!=nil{return PaymentIntent{},errors.New("invalid or expired session")}
 var p PaymentIntent; var status string
 e=s.db.QueryRow(`SELECT id::text,amount_kopecks,status,created_at FROM payments WHERE account_id=$1::uuid AND provider='yoomoney' AND idempotency_key=$2`,accountID,key).Scan(&p.ID,&p.AmountKopecks,&status,&p.CreatedAt)
 if e==nil {if status!="pending"||p.AmountKopecks!=amount{return PaymentIntent{},errors.New("idempotency key already used")}} else if !errors.Is(e,sql.ErrNoRows){return PaymentIntent{},fmt.Errorf("find payment: %w",e)} else {
  id,e:=newUUID(); if e!=nil{return PaymentIntent{},e}
  e=s.db.QueryRow(`INSERT INTO payments(id,account_id,provider,idempotency_key,amount_kopecks,currency,status) VALUES($1::uuid,$2::uuid,'yoomoney',$3,$4,'RUB','pending') RETURNING id::text,amount_kopecks,created_at`,id,accountID,key,amount).Scan(&p.ID,&p.AmountKopecks,&p.CreatedAt)
  if e!=nil{return PaymentIntent{},fmt.Errorf("create payment: %w",e)}
 }
 p.Label="AH31"+strings.ReplaceAll(p.ID,"-",""); p.Currency="RUB"; p.CheckoutURL="https://yoomoney.ru/quickpay/confirm"; p.FormType="button"; p.PaymentTypes=[]string{"PC","AC"}
 return p,nil
}
func (s *PostgresStore) ConfirmYooMoneyPayment(n YooMoneyNotification)error{
 if len(n.Label)!=36||!strings.HasPrefix(n.Label,"AH31"){return ErrPaymentNotFound}; id:=n.Label[4:]
 for _,c:=range id{if !((c>='0'&&c<='9')||(c>='a'&&c<='f')){return ErrPaymentNotFound}}
 tx,e:=s.db.Begin(); if e!=nil{return fmt.Errorf("begin payment tx: %w",e)}; defer tx.Rollback()
 var pid,aid,status string; var expected int64
 e=tx.QueryRow(`SELECT id::text,account_id::text,amount_kopecks,status FROM payments WHERE id=$1::uuid AND provider='yoomoney' FOR UPDATE`,id).Scan(&pid,&aid,&expected,&status)
 if errors.Is(e,sql.ErrNoRows){return ErrPaymentNotFound}; if e!=nil{return fmt.Errorf("load payment: %w",e)}
 if expected!=n.WithdrawAmountKopecks||n.AmountKopecks<=0||n.AmountKopecks>n.WithdrawAmountKopecks{return ErrPaymentMismatch}
 if status!="pending"{
  if status=="confirmed"{
   var op string
   var previousPayload []byte
   duplicateErr:=tx.QueryRow(`SELECT COALESCE(p.provider_payment_id,''),e.payload_sha256
    FROM payments p JOIN payment_webhook_events e
      ON e.provider='yoomoney' AND e.provider_event_id=p.provider_payment_id
    WHERE p.id=$1::uuid`,id).Scan(&op,&previousPayload)
   if duplicateErr==nil&&op==n.OperationID{
    if !bytes.Equal(previousPayload,n.PayloadSHA256){return ErrPaymentMismatch}
    return nil
   }
  }
  return ErrPaymentAlreadyProcessed
 }

 // Serialize the balance credit with ProcessDueBilling and RegisterDevice.
 // Those paths lock the account before reading or appending the account ledger.
 // No account-locked path takes a payment-row lock, so payment -> account here
 // does not introduce a reverse lock-order cycle.
 var lockedAccountID string
 if e=tx.QueryRow(`SELECT id::text FROM accounts WHERE id=$1::uuid FOR UPDATE`,aid).Scan(&lockedAccountID);e!=nil{
  return fmt.Errorf("lock account before YooMoney credit: %w",e)
 }

 eventID,e:=newUUID(); if e!=nil{return e}
 res,e:=tx.Exec(`INSERT INTO payment_webhook_events(id,provider,provider_event_id,payload_sha256,processing_status) VALUES($1::uuid,'yoomoney',$2,$3,'received') ON CONFLICT(provider,provider_event_id) DO NOTHING`,eventID,n.OperationID,n.PayloadSHA256)
 if e!=nil{return fmt.Errorf("record webhook: %w",e)}; count,e:=res.RowsAffected(); if e!=nil{return e}
 if count==0 {
  // A repeated provider operation is idempotent only when the signed payload
  // is byte-for-byte equivalent. Reusing an operation ID with another payload
  // must not silently acknowledge a different payment.
  var previousPayload []byte
  if e=tx.QueryRow(`SELECT payload_sha256 FROM payment_webhook_events WHERE provider='yoomoney' AND provider_event_id=$1`,n.OperationID).Scan(&previousPayload);e!=nil{return fmt.Errorf("load duplicate webhook: %w",e)}
  if !bytes.Equal(previousPayload,n.PayloadSHA256){return ErrPaymentMismatch}
  return nil
 }
 _,e=tx.Exec(`UPDATE payments SET status='confirmed',provider_payment_id=$1,operation_reference=$1,confirmed_at=now() WHERE id=$2::uuid AND status='pending'`,n.OperationID,pid); if e!=nil{return fmt.Errorf("confirm payment: %w",e)}
 ledgerID,e:=newUUID(); if e!=nil{return e}
 _,e=tx.Exec(`INSERT INTO account_ledger(id,account_id,entry_type,amount_kopecks,currency,reference_type,reference_id,description) VALUES($1::uuid,$2::uuid,'top_up',$3,'RUB','payment',$4,'YooMoney top-up')`,ledgerID,aid,n.AmountKopecks,pid); if e!=nil{return fmt.Errorf("credit balance: %w",e)}
 _,e=tx.Exec(`UPDATE payment_webhook_events SET processing_status='processed',processed_at=now() WHERE provider='yoomoney' AND provider_event_id=$1`,n.OperationID); if e!=nil{return fmt.Errorf("finish webhook: %w",e)}
 auditID,e:=newUUID(); if e!=nil{return e}
 _,e=tx.Exec(`INSERT INTO account_audit_events(id,account_id,actor_type,actor_id,event_type,event_data) VALUES($1::uuid,$2::uuid,'payment_provider','yoomoney','payment.confirmed',jsonb_build_object('payment_id',$3::text,'operation_id',$4::text,'credited_kopecks',$5::bigint))`,auditID,aid,pid,n.OperationID,n.AmountKopecks); if e!=nil{return fmt.Errorf("audit payment: %w",e)}
 return tx.Commit()
}
