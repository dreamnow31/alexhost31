package accountapi

import (
 "context"
 "crypto/sha256"
 "database/sql"
 "encoding/json"
 "errors"
 "fmt"
 "regexp"
 "sort"
 "strings"
 "time"

 "golang.org/x/crypto/bcrypt"
 "wg-turn-client/wdttimport"
)

var (
 ErrWDTTImportAlreadyCommitted=errors.New("WDTT import batch already committed")
 ErrWDTTImportSourceAlreadyImported=errors.New("WDTT source account already imported")
 ErrWDTTImportPlanInvalid=errors.New("WDTT import plan is unavailable or incompatible")
 ErrWDTTImportUsernameConflict=errors.New("WDTT import destination username already exists")
 ErrWDTTImportSelectionInvalid=errors.New("WDTT import selection is invalid")
 ErrPasswordSetupTokenInvalid=errors.New("password setup token is invalid or expired")
 ErrWDTTImportSourceNotFound=errors.New("WDTT imported source account not found")
 ErrImportedAccountAlreadyActive=errors.New("imported account is already active")
)
var (
 wdttFingerprintPattern=regexp.MustCompile("^[0-9a-f]{64}$")
 wdttIdempotencyPattern=regexp.MustCompile("^[A-Za-z0-9._:-]{16,128}$")
)

type WDTTImportUserOverride struct {
 SourceFingerprint string `json:"source_fingerprint"`
 Username string `json:"username"`
 PlanID string `json:"plan_id,omitempty"`
 ExpiresAt *string `json:"expires_at"`
 TargetDeviceLimit *int `json:"target_device_limit"`
 QuotaBytes *int64 `json:"quota_bytes"`
}

type WDTTImportCommitUser struct {
 Source wdttimport.PreviewUser
 Target wdttimport.PreviewUser
 PlanID string
}

type WDTTImportCommitRequest struct {
 PanelURL string `json:"panel_url"`
 Username string `json:"username"`
 Password string `json:"password"`
 PlanID string `json:"plan_id"`
 IdempotencyKey string `json:"idempotency_key"`
 SelectedSourceKeys []string `json:"selected_source_keys"`
 UserOverrides []WDTTImportUserOverride `json:"user_overrides,omitempty"`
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
 ImportWDTTAccounts(context.Context,string,string,string,AdminIdentity,string,[]WDTTImportCommitUser)(WDTTImportCommitResult,error)
 CompleteImportedAccountSetup(string,string)error
 ReissueImportedAccountSetupToken(string,string,AdminIdentity,string)(WDTTImportAccountResult,error)
}

func validateWDTTImportCommit(in WDTTImportCommitRequest)error{
 if strings.TrimSpace(in.PanelURL)==""||len(in.PanelURL)>2048||strings.TrimSpace(in.Username)==""||len(in.Username)>128||
  in.Password==""||len(in.Password)>1024||!planIDPattern.MatchString(in.PlanID)||!wdttIdempotencyPattern.MatchString(in.IdempotencyKey)||
  len(in.SelectedSourceKeys)==0||len(in.SelectedSourceKeys)>20{return ErrWDTTImportSelectionInvalid}
 seen:=map[string]bool{}
 for _,key:=range in.SelectedSourceKeys{if !wdttFingerprintPattern.MatchString(key)||seen[key]{return ErrWDTTImportSelectionInvalid};seen[key]=true}
 if len(in.UserOverrides)>0 {
  if len(in.UserOverrides)!=len(in.SelectedSourceKeys){return ErrWDTTImportSelectionInvalid}
  overrideKeys:=map[string]bool{}
  usernames:=map[string]bool{}
  for _,override:=range in.UserOverrides{
   if !wdttFingerprintPattern.MatchString(override.SourceFingerprint)||!seen[override.SourceFingerprint]||overrideKeys[override.SourceFingerprint]||
    !usernamePattern.MatchString(override.Username)||usernames[strings.ToLower(override.Username)]||
    (override.PlanID!=""&&!planIDPattern.MatchString(override.PlanID))||
    override.TargetDeviceLimit==nil||*override.TargetDeviceLimit<1||*override.TargetDeviceLimit>wdttimport.WDTTMaxDevices||override.QuotaBytes==nil||*override.QuotaBytes<0||
    override.ExpiresAt==nil||len(*override.ExpiresAt)>64 {
    return ErrWDTTImportSelectionInvalid
   }
   if *override.ExpiresAt!="" {if _,err:=time.Parse(time.RFC3339,*override.ExpiresAt);err!=nil{return ErrWDTTImportSelectionInvalid}}
   overrideKeys[override.SourceFingerprint]=true
   usernames[strings.ToLower(override.Username)]=true
  }
 }
 return nil
}

func (s *PostgresStore) ImportWDTTAccounts(ctx context.Context, namespace, planID, idempotencyKey string, actor AdminIdentity, requestID string, users []WDTTImportCommitUser) (WDTTImportCommitResult, error) {
	if strings.TrimSpace(namespace) == "" || len(namespace) > 512 || !planIDPattern.MatchString(planID) ||
		!wdttIdempotencyPattern.MatchString(idempotencyKey) || len(users) == 0 || len(users) > 20 || actor.ID == "" {
		return WDTTImportCommitResult{}, ErrWDTTImportSelectionInvalid
	}
	now := time.Now().UTC()
	seenSources := map[string]bool{}
	seenUsernames := map[string]bool{}
	for _, entry := range users {
		source, target := entry.Source, entry.Target
		targetPlanID := entry.PlanID
		if targetPlanID == "" {
			targetPlanID = planID
		}
		if source.SourceKey != target.SourceKey || seenSources[source.SourceKey] ||
			!wdttFingerprintPattern.MatchString(source.SourceKey) || !usernamePattern.MatchString(target.Username) ||
			seenUsernames[strings.ToLower(target.Username)] || !source.Importable || !source.ActiveKnown || !source.Active ||
			source.ExpiryNeedsReview || target.TargetDeviceLimit < 1 ||
			target.TargetDeviceLimit > wdttimport.WDTTMaxDevices || target.BoundDevices < 0 ||
			target.BoundDevices > target.TargetDeviceLimit || target.QuotaBytes < 0 ||
			target.TrafficUsedBytes < 0 || !planIDPattern.MatchString(targetPlanID) {
			return WDTTImportCommitResult{}, ErrWDTTImportSelectionInvalid
		}
		if target.ExpiresAt != nil && target.ExpiresAt.IsZero() {
			return WDTTImportCommitResult{}, ErrWDTTImportSelectionInvalid
		}
		seenSources[source.SourceKey] = true
		seenUsernames[strings.ToLower(target.Username)] = true
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return WDTTImportCommitResult{}, fmt.Errorf("begin WDTT import transaction: %w", err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, namespace); err != nil {
		return WDTTImportCommitResult{}, fmt.Errorf("lock WDTT import source: %w", err)
	}
	var already bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM wdtt_import_batches WHERE source_namespace=$1 AND idempotency_key=$2)`, namespace, idempotencyKey).Scan(&already); err != nil {
		return WDTTImportCommitResult{}, fmt.Errorf("check WDTT import idempotency: %w", err)
	}
	if already {
		return WDTTImportCommitResult{}, ErrWDTTImportAlreadyCommitted
	}
	type planInfo struct {
		maxDevices int
		includedDevices int
		extraDevicePrice int64
		active bool
		archived sql.NullTime
	}
	plans := make(map[string]planInfo)
	planIDs := []string{planID}
	for _, entry := range users {
		id := entry.PlanID
		if id == "" {
			id = planID
		}
		planIDs = append(planIDs, id)
	}
	for _, id := range planIDs {
		if _, ok := plans[id]; ok {
			continue
		}
		var info planInfo
		err = tx.QueryRowContext(ctx, `SELECT max_devices,included_devices,extra_device_monthly_kopecks,is_active,archived_at FROM plans WHERE id=$1 FOR SHARE`, id).
			Scan(&info.maxDevices, &info.includedDevices, &info.extraDevicePrice, &info.active, &info.archived)
		if errors.Is(err, sql.ErrNoRows) {
			return WDTTImportCommitResult{}, ErrWDTTImportPlanInvalid
		}
		if err != nil {
			return WDTTImportCommitResult{}, fmt.Errorf("load WDTT import plan: %w", err)
		}
		if !info.active || info.archived.Valid || info.includedDevices != wdttimport.IncludedDevices ||
			info.extraDevicePrice != wdttimport.ExtraDeviceMonthlyKopecks {
			return WDTTImportCommitResult{}, ErrWDTTImportPlanInvalid
		}
		plans[id] = info
	}
	for _, entry := range users {
		id := entry.PlanID
		if id == "" {
			id = planID
		}
		if entry.Target.TargetDeviceLimit > plans[id].maxDevices {
			return WDTTImportCommitResult{}, ErrWDTTImportPlanInvalid
		}
	}
	for _, entry := range users {
		var duplicate bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM wdtt_import_records WHERE source_namespace=$1 AND source_fingerprint=$2)`, namespace, entry.Source.SourceKey).Scan(&duplicate); err != nil {
			return WDTTImportCommitResult{}, fmt.Errorf("check WDTT source duplicate: %w", err)
		}
		if duplicate {
			return WDTTImportCommitResult{}, ErrWDTTImportSourceAlreadyImported
		}
	}
	batchID, err := newUUID()
	if err != nil {
		return WDTTImportCommitResult{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO wdtt_import_batches(id,source_namespace,idempotency_key,source_version,plan_id,actor_admin_id,imported_count) VALUES($1::uuid,$2,$3,'1.5.76',$4,$5::uuid,$6)`, batchID, namespace, idempotencyKey, planID, actor.ID, len(users)); err != nil {
		return WDTTImportCommitResult{}, fmt.Errorf("create WDTT import batch: %w", err)
	}
	dummyPassword, err := randomToken(32)
	if err != nil {
		return WDTTImportCommitResult{}, err
	}
	dummyHash, err := bcrypt.GenerateFromPassword([]byte(dummyPassword), 12)
	if err != nil {
		return WDTTImportCommitResult{}, fmt.Errorf("prepare imported account password state: %w", err)
	}
	result := WDTTImportCommitResult{BatchID: batchID, Imported: len(users), Accounts: make([]WDTTImportAccountResult, 0, len(users))}
	usedPlanIDs := map[string]bool{}
	for _, entry := range users {
		source, target := entry.Source, entry.Target
		targetPlanID := entry.PlanID
		if targetPlanID == "" {
			targetPlanID = planID
		}
		plan := plans[targetPlanID]
		usedPlanIDs[targetPlanID] = true
		var exists bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM accounts WHERE username_normalized=$1)`, strings.ToLower(target.Username)).Scan(&exists); err != nil {
			return WDTTImportCommitResult{}, fmt.Errorf("check imported username: %w", err)
		}
		if exists {
			return WDTTImportCommitResult{}, ErrWDTTImportUsernameConflict
		}
		accountID, err := newUUID()
		if err != nil {
			return WDTTImportCommitResult{}, err
		}
		subID, err := newUUID()
		if err != nil {
			return WDTTImportCommitResult{}, err
		}
		setupToken, err := randomToken(32)
		if err != nil {
			return WDTTImportCommitResult{}, err
		}
		tokenHash := sha256.Sum256([]byte(setupToken))
		setupExpires := now.Add(7 * 24 * time.Hour)
		if _, err = tx.ExecContext(ctx, `INSERT INTO accounts(id,username,username_normalized,password_hash,is_active) VALUES($1::uuid,$2,$3,$4,FALSE)`, accountID, target.Username, strings.ToLower(target.Username), string(dummyHash)); err != nil {
			return WDTTImportCommitResult{}, fmt.Errorf("create imported account: %w", err)
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO account_password_setup_tokens(token_hash,account_id,expires_at) VALUES($1,$2::uuid,$3)`, tokenHash[:], accountID, setupExpires); err != nil {
			return WDTTImportCommitResult{}, fmt.Errorf("create imported account setup token: %w", err)
		}
		status := "cancelled"
		startsAt := now
		var endsAt any
		if target.ExpiresAt != nil {
			expiry := target.ExpiresAt.UTC()
			endsAt = expiry
			if !expiry.After(now) {
				status = "expired"
				startsAt = expiry
			} else if target.Active {
				status = "active"
			}
		} else if target.Active {
			status = "active"
		}
		var quota any
		if target.QuotaBytes > 0 {
			quota = target.QuotaBytes
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO subscriptions(id,account_id,plan_id,status,starts_at,ends_at,traffic_quota_bytes,auto_renew,device_limit_snapshot) VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,FALSE,$8)`, subID, accountID, targetPlanID, status, startsAt, endsAt, quota, target.TargetDeviceLimit); err != nil {
			return WDTTImportCommitResult{}, fmt.Errorf("create imported subscription: %w", err)
		}
		billableDevices := max(0, target.BoundDevices-plan.includedDevices)
		extraDeviceMonthlyKopecks := int64(billableDevices) * plan.extraDevicePrice
		metadata := map[string]any{
			"display_name": target.DisplayName,
			"device_ids": target.DeviceIDs,
			"bound_devices": target.BoundDevices,
			"source_device_limit": source.SourceDeviceLimit,
			"max_down_mbps": source.MaxDownMbps,
			"max_up_mbps": source.MaxUpMbps,
			"traffic_used_bytes": source.TrafficUsedBytes,
			"traffic_used_known": source.TrafficUsedKnown,
			"source_quota_bytes": source.QuotaBytes,
			"effective_quota_bytes": target.QuotaBytes,
			"effective_target_device_limit": target.TargetDeviceLimit,
			"billable_devices": billableDevices,
			"extra_device_monthly_kopecks": extraDeviceMonthlyKopecks,
			"source_username": source.Username,
			"effective_username": target.Username,
			"source_expires_at": source.ExpiresAt,
			"effective_expires_at": target.ExpiresAt,
			"effective_plan_id": targetPlanID,
			"requires_device_reenrollment": true,
		}
		raw, err := json.Marshal(metadata)
		if err != nil {
			return WDTTImportCommitResult{}, fmt.Errorf("encode WDTT import metadata: %w", err)
		}
		var sourceExpiresAt any
		if source.ExpiresAt != nil {
			sourceExpiresAt = source.ExpiresAt.UTC()
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO wdtt_import_records(source_namespace,source_fingerprint,batch_id,account_id,source_version,source_active,source_expires_at,metadata) VALUES($1,$2,$3::uuid,$4::uuid,'1.5.76',$5,$6,$7::jsonb)`, namespace, source.SourceKey, batchID, accountID, source.Active, sourceExpiresAt, string(raw)); err != nil {
			return WDTTImportCommitResult{}, fmt.Errorf("record WDTT source mapping: %w", err)
		}
		auditData := map[string]any{
			"source": "wdtt",
			"source_version": "1.5.76",
			"source_fingerprint": source.SourceKey,
			"batch_id": batchID,
			"plan_id": targetPlanID,
			"subscription_status": status,
			"device_limit": target.TargetDeviceLimit,
			"source_username": source.Username,
			"effective_username": target.Username,
			"source_expires_at": source.ExpiresAt,
			"effective_expires_at": target.ExpiresAt,
			"effective_quota_bytes": target.QuotaBytes,
		}
		auditJSON, err := json.Marshal(auditData)
		if err != nil {
			return WDTTImportCommitResult{}, err
		}
		auditID, err := newUUID()
		if err != nil {
			return WDTTImportCommitResult{}, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO account_audit_events(id,account_id,actor_type,actor_id,event_type,event_data) VALUES($1::uuid,$2::uuid,'admin',$3,'account.imported.wdtt',$4::jsonb)`, auditID, accountID, actor.Email, string(auditJSON)); err != nil {
			return WDTTImportCommitResult{}, fmt.Errorf("record imported account audit event: %w", err)
		}
		result.Accounts = append(result.Accounts, WDTTImportAccountResult{
			Username: target.Username,
			SetupToken: setupToken,
			SetupTokenExpiresAt: setupExpires,
			SourceFingerprint: source.SourceKey,
			RequiresDeviceReenrollment: true,
		})
	}
	planIDsUsed := make([]string, 0, len(usedPlanIDs))
	for id := range usedPlanIDs {
		planIDsUsed = append(planIDsUsed, id)
	}
	sort.Strings(planIDsUsed)
	if err = insertAdminAudit(tx, actor, requestID, "wdtt_import.completed", "wdtt_import_batch", batchID, map[string]any{
		"source_namespace": namespace,
		"source_version": "1.5.76",
		"default_plan_id": planID,
		"plan_ids": planIDsUsed,
		"imported_count": len(users),
	}); err != nil {
		return WDTTImportCommitResult{}, fmt.Errorf("record WDTT batch audit event: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return WDTTImportCommitResult{}, fmt.Errorf("commit WDTT import batch: %w", err)
	}
	return result, nil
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
 var accountID,username string;var active bool;var completed sql.NullTime
 err=tx.QueryRow(`SELECT a.id::text,a.username,a.is_active,i.password_setup_completed_at FROM wdtt_import_records i JOIN accounts a ON a.id=i.account_id WHERE i.source_namespace=$1 AND i.source_fingerprint=$2 FOR UPDATE OF a`,namespace,fingerprint).Scan(&accountID,&username,&active,&completed)
 if errors.Is(err,sql.ErrNoRows){return WDTTImportAccountResult{},ErrWDTTImportSourceNotFound};if err!=nil{return WDTTImportAccountResult{},fmt.Errorf("load imported account for token reissue: %w",err)}
 if active||completed.Valid{return WDTTImportAccountResult{},ErrImportedAccountAlreadyActive}
 setupToken,err:=randomToken(32);if err!=nil{return WDTTImportAccountResult{},err}
 tokenHash:=sha256.Sum256([]byte(setupToken));expires:=time.Now().UTC().Add(7*24*time.Hour)
 if _,err=tx.Exec(`UPDATE account_password_setup_tokens SET used_at=now() WHERE account_id=$1::uuid AND used_at IS NULL`,accountID);err!=nil{return WDTTImportAccountResult{},fmt.Errorf("invalidate previous setup tokens: %w",err)}
 if _,err=tx.Exec(`INSERT INTO account_password_setup_tokens(token_hash,account_id,expires_at) VALUES($1,$2::uuid,$3)`,tokenHash[:],accountID,expires);err!=nil{return WDTTImportAccountResult{},fmt.Errorf("store replacement setup token: %w",err)}
 if err=insertAdminAudit(tx,actor,requestID,"wdtt_import.setup_token_reissued","account",accountID,map[string]any{"source_fingerprint":fingerprint,"expires_at":expires});err!=nil{return WDTTImportAccountResult{},fmt.Errorf("audit setup token reissue: %w",err)}
 if err=tx.Commit();err!=nil{return WDTTImportAccountResult{},fmt.Errorf("commit setup token reissue: %w",err)}
 return WDTTImportAccountResult{Username:username,SetupToken:setupToken,SetupTokenExpiresAt:expires,SourceFingerprint:fingerprint,RequiresDeviceReenrollment:true},nil
}
