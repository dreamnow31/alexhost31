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

 "golang.org/x/crypto/bcrypt"
 "wg-turn-client/wdttimport"
)

var (
 ErrWDTTImportAlreadyCommitted=errors.New("WDTT import batch already committed")
 ErrWDTTImportSourceAlreadyImported=errors.New("WDTT source account already imported")
 ErrWDTTImportPlanInvalid=errors.New("WDTT import plan is unavailable or incompatible")
 ErrWDTTImportSelectionInvalid=errors.New("WDTT import selection is invalid")
 ErrPasswordSetupTokenInvalid=errors.New("password setup token is invalid or expired")
 ErrWDTTImportSourceNotFound=errors.New("WDTT imported source account not found")
 ErrImportedAccountAlreadyActive=errors.New("imported account is already active")
)
var (
 wdttFingerprintPattern=regexp.MustCompile("^[0-9a-f]{64}$")
 wdttIdempotencyPattern=regexp.MustCompile("^[A-Za-z0-9._:-]{16,128}$")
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


func validateWDTTImportPreviewUsers(users []wdttimport.PreviewUser)(string,string,int,error){
 if len(users)==0||len(users)>20{return "","",0,ErrWDTTImportSelectionInvalid}
 sourceSystem:=strings.TrimSpace(users[0].SourceSystem)
 if sourceSystem=="" {sourceSystem="wdtt"}
 sourceVersion:=strings.TrimSpace(users[0].SourceVersion)
 if sourceVersion=="" {sourceVersion="1.5.76"}
 if (sourceSystem!="wdtt"&&sourceSystem!="qwdtt")||len(sourceVersion)==0||len(sourceVersion)>32 {
  return "","",0,ErrWDTTImportSelectionInvalid
 }
 maxSourceDevices:=wdttimport.WDTTMaxDevices
 if sourceSystem=="qwdtt" {maxSourceDevices=wdttimport.QWDTTMaxDevices}
 seen:=map[string]bool{}
 for _,u:=range users{
  userSource:=strings.TrimSpace(u.SourceSystem)
  if userSource=="" {userSource="wdtt"}
  userVersion:=strings.TrimSpace(u.SourceVersion)
  if userVersion=="" {userVersion="1.5.76"}
  if userSource!=sourceSystem||userVersion!=sourceVersion {return "","",0,ErrWDTTImportSelectionInvalid}
  if seen[u.SourceKey]{return "","",0,ErrWDTTImportSelectionInvalid};seen[u.SourceKey]=true
  if !wdttFingerprintPattern.MatchString(u.SourceKey)||!usernamePattern.MatchString(u.Username)||!u.Importable||!u.ActiveKnown||u.ExpiryNeedsReview||
   u.SourceDeviceLimit<1||u.SourceDeviceLimit>maxSourceDevices||u.TargetDeviceLimit<1||u.TargetDeviceLimit>u.SourceDeviceLimit||
   u.BoundDevices<0||u.BoundDevices>u.TargetDeviceLimit||u.QuotaBytes<0||u.TrafficUsedBytes<0{
   return "","",0,ErrWDTTImportSelectionInvalid
  }
  if u.ExpiresAt!=nil&&u.ExpiresAt.IsZero(){return "","",0,ErrWDTTImportSelectionInvalid}
 }
 return sourceSystem,sourceVersion,maxSourceDevices,nil
}

func validateWDTTImportCommit(in WDTTImportCommitRequest)error{
 if strings.TrimSpace(in.PanelURL)==""||len(in.PanelURL)>2048||strings.TrimSpace(in.Username)==""||len(in.Username)>128||
  in.Password==""||len(in.Password)>1024||!planIDPattern.MatchString(in.PlanID)||!wdttIdempotencyPattern.MatchString(in.IdempotencyKey)||
  len(in.SelectedSourceKeys)==0||len(in.SelectedSourceKeys)>20{return ErrWDTTImportSelectionInvalid}
 seen:=map[string]bool{}
 for _,key:=range in.SelectedSourceKeys{if !wdttFingerprintPattern.MatchString(key)||seen[key]{return ErrWDTTImportSelectionInvalid};seen[key]=true}
 return nil
}

func(s *PostgresStore)ImportWDTTAccounts(ctx context.Context,namespace,planID,idempotencyKey string,actor AdminIdentity,requestID string,users []wdttimport.PreviewUser)(WDTTImportCommitResult,error){
 if strings.TrimSpace(namespace)==""||len(namespace)>512||!planIDPattern.MatchString(planID)||!wdttIdempotencyPattern.MatchString(idempotencyKey)||len(users)==0||len(users)>20||actor.ID==""{return WDTTImportCommitResult{},ErrWDTTImportSelectionInvalid}
 now:=time.Now().UTC()
 sourceSystem,sourceVersion,_,validationErr:=validateWDTTImportPreviewUsers(users)
 if validationErr!=nil{return WDTTImportCommitResult{},validationErr}
 tx,err:=s.db.BeginTx(ctx,nil);if err!=nil{return WDTTImportCommitResult{},fmt.Errorf("begin WDTT import transaction: %w",err)};defer tx.Rollback()
 if _,err=tx.ExecContext(ctx,`SELECT pg_advisory_xact_lock(hashtext($1))`,namespace);err!=nil{return WDTTImportCommitResult{},fmt.Errorf("lock WDTT import source: %w",err)}
 var already bool
 if err=tx.QueryRowContext(ctx,`SELECT EXISTS(SELECT 1 FROM wdtt_import_batches WHERE source_namespace=$1 AND idempotency_key=$2)`,namespace,idempotencyKey).Scan(&already);err!=nil{return WDTTImportCommitResult{},fmt.Errorf("check WDTT import idempotency: %w",err)}
 if already{return WDTTImportCommitResult{},ErrWDTTImportAlreadyCommitted}
 var planMax,planIncluded int;var extraPrice int64;var planActive bool;var archived sql.NullTime
 err=tx.QueryRowContext(ctx,`SELECT max_devices,included_devices,extra_device_monthly_kopecks,is_active,archived_at FROM plans WHERE id=$1 FOR SHARE`,planID).Scan(&planMax,&planIncluded,&extraPrice,&planActive,&archived)
 if errors.Is(err,sql.ErrNoRows){return WDTTImportCommitResult{},ErrWDTTImportPlanInvalid};if err!=nil{return WDTTImportCommitResult{},fmt.Errorf("load WDTT import plan: %w",err)}
 if !planActive||archived.Valid||planIncluded!=wdttimport.IncludedDevices||extraPrice!=wdttimport.ExtraDeviceMonthlyKopecks{return WDTTImportCommitResult{},ErrWDTTImportPlanInvalid}
 for _,u:=range users{if u.TargetDeviceLimit>planMax{return WDTTImportCommitResult{},ErrWDTTImportPlanInvalid}}
 for _,u:=range users{
  var duplicate bool
  if err=tx.QueryRowContext(ctx,`SELECT EXISTS(SELECT 1 FROM wdtt_import_records WHERE source_namespace=$1 AND source_fingerprint=$2)`,namespace,u.SourceKey).Scan(&duplicate);err!=nil{return WDTTImportCommitResult{},fmt.Errorf("check WDTT source duplicate: %w",err)}
  if duplicate{return WDTTImportCommitResult{},ErrWDTTImportSourceAlreadyImported}
 }
 batchID,err:=newUUID();if err!=nil{return WDTTImportCommitResult{},err}
 if _,err=tx.ExecContext(ctx,`INSERT INTO wdtt_import_batches(id,source_namespace,idempotency_key,source_version,plan_id,actor_admin_id,imported_count) VALUES($1::uuid,$2,$3,$4,$5,$6::uuid,$7)`,batchID,namespace,idempotencyKey,sourceVersion,planID,actor.ID,len(users));err!=nil{return WDTTImportCommitResult{},fmt.Errorf("create WDTT import batch: %w",err)}
 dummyPassword,err:=randomToken(32);if err!=nil{return WDTTImportCommitResult{},err}
 dummyHash,err:=bcrypt.GenerateFromPassword([]byte(dummyPassword),12);if err!=nil{return WDTTImportCommitResult{},fmt.Errorf("prepare imported account password state: %w",err)}
 result:=WDTTImportCommitResult{BatchID:batchID,Imported:len(users),Accounts:make([]WDTTImportAccountResult,0,len(users))}
 for _,u:=range users{
  var exists bool
  if err=tx.QueryRowContext(ctx,`SELECT EXISTS(SELECT 1 FROM accounts WHERE username_normalized=$1)`,u.Username).Scan(&exists);err!=nil{return WDTTImportCommitResult{},fmt.Errorf("check imported username: %w",err)}
  if exists{return WDTTImportCommitResult{},ErrWDTTImportSourceAlreadyImported}
  accountID,err:=newUUID();if err!=nil{return WDTTImportCommitResult{},err}
  subID,err:=newUUID();if err!=nil{return WDTTImportCommitResult{},err}
  setupToken,err:=randomToken(32);if err!=nil{return WDTTImportCommitResult{},err}
  tokenHash:=sha256.Sum256([]byte(setupToken));setupExpires:=now.Add(7*24*time.Hour)
  if _,err=tx.ExecContext(ctx,`INSERT INTO accounts(id,username,username_normalized,password_hash,is_active) VALUES($1::uuid,$2,$3,$4,FALSE)`,accountID,u.Username,u.Username,string(dummyHash));err!=nil{return WDTTImportCommitResult{},fmt.Errorf("create imported account: %w",err)}
  if _,err=tx.ExecContext(ctx,`INSERT INTO account_password_setup_tokens(token_hash,account_id,expires_at) VALUES($1,$2::uuid,$3)`,tokenHash[:],accountID,setupExpires);err!=nil{return WDTTImportCommitResult{},fmt.Errorf("create imported account setup token: %w",err)}
  status:="cancelled";startsAt:=now;var endsAt any
  if u.ExpiresAt!=nil{expiry:=u.ExpiresAt.UTC();endsAt=expiry;if !expiry.After(now){status="expired";startsAt=expiry}else if u.Active{status="active"}}else if u.Active{status="active"}
  var quota any;if u.QuotaBytes>0{quota=u.QuotaBytes}
  if _,err=tx.ExecContext(ctx,`INSERT INTO subscriptions(id,account_id,plan_id,status,starts_at,ends_at,traffic_quota_bytes,auto_renew,device_limit_snapshot) VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,FALSE,$8)`,subID,accountID,planID,status,startsAt,endsAt,quota,u.TargetDeviceLimit);err!=nil{return WDTTImportCommitResult{},fmt.Errorf("create imported subscription: %w",err)}
  metadata:=map[string]any{"source_system":sourceSystem,"display_name":u.DisplayName,"device_ids":u.DeviceIDs,"bound_devices":u.BoundDevices,"source_device_limit":u.SourceDeviceLimit,"source_active_devices":u.SourceActiveDevices,"source_vk_hash":u.SourceVkHash,"source_ports":u.SourcePorts,"max_down_mbps":u.MaxDownMbps,"max_up_mbps":u.MaxUpMbps,"traffic_used_bytes":u.TrafficUsedBytes,"traffic_used_known":u.TrafficUsedKnown,"quota_bytes":u.QuotaBytes,"requires_device_reenrollment":true}
  raw,err:=json.Marshal(metadata);if err!=nil{return WDTTImportCommitResult{},fmt.Errorf("encode WDTT import metadata: %w",err)}
  if _,err=tx.ExecContext(ctx,`INSERT INTO wdtt_import_records(source_namespace,source_fingerprint,batch_id,account_id,source_version,source_active,source_expires_at,metadata) VALUES($1,$2,$3::uuid,$4::uuid,$5,$6,$7,$8::jsonb)`,namespace,u.SourceKey,batchID,accountID,sourceVersion,u.Active,endsAt,string(raw));err!=nil{return WDTTImportCommitResult{},fmt.Errorf("record WDTT source mapping: %w",err)}
  auditData:=map[string]any{"source":sourceSystem,"source_version":sourceVersion,"source_fingerprint":u.SourceKey,"batch_id":batchID,"plan_id":planID,"subscription_status":status,"device_limit":u.TargetDeviceLimit}
  auditJSON,err:=json.Marshal(auditData);if err!=nil{return WDTTImportCommitResult{},err}
  auditID,err:=newUUID();if err!=nil{return WDTTImportCommitResult{},err}
  if _,err=tx.ExecContext(ctx,`INSERT INTO account_audit_events(id,account_id,actor_type,actor_id,event_type,event_data) VALUES($1::uuid,$2::uuid,'admin',$3,$4,$5::jsonb)`,auditID,accountID,actor.Email,"account.imported."+sourceSystem,string(auditJSON));err!=nil{return WDTTImportCommitResult{},fmt.Errorf("record imported account audit event: %w",err)}
  result.Accounts=append(result.Accounts,WDTTImportAccountResult{Username:u.Username,SetupToken:setupToken,SetupTokenExpiresAt:setupExpires,SourceFingerprint:u.SourceKey,RequiresDeviceReenrollment:true})
 }
 if err=insertAdminAudit(tx,actor,requestID,sourceSystem+"_import.completed","wdtt_import_batch",batchID,map[string]any{"source_namespace":namespace,"source_version":sourceVersion,"plan_id":planID,"imported_count":len(users)});err!=nil{return WDTTImportCommitResult{},fmt.Errorf("record WDTT batch audit event: %w",err)}
 if err=tx.Commit();err!=nil{return WDTTImportCommitResult{},fmt.Errorf("commit WDTT import batch: %w",err)}
 return result,nil
}

func(s *PostgresStore)ImportedAccountUsernameForSetupToken(token string)(string,error){
 if len(token)<32||len(token)>128{return "",ErrPasswordSetupTokenInvalid}
 tokenHash:=sha256.Sum256([]byte(token))
 var username string
 err:=s.db.QueryRow(`SELECT a.username FROM account_password_setup_tokens t JOIN accounts a ON a.id=t.account_id WHERE t.token_hash=$1 AND t.used_at IS NULL AND t.expires_at>now() AND a.is_active=FALSE`,tokenHash[:]).Scan(&username)
 if err!=nil{return "",ErrPasswordSetupTokenInvalid}
 return username,nil
}

func(s *PostgresStore)CompleteImportedAccountSetup(token,password string)error{
 if len(token)<32||len(token)>128||len(password)<12||len(password)>72{return ErrPasswordSetupTokenInvalid}
 tokenHash:=sha256.Sum256([]byte(token))
 tx,err:=s.db.Begin();if err!=nil{return fmt.Errorf("begin imported account setup: %w",err)};defer tx.Rollback()
 var accountID string
 if err=tx.QueryRow(`SELECT account_id::text FROM account_password_setup_tokens WHERE token_hash=$1`,tokenHash[:]).Scan(&accountID);err!=nil{return ErrPasswordSetupTokenInvalid}
 var active bool
 if err=tx.QueryRow(`SELECT is_active FROM accounts WHERE id=$1::uuid FOR UPDATE`,accountID).Scan(&active);err!=nil||active{return ErrPasswordSetupTokenInvalid}
 var expires time.Time;var used sql.NullTime
 if err=tx.QueryRow(`SELECT expires_at,used_at FROM account_password_setup_tokens WHERE token_hash=$1 AND account_id=$2::uuid FOR UPDATE`,tokenHash[:],accountID).Scan(&expires,&used);err!=nil||used.Valid||!time.Now().UTC().Before(expires){return ErrPasswordSetupTokenInvalid}
 hash,err:=bcrypt.GenerateFromPassword([]byte(password),12);if err!=nil{return fmt.Errorf("hash imported account password: %w",err)}
 if _,err=tx.Exec(`UPDATE accounts SET password_hash=$1,is_active=TRUE,updated_at=now() WHERE id=$2::uuid AND is_active=FALSE`,string(hash),accountID);err!=nil{return fmt.Errorf("activate imported account: %w",err)}
 marker,err:=tx.Exec(`UPDATE wdtt_import_records SET password_setup_completed_at=now() WHERE account_id=$1::uuid AND password_setup_completed_at IS NULL`,accountID);if err!=nil{return fmt.Errorf("mark imported account setup complete: %w",err)}
 marked,err:=marker.RowsAffected();if err!=nil||marked!=1{return ErrPasswordSetupTokenInvalid}
 if _,err=tx.Exec(`UPDATE account_password_setup_tokens SET used_at=now() WHERE token_hash=$1 AND used_at IS NULL`,tokenHash[:]);err!=nil{return fmt.Errorf("consume imported account setup token: %w",err)}
 if _,err=tx.Exec(`UPDATE account_password_setup_tokens SET used_at=now() WHERE account_id=$1::uuid AND token_hash<>$2 AND used_at IS NULL`,accountID,tokenHash[:]);err!=nil{return fmt.Errorf("invalidate other account setup tokens: %w",err)}
 auditID,err:=newUUID();if err!=nil{return err}
 if _,err=tx.Exec(`INSERT INTO account_audit_events(id,account_id,actor_type,actor_id,event_type,event_data) VALUES($1::uuid,$2::uuid,'account',$2,'account.password_setup_completed','{}'::jsonb)`,auditID,accountID);err!=nil{return fmt.Errorf("record imported account setup: %w",err)}
 return tx.Commit()
}

func(s *PostgresStore)ReissueImportedAccountSetupToken(namespace,fingerprint string,actor AdminIdentity,requestID string)(WDTTImportAccountResult,error){
 if strings.TrimSpace(namespace)==""||len(namespace)>512||!wdttFingerprintPattern.MatchString(fingerprint)||actor.ID==""{return WDTTImportAccountResult{},ErrWDTTImportSelectionInvalid}
 tx,err:=s.db.Begin();if err!=nil{return WDTTImportAccountResult{},fmt.Errorf("begin imported account token reissue: %w",err)};defer tx.Rollback()
 var accountID,username,sourceVersion string;var active bool;var completed sql.NullTime
 err=tx.QueryRow(`SELECT a.id::text,a.username,a.is_active,i.password_setup_completed_at,i.source_version FROM wdtt_import_records i JOIN accounts a ON a.id=i.account_id WHERE i.source_namespace=$1 AND i.source_fingerprint=$2 FOR UPDATE OF a`,namespace,fingerprint).Scan(&accountID,&username,&active,&completed,&sourceVersion)
 if errors.Is(err,sql.ErrNoRows){return WDTTImportAccountResult{},ErrWDTTImportSourceNotFound};if err!=nil{return WDTTImportAccountResult{},fmt.Errorf("load imported account for token reissue: %w",err)}
 if active||completed.Valid{return WDTTImportAccountResult{},ErrImportedAccountAlreadyActive}
 setupToken,err:=randomToken(32);if err!=nil{return WDTTImportAccountResult{},err}
 tokenHash:=sha256.Sum256([]byte(setupToken));expires:=time.Now().UTC().Add(7*24*time.Hour)
 if _,err=tx.Exec(`UPDATE account_password_setup_tokens SET used_at=now() WHERE account_id=$1::uuid AND used_at IS NULL`,accountID);err!=nil{return WDTTImportAccountResult{},fmt.Errorf("invalidate previous setup tokens: %w",err)}
 if _,err=tx.Exec(`INSERT INTO account_password_setup_tokens(token_hash,account_id,expires_at) VALUES($1,$2::uuid,$3)`,tokenHash[:],accountID,expires);err!=nil{return WDTTImportAccountResult{},fmt.Errorf("store replacement setup token: %w",err)}
 sourceSystem:="wdtt";if strings.HasPrefix(strings.ToLower(strings.TrimSpace(namespace)),"qwdtt+"){sourceSystem="qwdtt"}
 if err=insertAdminAudit(tx,actor,requestID,sourceSystem+"_import.setup_token_reissued","account",accountID,map[string]any{"source_fingerprint":fingerprint,"source_version":sourceVersion,"expires_at":expires});err!=nil{return WDTTImportAccountResult{},fmt.Errorf("audit setup token reissue: %w",err)}
 if err=tx.Commit();err!=nil{return WDTTImportAccountResult{},fmt.Errorf("commit setup token reissue: %w",err)}
 return WDTTImportAccountResult{Username:username,SetupToken:setupToken,SetupTokenExpiresAt:expires,SourceFingerprint:fingerprint,RequiresDeviceReenrollment:true},nil
}
