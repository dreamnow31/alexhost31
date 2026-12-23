package accountapi

import (
 "context"
 "crypto/sha256"
 "database/sql"
 "encoding/json"
 "errors"
 "fmt"
 "regexp"
 "strings"
 "time"

 "wg-turn-client/wdttimport"
 "golang.org/x/crypto/bcrypt"
)

var (
 ErrWDTTImportAlreadyCommitted = errors.New("WDTT import batch already committed")
 ErrWDTTImportSourceAlreadyImported = errors.New("WDTT source account already imported")
 ErrWDTTImportPlanInvalid = errors.New("WDTT import plan is unavailable or incompatible")
 ErrWDTTImportSelectionInvalid = errors.New("WDTT import selection is invalid")
 ErrPasswordSetupTokenInvalid = errors.New("password setup token is invalid or expired")
 ErrWDTTImportSourceNotFound = errors.New("WDTT imported source account not found")
 ErrImportedAccountAlreadyActive = errors.New("imported account is already active")
)

var (
 wdttFingerprintPattern=regexp.MustCompile(`^[0-9a-f]{64}package accountapi

import (
 "context"
 "crypto/sha256"
 "database/sql"
 "encoding/json"
 "errors"
 "fmt"
 "regexp"
 "strings"
 "time"

 "wg-turn-client/wdttimport"
 "golang.org/x/crypto/bcrypt"
)

var (
 ErrWDTTImportAlreadyCommitted = errors.New("WDTT import batch already committed")
 ErrWDTTImportSourceAlreadyImported = errors.New("WDTT source account already imported")
 ErrWDTTImportPlanInvalid = errors.New("WDTT import plan is unavailable or incompatible")
 ErrWDTTImportSelectionInvalid = errors.New("WDTT import selection is invalid")
 ErrPasswordSetupTokenInvalid = errors.New("password setup token is invalid or expired")
 ErrWDTTImportSourceNotFound = errors.New("WDTT imported source account not found")
 ErrImportedAccountAlreadyActive = errors.New("imported account is already active")
)

)
 wdttIdempotencyPattern=regexp.MustCompile(`^[A-Za-z0-9._:-]{16,128}package accountapi

import (
 "context"
 "crypto/sha256"
 "database/sql"
 "encoding/json"
 "errors"
 "fmt"
 "regexp"
 "strings"
 "time"

 "wg-turn-client/wdttimport"
 "golang.org/x/crypto/bcrypt"
)

var (
 ErrWDTTImportAlreadyCommitted = errors.New("WDTT import batch already committed")
 ErrWDTTImportSourceAlreadyImported = errors.New("WDTT source account already imported")
 ErrWDTTImportPlanInvalid = errors.New("WDTT import plan is unavailable or incompatible")
 ErrWDTTImportSelectionInvalid = errors.New("WDTT import selection is invalid")
 ErrPasswordSetupTokenInvalid = errors.New("password setup token is invalid or expired")
 ErrWDTTImportSourceNotFound = errors.New("WDTT imported source account not found")
 ErrImportedAccountAlreadyActive = errors.New("imported account is already active")
)

)
)

type WDTTImportCommitRequest struct {
 PanelURL string `json:"panel_url"`
 Username string `json:"username"`
 Password string `json:"password"`
 PlanID string `json:"plan_id"`
 IdempotencyKey string `json:"idempotency_key"`
 SelectedSourceKeys []string `json:"selected_source_keys"`
}

type WDTTImportAccountResult struct {
 Username string `json:"username"`
 SetupToken string `json:"setup_token"`
 SetupTokenExpiresAt time.Time `json:"setup_token_expires_at"`
 SourceFingerprint string `json:"source_fingerprint"`
 RequiresDeviceReenrollment bool `json:"requires_device_reenrollment"`
}

type WDTTImportCommitResult struct {
 BatchID string `json:"batch_id"`
 Imported int `json:"imported"`
 Accounts []WDTTImportAccountResult `json:"accounts"`
}

type WDTTImportCommitter interface {
 ImportWDTTAccounts(context.Context,string,string,string,AdminIdentity,string,[]wdttimport.PreviewUser)(WDTTImportCommitResult,error)
 CompleteImportedAccountSetup(string,string)error
 ReissueImportedAccountSetupToken(string,string,AdminIdentity,string)(WDTTImportAccountResult,error)
}

func validateWDTTImportCommit(in WDTTImportCommitRequest) error {
 if strings.TrimSpace(in.PanelURL)==""||len(in.PanelURL)>2048||strings.TrimSpace(in.Username)==""||len(in.Username)>128||in.Password==""||len(in.Password)>1024||
  !planIDPattern.MatchString(in.PlanID)||!wdttIdempotencyPattern.MatchString(in.IdempotencyKey)||len(in.SelectedSourceKeys)==0||len(in.SelectedSourceKeys)>20 {
  return ErrWDTTImportSelectionInvalid
 }
 seen:=make(map[string]bool,len(in.SelectedSourceKeys))
 for _,key:=range in.SelectedSourceKeys {
  if !wdttFingerprintPattern.MatchString(key)||seen[key] {return ErrWDTTImportSelectionInvalid}
  seen[key]=true
 }
 return nil
}

func(s *PostgresStore)ImportWDTTAccounts(ctx context.Context,namespace,planID,idempotencyKey string,actor AdminIdentity,requestID string,users []wdttimport.PreviewUser)(WDTTImportCommitResult,error){
 if strings.TrimSpace(namespace)==""||len(namespace)>512||!planIDPattern.MatchString(planID)||!wdttIdempotencyPattern.MatchString(idempotencyKey)||len(users)==0||len(users)>20||actor.ID=="" {
  return WDTTImportCommitResult{},ErrWDTTImportSelectionInvalid
 }
 now:=time.Now().UTC()
 seenSources:=make(map[string]bool,len(users))
 for _,u:=range users {
  if seenSources[u.SourceKey] {return WDTTImportCommitResult{},ErrWDTTImportSelectionInvalid};seenSources[u.SourceKey]=true
  if !wdttFingerprintPattern.MatchString(u.SourceKey)||!usernamePattern.MatchString(u.Username)||!u.Importable||!u.ActiveKnown||u.ExpiryNeedsReview||
   u.TargetDeviceLimit<1||u.TargetDeviceLimit>wdttimport.WDTTMaxDevices||u.BoundDevices<0||u.BoundDevices>u.TargetDeviceLimit||u.QuotaBytes<0||u.TrafficUsedBytes<0 {
   return WDTTImportCommitResult{},ErrWDTTImportSelectionInvalid
  }
  if u.ExpiresAt!=nil&&u.ExpiresAt.IsZero(){return WDTTImportCommitResult{},ErrWDTTImportSelectionInvalid}
 }
 tx,err:=s.db.BeginTx(ctx,nil);if err!=nil{return WDTTImportCommitResult{},fmt.Errorf("begin WDTT import transaction: %w",err)}
 defer tx.Rollback()
 if _,err=tx.ExecContext(ctx,`SELECT pg_advisory_xact_lock(hashtext($1))`,namespace);err!=nil{return WDTTImportCommitResult{},fmt.Errorf("lock WDTT import source: %w",err)}
 var already bool
 if err=tx.QueryRowContext(ctx,`SELECT EXISTS(SELECT 1 FROM wdtt_import_batches WHERE source_namespace=$1 AND idempotency_key=$2)`,namespace,idempotencyKey).Scan(&already);err!=nil{return WDTTImportCommitResult{},fmt.Errorf("check WDTT import idempotency: %w",err)}
 if already{return WDTTImportCommitResult{},ErrWDTTImportAlreadyCommitted}
 var planMax,planIncluded int
 var extraPrice int64
 var planActive bool
 var archived sql.NullTime
 err=tx.QueryRowContext(ctx,`SELECT max_devices,included_devices,extra_device_monthly_kopecks,is_active,archived_at FROM plans WHERE id=$1 FOR SHARE`,planID).Scan(&planMax,&planIncluded,&extraPrice,&planActive,&archived)
 if errors.Is(err,sql.ErrNoRows){return WDTTImportCommitResult{},ErrWDTTImportPlanInvalid}
 if err!=nil{return WDTTImportCommitResult{},fmt.Errorf("load WDTT import plan: %w",err)}
 if !planActive||archived.Valid||planIncluded!=wdttimport.IncludedDevices||extraPrice!=wdttimport.ExtraDeviceMonthlyKopecks{return WDTTImportCommitResult{},ErrWDTTImportPlanInvalid}
 for _,u:=range users {if u.TargetDeviceLimit>planMax{return WDTTImportCommitResult{},ErrWDTTImportPlanInvalid}}
 var duplicate bool
 for _,u:=range users {
  if err=tx.QueryRowContext(ctx,`SELECT EXISTS(SELECT 1 FROM wdtt_import_records WHERE source_namespace=$1 AND source_fingerprint=$2)`,namespace,u.SourceKey).Scan(&duplicate);err!=nil{return WDTTImportCommitResult{},fmt.Errorf("check WDTT source duplicate: %w",err)}
  if duplicate{return WDTTImportCommitResult{},ErrWDTTImportSourceAlreadyImported}
 }
 batchID,err:=newUUID();if err!=nil{return WDTTImportCommitResult{},err}
 _,err=tx.ExecContext(ctx,`INSERT INTO wdtt_import_batches(id,source_namespace,idempotency_key,source_version,plan_id,actor_admin_id,imported_count)
 VALUES($1::uuid,$2,$3,'1.5.76',$4,$5::uuid,$6)`,batchID,namespace,idempotencyKey,planID,actor.ID,len(users))
 if err!=nil{return WDTTImportCommitResult{},fmt.Errorf("create WDTT import batch: %w",err)}
 dummyPassword,err:=randomToken(32);if err!=nil{return WDTTImportCommitResult{},err}
 dummyHash,err:=bcrypt.GenerateFromPassword([]byte(dummyPassword),12);if err!=nil{return WDTTImportCommitResult{},fmt.Errorf("prepare imported account password state: %w",err)}
 result:=WDTTImportCommitResult{BatchID:batchID,Imported:len(users),Accounts:make([]WDTTImportAccountResult,0,len(users))}
 for _,u:=range users {
  var usernameExists bool
  if err=tx.QueryRowContext(ctx,`SELECT EXISTS(SELECT 1 FROM accounts WHERE username_normalized=$1)`,u.Username).Scan(&usernameExists);err!=nil{return WDTTImportCommitResult{},fmt.Errorf("check imported username: %w",err)}
  if usernameExists{return WDTTImportCommitResult{},ErrWDTTImportSourceAlreadyImported}
  accountID,err:=newUUID();if err!=nil{return WDTTImportCommitResult{},err}
  subscriptionID,err:=newUUID();if err!=nil{return WDTTImportCommitResult{},err}
  setupToken,err:=randomToken(32);if err!=nil{return WDTTImportCommitResult{},err}
  tokenHash:=sha256.Sum256([]byte(setupToken))
  setupExpires:=now.Add(7*24*time.Hour)
  if _,err=tx.ExecContext(ctx,`INSERT INTO accounts(id,username,username_normalized,password_hash,is_active)
   VALUES($1::uuid,$2,$3,$4,FALSE)`,accountID,u.Username,u.Username,string(dummyHash));err!=nil{return WDTTImportCommitResult{},fmt.Errorf("create imported account: %w",err)}
  if _,err=tx.ExecContext(ctx,`INSERT INTO account_password_setup_tokens(token_hash,account_id,expires_at)
   VALUES($1,$2::uuid,$3)`,tokenHash[:],accountID,setupExpires);err!=nil{return WDTTImportCommitResult{},fmt.Errorf("create imported account setup token: %w",err)}
  subscriptionStatus:="cancelled"
  startsAt:=now
  var endsAt any
  if u.ExpiresAt!=nil {
   expiry:=u.ExpiresAt.UTC()
   endsAt=expiry
   if !expiry.After(now){subscriptionStatus="expired";startsAt=expiry
   } else if u.Active {subscriptionStatus="active"}
  } else if u.Active {subscriptionStatus="active"}
  var quota any
  if u.QuotaBytes>0 {quota=u.QuotaBytes}
  if _,err=tx.ExecContext(ctx,`INSERT INTO subscriptions(id,account_id,plan_id,status,starts_at,ends_at,traffic_quota_bytes,auto_renew,device_limit_snapshot)
   VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,FALSE,$8)`,subscriptionID,accountID,planID,subscriptionStatus,startsAt,endsAt,quota,u.TargetDeviceLimit);err!=nil{return WDTTImportCommitResult{},fmt.Errorf("create imported subscription: %w",err)}
  metadata:=map[string]any{
   "display_name":u.DisplayName,"device_ids":u.DeviceIDs,"bound_devices":u.BoundDevices,
   "source_device_limit":u.SourceDeviceLimit,"max_down_mbps":u.MaxDownMbps,"max_up_mbps":u.MaxUpMbps,
   "traffic_used_bytes":u.TrafficUsedBytes,"traffic_used_known":u.TrafficUsedKnown,"quota_bytes":u.QuotaBytes,
   "requires_device_reenrollment":true,
  }
  raw,err:=json.Marshal(metadata);if err!=nil{return WDTTImportCommitResult{},fmt.Errorf("encode WDTT import metadata: %w",err)}
  if _,err=tx.ExecContext(ctx,`INSERT INTO wdtt_import_records(source_namespace,source_fingerprint,batch_id,account_id,source_version,source_active,source_expires_at,metadata)
   VALUES($1,$2,$3::uuid,$4::uuid,'1.5.76',$5,$6,$7::jsonb)`,namespace,u.SourceKey,batchID,accountID,u.Active,endsAt,string(raw));err!=nil{return WDTTImportCommitResult{},fmt.Errorf("record WDTT source mapping: %w",err)}
  auditData:=map[string]any{"source":"wdtt","source_version":"1.5.76","source_fingerprint":u.SourceKey,"batch_id":batchID,"plan_id":planID,"subscription_status":subscriptionStatus,"device_limit":u.TargetDeviceLimit}
  auditJSON,err:=json.Marshal(auditData);if err!=nil{return WDTTImportCommitResult{},err}
  auditID,err:=newUUID();if err!=nil{return WDTTImportCommitResult{},err}
  if _,err=tx.ExecContext(ctx,`INSERT INTO account_audit_events(id,account_id,actor_type,actor_id,event_type,event_data)
   VALUES($1::uuid,$2::uuid,'admin',$3,'account.imported.wdtt',$4::jsonb)`,auditID,accountID,actor.Email,string(auditJSON));err!=nil{return WDTTImportCommitResult{},fmt.Errorf("record imported account audit event: %w",err)}
  result.Accounts=append(result.Accounts,WDTTImportAccountResult{Username:u.Username,SetupToken:setupToken,SetupTokenExpiresAt:setupExpires,SourceFingerprint:u.SourceKey,RequiresDeviceReenrollment:true})
 }
 if err=insertAdminAudit(tx,actor,requestID,"wdtt_import.completed","wdtt_import_batch",batchID,map[string]any{"source_namespace":namespace,"source_version":"1.5.76","plan_id":planID,"imported_count":len(users)});err!=nil{return WDTTImportCommitResult{},fmt.Errorf("record WDTT batch audit event: %w",err)}
 if err=tx.Commit();err!=nil{return WDTTImportCommitResult{},fmt.Errorf("commit WDTT import batch: %w",err)}
 return result,nil
}

func(s *PostgresStore)CompleteImportedAccountSetup(token,password string)error{
 if len(token)<32||len(token)>128||len(password)<12||len(password)>72{return ErrPasswordSetupTokenInvalid}
 tokenHash:=sha256.Sum256([]byte(token))
 tx,err:=s.db.Begin();if err!=nil{return fmt.Errorf("begin imported account setup: %w",err)}
 defer tx.Rollback()
 var accountID string
 if err=tx.QueryRow(`SELECT account_id::text FROM account_password_setup_tokens WHERE token_hash=$1`,tokenHash[:]).Scan(&accountID);err!=nil{return ErrPasswordSetupTokenInvalid}
 var accountActive bool
 if err=tx.QueryRow(`SELECT is_active FROM accounts WHERE id=$1::uuid FOR UPDATE`,accountID).Scan(&accountActive);err!=nil||accountActive{return ErrPasswordSetupTokenInvalid}
 var expiresAt time.Time
 var usedAt sql.NullTime
 err=tx.QueryRow(`SELECT expires_at,used_at FROM account_password_setup_tokens WHERE token_hash=$1 AND account_id=$2::uuid FOR UPDATE`,tokenHash[:],accountID).Scan(&expiresAt,&usedAt)
 if err!=nil||usedAt.Valid||!time.Now().UTC().Before(expiresAt){return ErrPasswordSetupTokenInvalid}
 hash,err:=bcrypt.GenerateFromPassword([]byte(password),12);if err!=nil{return fmt.Errorf("hash imported account password: %w",err)}
 if _,err=tx.Exec(`UPDATE accounts SET password_hash=$1,is_active=TRUE,updated_at=now() WHERE id=$2::uuid AND is_active=FALSE`,string(hash),accountID);err!=nil{return fmt.Errorf("activate imported account: %w",err)}
 marker,err:=tx.Exec(`UPDATE wdtt_import_records SET password_setup_completed_at=now() WHERE account_id=$1::uuid AND password_setup_completed_at IS NULL`,accountID)
 if err!=nil{return fmt.Errorf("mark imported account setup complete: %w",err)}
 marked,err:=marker.RowsAffected();if err!=nil||marked!=1{return ErrPasswordSetupTokenInvalid}
 if _,err=tx.Exec(`UPDATE account_password_setup_tokens SET used_at=now() WHERE token_hash=$1 AND used_at IS NULL`,tokenHash[:]);err!=nil{return fmt.Errorf("consume imported account setup token: %w",err)}
 if _,err=tx.Exec(`UPDATE account_password_setup_tokens SET used_at=now() WHERE account_id=$1::uuid AND token_hash<>$2 AND used_at IS NULL`,accountID,tokenHash[:]);err!=nil{return fmt.Errorf("invalidate other account setup tokens: %w",err)}
 auditID,err:=newUUID();if err!=nil{return err}
 if _,err=tx.Exec(`INSERT INTO account_audit_events(id,account_id,actor_type,actor_id,event_type,event_data)
  VALUES($1::uuid,$2::uuid,'account',$2,'account.password_setup_completed','{}'::jsonb)`,auditID,accountID);err!=nil{return fmt.Errorf("record imported account setup: %w",err)}
 return tx.Commit()
}


func(s *PostgresStore)ReissueImportedAccountSetupToken(namespace,fingerprint string,actor AdminIdentity,requestID string)(WDTTImportAccountResult,error){
 if strings.TrimSpace(namespace)==""||len(namespace)>512||!wdttFingerprintPattern.MatchString(fingerprint)||actor.ID=="" {
  return WDTTImportAccountResult{},ErrWDTTImportSelectionInvalid
 }
 tx,err:=s.db.Begin();if err!=nil{return WDTTImportAccountResult{},fmt.Errorf("begin imported account token reissue: %w",err)}
 defer tx.Rollback()
 var accountID,username string
 var active bool
 var setupCompleted sql.NullTime
 err=tx.QueryRow(`SELECT a.id::text,a.username,a.is_active,i.password_setup_completed_at FROM wdtt_import_records i JOIN accounts a ON a.id=i.account_id
  WHERE i.source_namespace=$1 AND i.source_fingerprint=$2 FOR UPDATE OF a`,namespace,fingerprint).Scan(&accountID,&username,&active,&setupCompleted)
 if errors.Is(err,sql.ErrNoRows){return WDTTImportAccountResult{},ErrWDTTImportSourceNotFound}
 if err!=nil{return WDTTImportAccountResult{},fmt.Errorf("load imported account for token reissue: %w",err)}
 if active||setupCompleted.Valid{return WDTTImportAccountResult{},ErrImportedAccountAlreadyActive}
 setupToken,err:=randomToken(32);if err!=nil{return WDTTImportAccountResult{},err}
 tokenHash:=sha256.Sum256([]byte(setupToken))
 expires:=time.Now().UTC().Add(7*24*time.Hour)
 if _,err=tx.Exec(`UPDATE account_password_setup_tokens SET used_at=now() WHERE account_id=$1::uuid AND used_at IS NULL`,accountID);err!=nil{return WDTTImportAccountResult{},fmt.Errorf("invalidate previous setup tokens: %w",err)}
 if _,err=tx.Exec(`INSERT INTO account_password_setup_tokens(token_hash,account_id,expires_at) VALUES($1,$2::uuid,$3)`,tokenHash[:],accountID,expires);err!=nil{return WDTTImportAccountResult{},fmt.Errorf("store replacement setup token: %w",err)}
 if err=insertAdminAudit(tx,actor,requestID,"wdtt_import.setup_token_reissued","account",accountID,map[string]any{"source_fingerprint":fingerprint,"expires_at":expires});err!=nil{return WDTTImportAccountResult{},fmt.Errorf("audit setup token reissue: %w",err)}
 if err=tx.Commit();err!=nil{return WDTTImportAccountResult{},fmt.Errorf("commit setup token reissue: %w",err)}
 return WDTTImportAccountResult{Username:username,SetupToken:setupToken,SetupTokenExpiresAt:expires,SourceFingerprint:fingerprint,RequiresDeviceReenrollment:true},nil
}
