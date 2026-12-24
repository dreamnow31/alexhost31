package accountapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"math"
)

var (
	ErrAccountSpeedPolicyConflict = errors.New("account speed policy idempotency conflict")
	ErrAccountSpeedPolicyAccountInvalid = errors.New("account not found or inactive")
	ErrAccountSpeedPolicyDeviceInvalid = errors.New("account speed policy device is not active")
	ErrAccountSpeedPolicyRegionUnavailable = errors.New("account speed policy region is unavailable")
	ErrAccountSpeedPolicySubscriptionRequired = errors.New("active subscription required")
	ErrAccountSpeedPolicyRegionMoving = errors.New("account region migration is in progress")
)

type AccountSpeedPolicyOperation struct {
	OperationID string
	AccountID string
	DeviceID string
	RegionID string
	RemoteAccountRef string
	IdempotencyKey string
	SpeedMbps float64
	State string
	AppliedDevices *int
}

type AccountSpeedPolicyStore interface {
	BeginAccountSpeedPolicy(context.Context, string, string, string, float64) (AccountSpeedPolicyOperation, error)
	CompleteAccountSpeedPolicy(context.Context, string, *int) error
	RecordAccountSpeedPolicyRetry(context.Context, string, string) error
}

type AccountSpeedPolicyReader interface {
	LatestAccountSpeedPolicy(context.Context, string) (AccountSpeedPolicyOperation, error)
}

type accountSpeedPolicyInput struct {
	DeviceID string `json:"device_id"`
	IdempotencyKey string `json:"idempotency_key"`
	SpeedMbps *float64 `json:"speed_mbps"`
}

func validateAccountSpeedPolicyInput(in accountSpeedPolicyInput) error {
	if !clientConfigUUIDPattern.MatchString(strings.ToLower(strings.TrimSpace(in.DeviceID))) {
		return errors.New("invalid device_id")
	}
	if len(strings.TrimSpace(in.IdempotencyKey)) < 16 || len(strings.TrimSpace(in.IdempotencyKey)) > 128 {
		return errors.New("idempotency_key must contain 16-128 characters")
	}
	if in.SpeedMbps == nil || math.IsNaN(*in.SpeedMbps) || math.IsInf(*in.SpeedMbps, 0) {
		return errors.New("speed_mbps is required and must be finite")
	}
	return validateRegionalSpeedMbps(*in.SpeedMbps)
}

func (a *API) setAccountSpeedPolicy(w http.ResponseWriter, r *http.Request) {
	if a.speedPolicyAgent == nil {
		writeError(w, http.StatusServiceUnavailable, "account speed policy is not configured")
		return
	}
	if !a.rateCheck(w, r, a.limiter, "account-speed-policy") { return }
	token, ok := bearerToken(r)
	if !ok {
		if !a.rateFail(w, r, a.limiter, "account-speed-policy") { return }
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var in accountSpeedPolicyInput
	if decodeBody(w, r, &in) != nil || validateAccountSpeedPolicyInput(in) != nil {
		if !a.rateFail(w, r, a.limiter, "account-speed-policy") { return }
		writeError(w, http.StatusBadRequest, "invalid account speed policy request")
		return
	}
	store, ok := a.store.(AccountSpeedPolicyStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "account speed policy requires PostgreSQL storage")
		return
	}
	in.DeviceID = strings.ToLower(strings.TrimSpace(in.DeviceID))
	in.IdempotencyKey = strings.TrimSpace(in.IdempotencyKey)
	op, err := store.BeginAccountSpeedPolicy(r.Context(), token, in.DeviceID, in.IdempotencyKey, *in.SpeedMbps)
	switch {
	case errors.Is(err, ErrClientConfigSessionInvalid):
		if !a.rateFail(w, r, a.limiter, "account-speed-policy") { return }
		writeError(w, http.StatusUnauthorized, "session expired or revoked")
		return
	case errors.Is(err, ErrAccountSpeedPolicyDeviceInvalid):
		writeError(w, http.StatusForbidden, "device is not active for this account")
		return
	case errors.Is(err, ErrAccountSpeedPolicyRegionUnavailable):
		writeError(w, http.StatusServiceUnavailable, "account region is unavailable")
		return
	case errors.Is(err, ErrAccountSpeedPolicySubscriptionRequired):
		writeError(w, http.StatusPaymentRequired, "an active subscription or trial is required")
		return
	case errors.Is(err, ErrAccountSpeedPolicyConflict):
		writeError(w, http.StatusConflict, "idempotency_key was already used for a different speed policy")
		return
	case errors.Is(err, ErrAccountSpeedPolicyRegionMoving):
		writeError(w, http.StatusConflict, "account location is being changed; retry after migration completes")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "could not create speed policy operation")
		return
	}
	if !a.rateSuccess(w, r, a.limiter, "account-speed-policy") { return }
	if op.State == "committed" {
		writeJSON(w, http.StatusOK, accountSpeedPolicyResponseFromOperation(op))
		return
	}
	a.applyAccountSpeedPolicy(w,r,op,store)
}

func (a *API) getAdminAccountSpeedPolicy(w http.ResponseWriter,r *http.Request) {
	if a.speedPolicyAgent==nil { writeError(w,http.StatusServiceUnavailable,"account speed policy is not configured");return }
	accountID:=strings.ToLower(strings.TrimSpace(r.PathValue("accountID")))
	if !clientConfigUUIDPattern.MatchString(accountID) { writeError(w,http.StatusBadRequest,"invalid account ID");return }
	reader,ok:=a.store.(AdminAccountSpeedPolicyReader)
	if !ok { writeError(w,http.StatusNotImplemented,"account speed policy requires PostgreSQL storage");return }
	op,err:=reader.LatestAccountSpeedPolicyForAccount(r.Context(),accountID)
	if errors.Is(err,ErrAccountSpeedPolicyAccountInvalid) { writeError(w,http.StatusNotFound,"account not found or inactive");return }
	if err!=nil { writeError(w,http.StatusInternalServerError,"could not load account speed policy");return }
	writeJSON(w,http.StatusOK,accountSpeedPolicyResponseFromOperation(op))
}

func (a *API) setAdminAccountSpeedPolicy(w http.ResponseWriter, r *http.Request) {
	if a.speedPolicyAgent == nil {
		writeError(w,http.StatusServiceUnavailable,"account speed policy is not configured")
		return
	}
	if !a.rateCheck(w,r,a.adminLimiter,"admin-account-speed-policy") { return }
	identity,ok:=adminIdentityFromRequest(r)
	if !ok { writeError(w,http.StatusUnauthorized,"administrator authentication required");return }
	accountID:=strings.ToLower(strings.TrimSpace(r.PathValue("accountID")))
	if !clientConfigUUIDPattern.MatchString(accountID) {
		if !a.rateFail(w,r,a.adminLimiter,"admin-account-speed-policy"){return}
		writeError(w,http.StatusBadRequest,"invalid account ID");return
	}
	var in accountSpeedPolicyInput
	if decodeBody(w,r,&in)!=nil||validateAccountSpeedPolicyInput(in)!=nil {
		if !a.rateFail(w,r,a.adminLimiter,"admin-account-speed-policy"){return}
		writeError(w,http.StatusBadRequest,"invalid account speed policy request");return
	}
	store,ok:=a.store.(interface {
		AdminAccountSpeedPolicyStore
		AccountSpeedPolicyStore
	})
	if !ok { writeError(w,http.StatusNotImplemented,"account speed policy requires PostgreSQL storage");return }
	in.DeviceID=strings.ToLower(strings.TrimSpace(in.DeviceID))
	in.IdempotencyKey=strings.TrimSpace(in.IdempotencyKey)
	op,err:=store.BeginAccountSpeedPolicyForAdmin(r.Context(),accountID,in.DeviceID,in.IdempotencyKey,*in.SpeedMbps,identity.ID)
	switch {
	case errors.Is(err,ErrAccountSpeedPolicyAccountInvalid):
		writeError(w,http.StatusNotFound,"account not found or inactive");return
	case errors.Is(err,ErrAccountSpeedPolicyDeviceInvalid):
		writeError(w,http.StatusForbidden,"device is not active for this account");return
	case errors.Is(err,ErrAccountSpeedPolicyRegionUnavailable):
		writeError(w,http.StatusServiceUnavailable,"account region is unavailable");return
	case errors.Is(err,ErrAccountSpeedPolicySubscriptionRequired):
		writeError(w,http.StatusPaymentRequired,"an active subscription or trial is required");return
	case errors.Is(err,ErrAccountSpeedPolicyConflict):
		writeError(w,http.StatusConflict,"idempotency_key was already used for a different speed policy");return
	case errors.Is(err,ErrAccountSpeedPolicyRegionMoving):
		writeError(w,http.StatusConflict,"account location is being changed; retry after migration completes");return
	case err!=nil:
		writeError(w,http.StatusInternalServerError,"could not create speed policy operation");return
	}
	if !a.rateSuccess(w,r,a.adminLimiter,"admin-account-speed-policy"){return}
	if op.State=="committed" {
		writeJSON(w,http.StatusOK,accountSpeedPolicyResponseFromOperation(op))
		return
	}
	a.applyAccountSpeedPolicy(w,r,op,store)
}

func (a *API) applyAccountSpeedPolicy(w http.ResponseWriter,r *http.Request,op AccountSpeedPolicyOperation,store AccountSpeedPolicyStore) {
	result,err:=a.speedPolicyAgent.SetAccountSpeedLimit(r.Context(),op.RegionID,op.RemoteAccountRef,
		op.DeviceID,op.OperationID,op.SpeedMbps)
	if err!=nil {
		_ = store.RecordAccountSpeedPolicyRetry(r.Context(),op.OperationID,"regional_operation_pending")
		writeJSON(w,http.StatusServiceUnavailable,map[string]any{
			"operation_id":op.OperationID,"state":"pending",
			"message":"speed policy is pending; retry with the same idempotency_key",
		})
		return
	}
	if result.State!="committed"||result.OperationID!=op.OperationID||result.AccountRef!=op.RemoteAccountRef||result.SpeedMbps!=op.SpeedMbps {
		_ = store.RecordAccountSpeedPolicyRetry(r.Context(),op.OperationID,"regional_response_mismatch")
		writeError(w,http.StatusBadGateway,"regional agent returned an inconsistent speed policy result")
		return
	}
	if err:=store.CompleteAccountSpeedPolicy(r.Context(),op.OperationID,result.AppliedDevices);err!=nil {
		writeJSON(w,http.StatusServiceUnavailable,map[string]any{
			"operation_id":op.OperationID,"state":"pending",
			"message":"regional policy committed; central confirmation is pending, retry with the same idempotency_key",
		})
		return
	}
	op.State="committed"
	op.AppliedDevices=result.AppliedDevices
	writeJSON(w,http.StatusOK,accountSpeedPolicyResponseFromOperation(op))
}

func accountSpeedPolicyResponseFromOperation(op AccountSpeedPolicyOperation) map[string]any {
	response := map[string]any{
		"operation_id": op.OperationID, "state": op.State,
		"speed_mbps": op.SpeedMbps, "region_id": op.RegionID,
		"device_id": op.DeviceID, "idempotency_key": op.IdempotencyKey,
	}
	if op.AppliedDevices != nil { response["applied_devices"] = *op.AppliedDevices }
	return response
}

func (a *API) getAccountSpeedPolicy(w http.ResponseWriter, r *http.Request) {
	if a.speedPolicyAgent == nil {
		writeError(w, http.StatusServiceUnavailable, "account speed policy is not configured")
		return
	}
	token, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	reader, ok := a.store.(AccountSpeedPolicyReader)
	if !ok {
		writeError(w, http.StatusNotImplemented, "account speed policy requires PostgreSQL storage")
		return
	}
	op, err := reader.LatestAccountSpeedPolicy(r.Context(), token)
	if errors.Is(err, ErrClientConfigSessionInvalid) {
		writeError(w, http.StatusUnauthorized, "session expired or revoked")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load account speed policy")
		return
	}
	response := accountSpeedPolicyResponseFromOperation(op)
	if op.IdempotencyKey != "" { response["idempotency_key"] = op.IdempotencyKey }
	writeJSON(w, http.StatusOK, response)
}

type AdminAccountSpeedPolicyStore interface {
	BeginAccountSpeedPolicyForAdmin(context.Context, string, string, string, float64, string) (AccountSpeedPolicyOperation, error)
}

type AdminAccountSpeedPolicyReader interface {
	LatestAccountSpeedPolicyForAccount(context.Context, string) (AccountSpeedPolicyOperation, error)
}

func (s *PostgresStore) BeginAccountSpeedPolicy(ctx context.Context, token, deviceID, idempotencyKey string, speedMbps float64) (AccountSpeedPolicyOperation, error) {
	if s == nil || s.db == nil { return AccountSpeedPolicyOperation{}, errors.New("PostgreSQL store is not configured") }
	if err := validateStoredSpeedPolicyInput(deviceID,idempotencyKey,speedMbps); err != nil { return AccountSpeedPolicyOperation{},err }
	sessionHash := sha256.Sum256([]byte(token))
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil { return AccountSpeedPolicyOperation{}, fmt.Errorf("begin account speed policy: %w", err) }
	defer tx.Rollback()
	var accountID string
	err = tx.QueryRowContext(ctx, `SELECT a.id::text FROM account_sessions x JOIN accounts a ON a.id=x.account_id
		WHERE x.token_hash=$1 AND x.revoked_at IS NULL AND x.expires_at>now() AND a.is_active=TRUE
		FOR UPDATE OF a`, sessionHash[:]).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) { return AccountSpeedPolicyOperation{}, ErrClientConfigSessionInvalid }
	if err != nil { return AccountSpeedPolicyOperation{}, fmt.Errorf("validate speed policy account session: %w", err) }
	return s.beginAccountSpeedPolicyTx(ctx,tx,accountID,deviceID,idempotencyKey,speedMbps,"account","")
}

func (s *PostgresStore) BeginAccountSpeedPolicyForAdmin(ctx context.Context, accountID, deviceID, idempotencyKey string, speedMbps float64, adminID string) (AccountSpeedPolicyOperation, error) {
	if s == nil || s.db == nil { return AccountSpeedPolicyOperation{}, errors.New("PostgreSQL store is not configured") }
	if !clientConfigUUIDPattern.MatchString(accountID) || strings.TrimSpace(adminID)=="" || len(adminID)>128 {
		return AccountSpeedPolicyOperation{}, errors.New("invalid administrator speed policy request")
	}
	if err := validateStoredSpeedPolicyInput(deviceID,idempotencyKey,speedMbps); err != nil { return AccountSpeedPolicyOperation{},err }
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil { return AccountSpeedPolicyOperation{}, fmt.Errorf("begin administrator speed policy: %w",err) }
	defer tx.Rollback()
	var active bool
	err = tx.QueryRowContext(ctx,`SELECT is_active FROM accounts WHERE id=$1::uuid FOR UPDATE`,accountID).Scan(&active)
	if errors.Is(err,sql.ErrNoRows) || !active { return AccountSpeedPolicyOperation{},ErrAccountSpeedPolicyAccountInvalid }
	if err != nil { return AccountSpeedPolicyOperation{},fmt.Errorf("lock account for speed policy: %w",err) }
	return s.beginAccountSpeedPolicyTx(ctx,tx,accountID,strings.ToLower(deviceID),idempotencyKey,speedMbps,"admin",adminID)
}

func validateStoredSpeedPolicyInput(deviceID,idempotencyKey string,speedMbps float64) error {
	if !clientConfigUUIDPattern.MatchString(strings.ToLower(strings.TrimSpace(deviceID))) ||
		len(strings.TrimSpace(idempotencyKey))<16 || len(strings.TrimSpace(idempotencyKey))>128 {
		return errors.New("invalid account speed policy request")
	}
	return validateRegionalSpeedMbps(speedMbps)
}

func (s *PostgresStore) beginAccountSpeedPolicyTx(ctx context.Context, tx *sql.Tx, accountID, deviceID, idempotencyKey string, speedMbps float64, actorType, actorID string) (AccountSpeedPolicyOperation,error) {
	var op AccountSpeedPolicyOperation
	var applied sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT operation_id::text,account_id::text,device_id::text,region_id,
		remote_account_ref,idempotency_key,speed_mbps::float8,state,applied_devices
		FROM account_speed_policy_operations WHERE account_id=$1::uuid AND idempotency_key=$2`,
		accountID,idempotencyKey).Scan(&op.OperationID,&op.AccountID,&op.DeviceID,&op.RegionID,
		&op.RemoteAccountRef,&op.IdempotencyKey,&op.SpeedMbps,&op.State,&applied)
	if err==nil {
		if op.DeviceID!=deviceID || op.SpeedMbps!=speedMbps { return AccountSpeedPolicyOperation{},ErrAccountSpeedPolicyConflict }
		if applied.Valid { n:=int(applied.Int64);op.AppliedDevices=&n }
		if err=tx.Commit();err!=nil{return AccountSpeedPolicyOperation{},fmt.Errorf("finish idempotent speed policy lookup: %w",err)}
		return op,nil
	}
	if !errors.Is(err,sql.ErrNoRows){return AccountSpeedPolicyOperation{},fmt.Errorf("load speed policy idempotency record: %w",err)}

	var regionMoveInProgress bool
	err=tx.QueryRowContext(ctx,`SELECT EXISTS(SELECT 1 FROM account_region_moves
		WHERE account_id=$1::uuid AND status NOT IN ('completed','rolled_back','failed'))`,accountID).Scan(&regionMoveInProgress)
	if err!=nil{return AccountSpeedPolicyOperation{},fmt.Errorf("check account region migration: %w",err)}
	if regionMoveInProgress{return AccountSpeedPolicyOperation{},ErrAccountSpeedPolicyRegionMoving}

	var deviceActive bool
	err=tx.QueryRowContext(ctx,`SELECT EXISTS(SELECT 1 FROM account_devices
		WHERE account_id=$1::uuid AND id=$2::uuid AND revoked_at IS NULL
		AND billing_status='active' AND (billing_period_ends_at IS NULL OR billing_period_ends_at>now()))`,
		accountID,deviceID).Scan(&deviceActive)
	if err!=nil{return AccountSpeedPolicyOperation{},fmt.Errorf("validate speed policy device: %w",err)}
	if !deviceActive{return AccountSpeedPolicyOperation{},ErrAccountSpeedPolicyDeviceInvalid}

	var subscriptionActive bool
	err=tx.QueryRowContext(ctx,`SELECT EXISTS(SELECT 1 FROM subscriptions
		WHERE account_id=$1::uuid AND status IN ('trial','active')
		AND (ends_at IS NULL OR ends_at>now()))`,accountID).Scan(&subscriptionActive)
	if err!=nil{return AccountSpeedPolicyOperation{},fmt.Errorf("validate speed policy subscription: %w",err)}
	if !subscriptionActive{return AccountSpeedPolicyOperation{},ErrAccountSpeedPolicySubscriptionRequired}

	rows,err:=tx.QueryContext(ctx,`SELECT v.region_id,v.remote_account_ref
		FROM vpn_account_bindings v JOIN regions r ON r.id=v.region_id
		WHERE v.account_id=$1::uuid AND v.status='active' AND r.is_enabled=TRUE
		AND r.last_heartbeat_at IS NOT NULL AND r.last_heartbeat_at>=now()-interval '2 minutes'
		ORDER BY v.updated_at DESC FOR UPDATE OF v,r`,accountID)
	if err!=nil{return AccountSpeedPolicyOperation{},fmt.Errorf("load active speed policy region: %w",err)}
	count:=0
	for rows.Next(){count++;if count==1{if err=rows.Scan(&op.RegionID,&op.RemoteAccountRef);err!=nil{rows.Close();return AccountSpeedPolicyOperation{},err}}}
	rowsErr:=rows.Err();_=rows.Close()
	if rowsErr!=nil{return AccountSpeedPolicyOperation{},fmt.Errorf("iterate active speed policy region: %w",rowsErr)}
	if count==0{return AccountSpeedPolicyOperation{},ErrAccountSpeedPolicyRegionUnavailable}
	if count!=1{return AccountSpeedPolicyOperation{},errors.New("account has multiple active VPN region bindings; manual reconciliation required")}

	opID,err:=newUUID();if err!=nil{return AccountSpeedPolicyOperation{},err}
	op.OperationID,op.AccountID,op.DeviceID,op.IdempotencyKey,op.SpeedMbps,op.State=opID,accountID,deviceID,idempotencyKey,speedMbps,"pending"
	_,err=tx.ExecContext(ctx,`INSERT INTO account_speed_policy_operations
		(operation_id,account_id,device_id,region_id,remote_account_ref,idempotency_key,speed_mbps,state)
		VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,$7::numeric,'pending')`,
		op.OperationID,op.AccountID,op.DeviceID,op.RegionID,op.RemoteAccountRef,op.IdempotencyKey,fmt.Sprintf("%.3f",speedMbps))
	if err!=nil{return AccountSpeedPolicyOperation{},fmt.Errorf("persist speed policy operation: %w",err)}
	auditID,err:=newUUID();if err!=nil{return AccountSpeedPolicyOperation{},err}
	_,err=tx.ExecContext(ctx,`INSERT INTO account_audit_events
		(id,account_id,actor_type,actor_id,event_type,event_data)
		VALUES($1::uuid,$2::uuid,$3,NULLIF($4,''),'account_speed_policy_requested',
		jsonb_build_object('operation_id',$5,'device_id',$6,'region_id',$7,'speed_mbps',$8))`,
		auditID,accountID,actorType,actorID,op.OperationID,op.DeviceID,op.RegionID,fmt.Sprintf("%.3f",speedMbps))
	if err!=nil{return AccountSpeedPolicyOperation{},fmt.Errorf("audit speed policy request: %w",err)}
	if err=tx.Commit();err!=nil{return AccountSpeedPolicyOperation{},fmt.Errorf("commit speed policy operation: %w",err)}
	return op,nil
}

func (s *PostgresStore) LatestAccountSpeedPolicyForAccount(ctx context.Context, accountID string) (AccountSpeedPolicyOperation,error) {
	if s==nil||s.db==nil{return AccountSpeedPolicyOperation{},errors.New("PostgreSQL store is not configured")}
	if !clientConfigUUIDPattern.MatchString(accountID){return AccountSpeedPolicyOperation{},ErrAccountSpeedPolicyAccountInvalid}
	var active bool
	err:=s.db.QueryRowContext(ctx,`SELECT is_active FROM accounts WHERE id=$1::uuid`,accountID).Scan(&active)
	if errors.Is(err,sql.ErrNoRows)||!active{return AccountSpeedPolicyOperation{},ErrAccountSpeedPolicyAccountInvalid}
	if err!=nil{return AccountSpeedPolicyOperation{},fmt.Errorf("validate speed policy account: %w",err)}
	var op AccountSpeedPolicyOperation
	var applied sql.NullInt64
	err=s.db.QueryRowContext(ctx,`SELECT operation_id::text,account_id::text,device_id::text,region_id,
		remote_account_ref,idempotency_key,speed_mbps::float8,state,applied_devices
		FROM account_speed_policy_operations WHERE account_id=$1::uuid
		ORDER BY updated_at DESC,created_at DESC LIMIT 1`,accountID).Scan(
		&op.OperationID,&op.AccountID,&op.DeviceID,&op.RegionID,&op.RemoteAccountRef,
		&op.IdempotencyKey,&op.SpeedMbps,&op.State,&applied)
	if errors.Is(err,sql.ErrNoRows){return AccountSpeedPolicyOperation{AccountID:accountID,State:"default",SpeedMbps:0},nil}
	if err!=nil{return AccountSpeedPolicyOperation{},fmt.Errorf("load latest speed policy: %w",err)}
	if applied.Valid{n:=int(applied.Int64);op.AppliedDevices=&n}
	return op,nil
}

func (s *PostgresStore) LatestAccountSpeedPolicy(ctx context.Context, token string) (AccountSpeedPolicyOperation, error) {
	if s == nil || s.db == nil { return AccountSpeedPolicyOperation{}, errors.New("PostgreSQL store is not configured") }
	sessionHash := sha256.Sum256([]byte(token))
	var accountID string
	err := s.db.QueryRowContext(ctx, `SELECT a.id::text FROM account_sessions x JOIN accounts a ON a.id=x.account_id
		WHERE x.token_hash=$1 AND x.revoked_at IS NULL AND x.expires_at>now() AND a.is_active=TRUE`, sessionHash[:]).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) { return AccountSpeedPolicyOperation{}, ErrClientConfigSessionInvalid }
	if err != nil { return AccountSpeedPolicyOperation{}, fmt.Errorf("validate speed policy session: %w", err) }
	var op AccountSpeedPolicyOperation
	var applied sql.NullInt64
	err = s.db.QueryRowContext(ctx, `SELECT operation_id::text,account_id::text,device_id::text,region_id,
		remote_account_ref,idempotency_key,speed_mbps::float8,state,applied_devices
		FROM account_speed_policy_operations WHERE account_id=$1::uuid
		ORDER BY updated_at DESC,created_at DESC LIMIT 1`, accountID).Scan(
		&op.OperationID,&op.AccountID,&op.DeviceID,&op.RegionID,&op.RemoteAccountRef,
		&op.IdempotencyKey,&op.SpeedMbps,&op.State,&applied)
	if errors.Is(err, sql.ErrNoRows) {
		return AccountSpeedPolicyOperation{AccountID:accountID,State:"default",SpeedMbps:0}, nil
	}
	if err != nil { return AccountSpeedPolicyOperation{}, fmt.Errorf("load latest speed policy: %w",err) }
	if applied.Valid { n:=int(applied.Int64); op.AppliedDevices=&n }
	return op,nil
}

func (s *PostgresStore) CompleteAccountSpeedPolicy(ctx context.Context, operationID string, appliedDevices *int) error {
	if s==nil||s.db==nil{return errors.New("PostgreSQL store is not configured")}
	var applied any
	if appliedDevices!=nil { if *appliedDevices<0||*appliedDevices>100000{return errors.New("invalid applied device count")}; applied=*appliedDevices }
	result,err:=s.db.ExecContext(ctx,`UPDATE account_speed_policy_operations SET state='committed',
		applied_devices=$1,last_error_code=NULL,updated_at=now()
		WHERE operation_id=$2::uuid AND state='pending'`,applied,operationID)
	if err!=nil{return fmt.Errorf("complete speed policy operation: %w",err)}
	n,err:=result.RowsAffected();if err!=nil{return err};if n==1{return nil}
	var state string
	err=s.db.QueryRowContext(ctx,`SELECT state FROM account_speed_policy_operations WHERE operation_id=$1::uuid`,operationID).Scan(&state)
	if errors.Is(err,sql.ErrNoRows){return errors.New("speed policy operation not found")}
	if err!=nil{return fmt.Errorf("read speed policy operation state: %w",err)}
	if state=="committed"{return nil}
	return errors.New("speed policy operation could not be completed")
}

func (s *PostgresStore) RecordAccountSpeedPolicyRetry(ctx context.Context, operationID, code string) error {
	if s==nil||s.db==nil{return errors.New("PostgreSQL store is not configured")}
	if len(code)>96 { code="regional_operation_pending" }
	_,err:=s.db.ExecContext(ctx,`UPDATE account_speed_policy_operations SET last_error_code=$1,updated_at=now()
		WHERE operation_id=$2::uuid AND state='pending'`,code,operationID)
	if err!=nil{return fmt.Errorf("record speed policy retry: %w",err)}
	return nil
}

 
// NewHTTPHandlerWithAccountSpeedPolicy enables the authenticated account
// speed-limit endpoint when a trusted regional agent client is supplied.
func NewHTTPHandlerWithAccountSpeedPolicy(store AccountStore, cfg YooMoneyConfig, adminEnabled bool,
	fingerprintKey []byte, cipher *RegistrationDeliveryCipher, limiter *SharedRateLimiter,
	coordinator *RegionMoveCoordinator, agent RegionalAccountSpeedPolicyAgent) http.Handler {
	var base http.Handler
	if coordinator != nil {
		base = NewHTTPHandlerWithRegionMoveAndSharedRateLimiter(store, cfg, adminEnabled, fingerprintKey, cipher, limiter, coordinator)
	} else if _, ok := store.(*PostgresStore); ok {
		base = NewHTTPHandlerWithSharedRateLimiter(store, cfg, adminEnabled, fingerprintKey, cipher, limiter)
	} else if cipher != nil {
		base = NewHTTPHandlerWithRegistration(store, cfg, adminEnabled, fingerprintKey, cipher)
	} else {
		base = NewHTTPHandlerWithAdminAndWDTTImport(store, cfg, adminEnabled, fingerprintKey)
	}
	api := &API{store: store, speedPolicyAgent: agent, limiter: newLoginLimiter(), adminLimiter: newLoginLimiter()}
	if _, ok := store.(*PostgresStore); ok { api.requireSharedRateLimiter = true }
	if limiter != nil { api.sharedLimiter = limiter }
	mux := http.NewServeMux()
	if agent != nil && adminEnabled {
		mux.Handle("GET /api/v1/admin/accounts/{accountID}/speed-limit",
			api.requireAdminPermission("clients.speed.write", http.HandlerFunc(api.getAdminAccountSpeedPolicy)))
		mux.Handle("POST /api/v1/admin/accounts/{accountID}/speed-limit",
			api.requireAdminPermission("clients.speed.write", http.HandlerFunc(api.setAdminAccountSpeedPolicy)))
	}
	mux.Handle("/", base)
	return securityHeaders(mux)
}
