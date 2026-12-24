package regionagent

import (
 "context"
 "crypto/rand"
 "crypto/sha256"
 "encoding/json"
 "errors"
 "fmt"
 "strings"
 "time"

 "github.com/jackc/pgx/v5"
 "github.com/jackc/pgx/v5/pgxpool"
)

var (
 ErrJournalOperationConflict = errors.New("regional operation ID was reused with different input")
 ErrJournalStaleConfigVersion = errors.New("regional configuration version is stale")
 ErrJournalVersionConflict = errors.New("regional configuration version has different content")
 ErrJournalOperationPending = errors.New("regional operation is already pending and requires reconciliation")
 ErrJournalLeaseLost = errors.New("regional operation execution lease was lost")
 ErrJournalReconciliationNotEligible = errors.New("regional operation is not eligible for reconciliation claim")
 ErrJournalReconciliationNotApplied = errors.New("reconciliation confirmed that the side effect was not applied; operation remains pending")
 ErrJournalReconciliationUnknown = errors.New("reconciliation could not determine external state; operation remains pending")
)

type PostgresClientConfigurationJournal struct { pool *pgxpool.Pool }
type JournalReservation struct { Completed bool; Pending bool; Result ClientConfigurationOperationResult; ExecutionToken string; ExecutionGeneration int64 }
type ReconciliationOutcome string
const (
 ReconciliationApplied ReconciliationOutcome = "applied"
 ReconciliationNotApplied ReconciliationOutcome = "not_applied"
 ReconciliationUnknown ReconciliationOutcome = "unknown"
)
type JournalReconciliationClaim struct {
 OperationID string
 ConfigurationID string
 Operation string
 ConfigVersion int64
 Input ClientConfigurationOperation
 ExecutionToken string
 ExecutionGeneration int64
}

const journalExecutionLease = 30 * time.Second

func newJournalExecutionToken() (string, error) {
 var raw [16]byte
 if _, err := rand.Read(raw[:]); err != nil { return "", fmt.Errorf("generate regional execution token: %w", err) }
 raw[6] = (raw[6] & 0x0f) | 0x40
 raw[8] = (raw[8] & 0x3f) | 0x80
 return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16]), nil
}

func OpenPostgresClientConfigurationJournal(ctx context.Context, dsn string) (*PostgresClientConfigurationJournal,error) {
 if strings.TrimSpace(dsn)=="" { return nil,errors.New("regional operation journal database URL is required") }
 pool,err:=pgxpool.New(ctx,dsn); if err!=nil{return nil,fmt.Errorf("configure regional operation journal: %w",err)}
 pingCtx,cancel:=context.WithTimeout(ctx,5*time.Second); defer cancel()
 if err:=pool.Ping(pingCtx);err!=nil{pool.Close();return nil,fmt.Errorf("connect regional operation journal: %w",err)}
 return &PostgresClientConfigurationJournal{pool:pool},nil
}
func(j *PostgresClientConfigurationJournal)Close(){if j!=nil&&j.pool!=nil{j.pool.Close()}}
func(j *PostgresClientConfigurationJournal)healthy()bool{
 if j==nil||j.pool==nil{return false}
 ctx,cancel:=context.WithTimeout(context.Background(),2*time.Second);defer cancel()
 if err:=j.pool.Ping(ctx);err!=nil{return false}
 // A live PostgreSQL server is not enough: capabilities must stay hidden until
 // the exact journal schema is installed and queryable.
 if _,err:=j.pool.Exec(ctx,`SELECT operation_id,configuration_id,operation,config_version,request_fingerprint,state,result,execution_token,execution_generation,execution_lease_expires_at,execution_purpose,account_id,device_id,region_id,protocol_mode,metadata FROM region_agent_operations LIMIT 0`);err!=nil{return false}
 if _,err:=j.pool.Exec(ctx,`SELECT configuration_id,config_version,config_fingerprint,fencing_generation FROM region_agent_config_versions LIMIT 0`);err!=nil{return false}
 return true
}
func(j *PostgresClientConfigurationJournal)Capabilities(delegate ClientConfigurationAdapter)[]AdapterCapability{
 if !j.healthy()||delegate==nil{return []AdapterCapability{}}
 return delegate.Capabilities()
}

func canonicalMetadata(raw json.RawMessage)([]byte,error){
 if len(raw)==0{raw=json.RawMessage("{}")}
 var value map[string]json.RawMessage
 if err:=json.Unmarshal(raw,&value);err!=nil||value==nil{return nil,errors.New("metadata must be a JSON object")}
 return json.Marshal(value)
}
func operationFingerprints(operation string,in ClientConfigurationOperation)([32]byte,[32]byte,error){
 metadata,err:=canonicalMetadata(in.Metadata);if err!=nil{return [32]byte{},[32]byte{},err}
 request:=struct{
  Operation string `json:"operation"`
  OperationID string `json:"operation_id"`
  ConfigurationID string `json:"configuration_id"`
  AccountID string `json:"account_id"`
  DeviceID string `json:"device_id"`
  RegionID string `json:"region_id"`
  ProtocolMode string `json:"protocol_mode"`
  ConfigVersion int64 `json:"config_version"`
  Metadata json.RawMessage `json:"metadata"`
 }{operation,strings.ToLower(in.OperationID),strings.ToLower(in.ConfigurationID),strings.ToLower(in.AccountID),strings.ToLower(in.DeviceID),in.RegionID,in.ProtocolMode,in.ConfigVersion,metadata}
 requestBytes,err:=json.Marshal(request);if err!=nil{return [32]byte{},[32]byte{},err}
 config:=struct{
  ConfigurationID string `json:"configuration_id"`
  AccountID string `json:"account_id"`
  DeviceID string `json:"device_id"`
  RegionID string `json:"region_id"`
  ProtocolMode string `json:"protocol_mode"`
  Metadata json.RawMessage `json:"metadata"`
 }{strings.ToLower(in.ConfigurationID),strings.ToLower(in.AccountID),strings.ToLower(in.DeviceID),in.RegionID,in.ProtocolMode,metadata}
 configBytes,err:=json.Marshal(config);if err!=nil{return [32]byte{},[32]byte{},err}
 return sha256.Sum256(requestBytes),sha256.Sum256(configBytes),nil
}

// Reserve atomically commits the version high-water mark and pending operation.
// Existing pending operations fail closed; only the request that created the row may execute it.
// Recovery requires an explicit adapter reconciliation path, never an implicit side-effect replay.
func(j *PostgresClientConfigurationJournal)Reserve(ctx context.Context,operation string,in ClientConfigurationOperation)(JournalReservation,error){
 if j==nil||j.pool==nil{return JournalReservation{},errors.New("regional operation journal is unavailable")}
 requestHash,configHash,err:=operationFingerprints(operation,in);if err!=nil{return JournalReservation{},err}
 executionToken,err:=newJournalExecutionToken();if err!=nil{return JournalReservation{},err}
 tx,err:=j.pool.BeginTx(ctx,pgx.TxOptions{});if err!=nil{return JournalReservation{},fmt.Errorf("begin regional operation reservation: %w",err)}
 defer func(){_=tx.Rollback(context.Background())}()

 readExisting:=func()(JournalReservation,bool,error){
  var oldHash,oldResult []byte;var state string
  err:=tx.QueryRow(ctx,`SELECT request_fingerprint,state,result FROM region_agent_operations WHERE operation_id=$1::uuid FOR UPDATE`,in.OperationID).Scan(&oldHash,&state,&oldResult)
  if errors.Is(err,pgx.ErrNoRows){return JournalReservation{},false,nil}
  if err!=nil{return JournalReservation{},false,err}
  if !equalFingerprint(oldHash,requestHash[:]){return JournalReservation{},true,ErrJournalOperationConflict}
  if state=="completed"{var result ClientConfigurationOperationResult;if err:=json.Unmarshal(oldResult,&result);err!=nil{return JournalReservation{},true,fmt.Errorf("decode stored regional operation result: %w",err)};return JournalReservation{Completed:true,Result:result},true,nil}
  return JournalReservation{Pending:true},true,nil
 }
 if reservation,found,err:=readExisting();found||err!=nil{
  if err!=nil{return JournalReservation{},err};if err:=tx.Commit(ctx);err!=nil{return JournalReservation{},err};return reservation,nil
 }

 if _,err:=tx.Exec(ctx,`INSERT INTO region_agent_config_versions(configuration_id,config_version,config_fingerprint)
 VALUES($1::uuid,$2,$3) ON CONFLICT(configuration_id) DO NOTHING`,in.ConfigurationID,in.ConfigVersion,configHash[:]);err!=nil{return JournalReservation{},fmt.Errorf("initialize regional configuration version: %w",err)}
 var currentVersion int64;var currentFingerprint []byte
 if err:=tx.QueryRow(ctx,`SELECT config_version,config_fingerprint FROM region_agent_config_versions WHERE configuration_id=$1::uuid FOR UPDATE`,in.ConfigurationID).Scan(&currentVersion,&currentFingerprint);err!=nil{return JournalReservation{},fmt.Errorf("lock regional configuration version: %w",err)}
 // Serialize the entire configuration lifecycle, not only individual operation IDs.
 // A different operation must not overtake an unresolved side effect from an older
 // pending operation on the same configuration.
 var pendingOperationID string
 pendingErr:=tx.QueryRow(ctx,`SELECT operation_id::text FROM region_agent_operations WHERE configuration_id=$1::uuid AND state='pending' ORDER BY created_at LIMIT 1`,in.ConfigurationID).Scan(&pendingOperationID)
 if pendingErr==nil{return JournalReservation{},ErrJournalOperationPending}
 if !errors.Is(pendingErr,pgx.ErrNoRows){return JournalReservation{},fmt.Errorf("check pending regional configuration operations: %w",pendingErr)}
 switch{
 case in.ConfigVersion<currentVersion:return JournalReservation{},ErrJournalStaleConfigVersion
 case in.ConfigVersion==currentVersion&&!equalFingerprint(currentFingerprint,configHash[:]):return JournalReservation{},ErrJournalVersionConflict
 case in.ConfigVersion>currentVersion:
  if _,err:=tx.Exec(ctx,`UPDATE region_agent_config_versions SET config_version=$2,config_fingerprint=$3,updated_at=now() WHERE configuration_id=$1::uuid`,in.ConfigurationID,in.ConfigVersion,configHash[:]);err!=nil{return JournalReservation{},fmt.Errorf("advance regional configuration version: %w",err)}
 }
 var executionGeneration int64
 if err:=tx.QueryRow(ctx,`UPDATE region_agent_config_versions SET fencing_generation=fencing_generation+1,updated_at=now() WHERE configuration_id=$1::uuid RETURNING fencing_generation`,in.ConfigurationID).Scan(&executionGeneration);err!=nil{return JournalReservation{},fmt.Errorf("advance regional execution fencing generation: %w",err)}
 metadata,err:=canonicalMetadata(in.Metadata);if err!=nil{return JournalReservation{},err}
 tag,err:=tx.Exec(ctx,`INSERT INTO region_agent_operations(operation_id,configuration_id,operation,config_version,request_fingerprint,state,execution_token,execution_generation,execution_lease_expires_at,execution_purpose,account_id,device_id,region_id,protocol_mode,metadata)
 VALUES($1::uuid,$2::uuid,$3,$4,$5,'pending',$6::uuid,$7,now()+make_interval(secs => $8::double precision),'execute',$9::uuid,$10::uuid,$11,$12,$13::jsonb) ON CONFLICT(operation_id) DO NOTHING`,in.OperationID,in.ConfigurationID,operation,in.ConfigVersion,requestHash[:],executionToken,executionGeneration,int64(journalExecutionLease.Seconds()),in.AccountID,in.DeviceID,in.RegionID,in.ProtocolMode,metadata)
 if err!=nil{return JournalReservation{},fmt.Errorf("persist regional operation reservation: %w",err)}
 if tag.RowsAffected()==0{
  // Another request reserved this operation ID while this transaction waited on the version row.
  reservation,found,readErr:=readExisting();if readErr!=nil{return JournalReservation{},readErr};if !found{return JournalReservation{},errors.New("regional operation reservation conflict could not be reconciled")}
  if err:=tx.Commit(ctx);err!=nil{return JournalReservation{},err};return reservation,nil
 }
 if err:=tx.Commit(ctx);err!=nil{return JournalReservation{},fmt.Errorf("commit regional operation reservation: %w",err)}
 return JournalReservation{ExecutionToken:executionToken,ExecutionGeneration:executionGeneration},nil
}

func(j *PostgresClientConfigurationJournal)RenewExecutionLease(ctx context.Context,operationID,token string,generation int64,lease time.Duration)error{
 return j.renewClaimLease(ctx,operationID,token,generation,lease,"execute")
}

func(j *PostgresClientConfigurationJournal)RenewReconciliationLease(ctx context.Context,operationID,token string,generation int64,lease time.Duration)error{
 return j.renewClaimLease(ctx,operationID,token,generation,lease,"reconcile")
}

func(j *PostgresClientConfigurationJournal)renewClaimLease(ctx context.Context,operationID,token string,generation int64,lease time.Duration,purpose string)error{
 if j==nil||j.pool==nil{return errors.New("regional operation journal is unavailable")}
 if strings.TrimSpace(token)==""||generation<1||lease<10*time.Second||lease>5*time.Minute{return errors.New("invalid regional execution lease renewal")}
 query:="UPDATE region_agent_operations SET execution_lease_expires_at=now()+make_interval(secs => $5::double precision),updated_at=now() WHERE operation_id=$1::uuid AND state='pending' AND execution_token=$2::uuid AND execution_generation=$3 AND execution_purpose=$4 AND execution_lease_expires_at>now()"
 tag,err:=j.pool.Exec(ctx,query,operationID,token,generation,purpose,lease.Seconds())
 if err!=nil{return fmt.Errorf("renew regional %s lease: %w",purpose,err)}
 if tag.RowsAffected()!=1{return ErrJournalLeaseLost}
 return nil
}

func(j *PostgresClientConfigurationJournal)Complete(ctx context.Context,operationID,token string,generation int64,result ClientConfigurationOperationResult)error{
 return j.completeClaim(ctx,operationID,token,generation,result,"execute")
}

// ResolveReconciliation completes only an authoritative Applied outcome.
// NotApplied and Unknown deliberately leave the pending record and active claim
// untouched; after lease expiry it may be queried again, but never auto-retried.
func(j *PostgresClientConfigurationJournal)ResolveReconciliation(ctx context.Context,operationID,token string,generation int64,outcome ReconciliationOutcome,result ClientConfigurationOperationResult)error{
 switch outcome {
 case ReconciliationApplied:
  return j.completeClaim(ctx,operationID,token,generation,result,"reconcile")
 case ReconciliationNotApplied:
  return ErrJournalReconciliationNotApplied
 case ReconciliationUnknown:
  return ErrJournalReconciliationUnknown
 default:
  return errors.New("invalid regional reconciliation outcome")
 }
}

func(j *PostgresClientConfigurationJournal)completeClaim(ctx context.Context,operationID,token string,generation int64,result ClientConfigurationOperationResult,purpose string)error{
 if j==nil||j.pool==nil{return errors.New("regional operation journal is unavailable")}
 if strings.TrimSpace(result.Status)==""||strings.TrimSpace(result.AdapterVersion)==""{return errors.New("regional operation completion requires verified status and adapter version")}
 encoded,err:=json.Marshal(result);if err!=nil{return err}
 query:="UPDATE region_agent_operations SET state='completed',result=$5::jsonb,execution_token=NULL,execution_lease_expires_at=NULL,execution_purpose=NULL,updated_at=now() WHERE operation_id=$1::uuid AND state='pending' AND execution_token=$2::uuid AND execution_generation=$3 AND execution_purpose=$4 AND execution_lease_expires_at>now()"
 tag,err:=j.pool.Exec(ctx,query,operationID,token,generation,purpose,encoded)
 if err!=nil{return fmt.Errorf("complete regional operation journal: %w",err)}
 if tag.RowsAffected()!=1{return ErrJournalLeaseLost}
 return nil
}

// ClaimExpiredForReconciliation grants a fresh token only after an existing
// execute/reconcile lease has expired. Legacy pending rows without a claim are
// intentionally ineligible because their external execution state is unknown.
func(j *PostgresClientConfigurationJournal)ClaimExpiredForReconciliation(ctx context.Context,configurationID,operationID string)(JournalReconciliationClaim,error){
 if j==nil||j.pool==nil{return JournalReconciliationClaim{},errors.New("regional operation journal is unavailable")}
 token,err:=newJournalExecutionToken();if err!=nil{return JournalReconciliationClaim{},err}
 tx,err:=j.pool.BeginTx(ctx,pgx.TxOptions{});if err!=nil{return JournalReconciliationClaim{},fmt.Errorf("begin regional reconciliation claim: %w",err)}
 defer func(){_=tx.Rollback(context.Background())}()
 var currentGeneration int64
 if err:=tx.QueryRow(ctx,"SELECT fencing_generation FROM region_agent_config_versions WHERE configuration_id=$1::uuid FOR UPDATE",configurationID).Scan(&currentGeneration);err!=nil{
  if errors.Is(err,pgx.ErrNoRows){return JournalReconciliationClaim{},ErrJournalReconciliationNotEligible}
  return JournalReconciliationClaim{},fmt.Errorf("lock regional configuration fencing generation: %w",err)
 }
 var generation int64
 if err:=tx.QueryRow(ctx,"UPDATE region_agent_config_versions SET fencing_generation=fencing_generation+1,updated_at=now() WHERE configuration_id=$1::uuid RETURNING fencing_generation",configurationID).Scan(&generation);err!=nil{return JournalReconciliationClaim{},fmt.Errorf("advance reconciliation fencing generation: %w",err)}
 var operation string
 var configVersion int64
 var accountID,deviceID,regionID,protocolMode string
 var metadata []byte
 query:="UPDATE region_agent_operations SET execution_token=$3::uuid,execution_generation=$4,execution_lease_expires_at=now()+make_interval(secs => $5::double precision),execution_purpose='reconcile',updated_at=now() WHERE operation_id=$1::uuid AND configuration_id=$2::uuid AND state='pending' AND execution_token IS NOT NULL AND execution_lease_expires_at<=now() AND execution_purpose IN ('execute','reconcile') AND account_id IS NOT NULL AND device_id IS NOT NULL AND region_id IS NOT NULL AND protocol_mode IS NOT NULL AND metadata IS NOT NULL RETURNING operation,config_version,account_id::text,device_id::text,region_id,protocol_mode,metadata"
 err=tx.QueryRow(ctx,query,operationID,configurationID,token,generation,int64(journalExecutionLease.Seconds())).Scan(&operation,&configVersion,&accountID,&deviceID,&regionID,&protocolMode,&metadata)
 if errors.Is(err,pgx.ErrNoRows){return JournalReconciliationClaim{},ErrJournalReconciliationNotEligible}
 if err!=nil{return JournalReconciliationClaim{},fmt.Errorf("claim expired regional operation for read-only reconciliation: %w",err)}
 if err:=tx.Commit(ctx);err!=nil{return JournalReconciliationClaim{},fmt.Errorf("commit regional reconciliation claim: %w",err)}
 return JournalReconciliationClaim{OperationID:operationID,ConfigurationID:configurationID,Operation:operation,ConfigVersion:configVersion,Input:ClientConfigurationOperation{OperationID:operationID,ConfigurationID:configurationID,AccountID:accountID,DeviceID:deviceID,RegionID:regionID,ProtocolMode:protocolMode,ConfigVersion:configVersion,Metadata:json.RawMessage(metadata)},ExecutionToken:token,ExecutionGeneration:generation},nil
}

func equalFingerprint(a,b []byte)bool{
 if len(a)!=len(b){return false}
 var diff byte;for i:=range a{diff|=a[i]^b[i]};return diff==0
}

type JournaledClientConfigurationAdapter struct { Journal *PostgresClientConfigurationJournal; Delegate ClientConfigurationAdapter }
func(a *JournaledClientConfigurationAdapter)Capabilities()[]AdapterCapability{
 if a==nil||a.Journal==nil||a.Delegate==nil{return []AdapterCapability{}}
 return a.Journal.Capabilities(a.Delegate)
}
func(a *JournaledClientConfigurationAdapter)Execute(ctx context.Context,operation string,in ClientConfigurationOperation)(ClientConfigurationOperationResult,error){
 if a==nil||a.Journal==nil||a.Delegate==nil{return ClientConfigurationOperationResult{},errors.New("journaled regional adapter is not configured")}
 reservation,err:=a.Journal.Reserve(ctx,operation,in);if err!=nil{return ClientConfigurationOperationResult{},err}
 if reservation.Completed{return reservation.Result,nil}
 if reservation.Pending{return ClientConfigurationOperationResult{},ErrJournalOperationPending}
 result,err:=a.executeWithLeaseHeartbeat(ctx,operation,in,reservation.ExecutionToken,reservation.ExecutionGeneration);if err!=nil{return ClientConfigurationOperationResult{},err}
 // The result must match the exact verified capability advertised for this mode.
 // Otherwise the HTTP handler would reject it after the journal had cached it.
 verifiedVersion:=""
 for _,capability:=range a.Delegate.Capabilities(){
  if capability.Mode==in.ProtocolMode&&capability.Verified&&strings.TrimSpace(capability.AdapterVersion)!=""{
   verifiedVersion=capability.AdapterVersion
   break
  }
 }
 if verifiedVersion==""{return ClientConfigurationOperationResult{},errors.New("regional delegate has no verified capability for requested mode")}
 // Never persist an incomplete or mismatched response as a completed replay result.
 if strings.TrimSpace(result.Status)==""||strings.TrimSpace(result.AdapterVersion)==""{return ClientConfigurationOperationResult{},errors.New("regional delegate returned incomplete operation metadata")}
 if result.AdapterVersion!=verifiedVersion{return ClientConfigurationOperationResult{},errors.New("regional delegate result version does not match verified capability")}
 if err:=a.Journal.Complete(ctx,in.OperationID,reservation.ExecutionToken,reservation.ExecutionGeneration,result);err!=nil{return ClientConfigurationOperationResult{},err}
 return result,nil
}

func(a *JournaledClientConfigurationAdapter)executeWithLeaseHeartbeat(ctx context.Context,operation string,in ClientConfigurationOperation,token string,generation int64)(ClientConfigurationOperationResult,error){
 execCtx,cancelExec:=context.WithCancel(ctx)
 defer cancelExec()
 heartbeatCtx,cancelHeartbeat:=context.WithCancel(context.Background())
 heartbeatDone:=make(chan struct{})
 heartbeatErr:=make(chan error,1)
 ticker:=time.NewTicker(journalExecutionLease/3)
 defer ticker.Stop()
 go func(){
  defer close(heartbeatDone)
  for{
   select{
   case <-heartbeatCtx.Done():return
   case <-ticker.C:
    renewCtx,cancel:=context.WithTimeout(heartbeatCtx,5*time.Second)
    err:=a.Journal.RenewExecutionLease(renewCtx,in.OperationID,token,generation,journalExecutionLease)
    cancel()
    if err!=nil{
     select{case heartbeatErr<-err:default:}
     cancelExec()
     return
    }
   }
  }
 }()
 result,executeErr:=a.Delegate.Execute(execCtx,operation,in)
 cancelHeartbeat()
 <-heartbeatDone
 select{
 case err:=<-heartbeatErr:return ClientConfigurationOperationResult{},fmt.Errorf("%w: %v",ErrJournalLeaseLost,err)
 default:
 }
 if executeErr!=nil{return ClientConfigurationOperationResult{},executeErr}
 return result,nil
}
