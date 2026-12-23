package accountapi

import (
 "database/sql"
 "encoding/json"
 "errors"
 "fmt"
 "net/http"
 "regexp"
 "strings"
 "time"
)

var (
 ErrAdminPlanNotFound = errors.New("admin plan not found")
 ErrAdminPlanVersionConflict = errors.New("admin plan version conflict")
 ErrAdminPlanArchived = errors.New("admin plan is archived")
 ErrTrialPolicyNotFound = errors.New("trial policy not found")
 ErrTrialPolicyVersionConflict = errors.New("trial policy version conflict")
 ErrTrialPlanUnavailable = errors.New("trial plan is unavailable")
 ErrTrialPolicyInvalid = errors.New("trial policy is invalid")
)

type AdminPlan struct {
 CatalogPlan
 IsActive bool `json:"is_active"`
 IsPublic bool `json:"is_public"`
 SortOrder int `json:"sort_order"`
 ArchivedAt *time.Time `json:"archived_at,omitempty"`
}

type VersionedTrialPolicy struct {
 TrialPolicy
 Version int64 `json:"version"`
}

type AdminPlanStore interface {
 AdminPlanCatalog() ([]AdminPlan,error)
 CreateAdminPlan(AdminPlan,AdminIdentity,string) error
 UpdateAdminPlan(string,int,AdminPlan,AdminIdentity,string) error
 SetAdminPlanPublication(string,int,bool,AdminIdentity,string) error
 ArchiveAdminPlan(string,int,AdminIdentity,string) error
 AdminTrialPolicy() (VersionedTrialPolicy,error)
 UpdateAdminTrialPolicy(int64,TrialPolicy,AdminIdentity,string) error
}

var planIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,63}$`)

func validateAdminPlan(p AdminPlan) error {
 if !planIDPattern.MatchString(p.ID) { return errors.New("plan id must be a 2-64 character lowercase slug") }
 if n:=strings.TrimSpace(p.Name); n=="" || len(n)>100 { return errors.New("plan name must contain 1-100 characters") }
 if p.Category!="personal" && p.Category!="family" && p.Category!="team" && p.Category!="business" { return errors.New("invalid plan category") }
 if p.BillingInterval!="month" { return errors.New("only monthly billing is supported") }
 if p.MonthlyPriceKopecks<0 || p.ExtraDeviceMonthlyKopecks<0 { return errors.New("prices must be non-negative integer kopecks") }
 if p.IncludedDevices!=5 || p.MaxDevices<5 || p.MaxDevices>maximumDeviceCount { return errors.New("included devices must be 5 and max devices must be between 5 and 100") }
 if p.MaxMembers<1 || p.MaxMembers>100 { return errors.New("max members must be between 1 and 100") }
 if p.SortOrder<0 || p.SortOrder>1000000 { return errors.New("sort order must be between 0 and 1000000") }
 if len(p.Features)==0 || !json.Valid(p.Features) { return errors.New("features must be a JSON object") }
 var object map[string]json.RawMessage
 if err:=json.Unmarshal(p.Features,&object); err!=nil || object==nil { return errors.New("features must be a JSON object") }
 if len(p.Features)>8192 { return errors.New("features JSON exceeds 8 KiB") }
 return nil
}

func (a *API) registerAdminCatalogRoutes(m *http.ServeMux) {
 m.Handle("GET /api/v1/admin/plans",a.requireAdminPermission("plans.read",http.HandlerFunc(a.adminListPlans)))
 m.Handle("POST /api/v1/admin/plans",a.requireAdminPermission("plans.write",http.HandlerFunc(a.adminCreatePlan)))
 m.Handle("PUT /api/v1/admin/plans/{planID}",a.requireAdminPermission("plans.write",http.HandlerFunc(a.adminUpdatePlan)))
 m.Handle("POST /api/v1/admin/plans/{planID}/publish",a.requireAdminPermission("plans.publish",http.HandlerFunc(a.adminPublishPlan)))
 m.Handle("POST /api/v1/admin/plans/{planID}/unpublish",a.requireAdminPermission("plans.publish",http.HandlerFunc(a.adminUnpublishPlan)))
 m.Handle("POST /api/v1/admin/plans/{planID}/archive",a.requireAdminPermission("plans.publish",http.HandlerFunc(a.adminArchivePlan)))
 m.Handle("GET /api/v1/admin/billing/trial-policy",a.requireAdminPermission("billing.read",http.HandlerFunc(a.adminGetTrialPolicy)))
 m.Handle("PUT /api/v1/admin/billing/trial-policy",a.requireAdminPermission("billing.write",http.HandlerFunc(a.adminUpdateTrialPolicy)))
}

func (a *API) adminCatalogStore(w http.ResponseWriter) (AdminPlanStore,bool) {
 store,ok:=a.store.(AdminPlanStore)
 if !ok { writeError(w,http.StatusServiceUnavailable,"administrator catalog storage is unavailable") }
 return store,ok
}
func adminActor(r *http.Request)(AdminIdentity,bool){ return adminIdentityFromRequest(r) }
func adminRequestID(r *http.Request)string{ v:=strings.TrimSpace(r.Header.Get("X-Request-ID"));if len(v)>128{return v[:128]};return v }

func (a *API) adminListPlans(w http.ResponseWriter,r *http.Request){
 store,ok:=a.adminCatalogStore(w);if !ok{return}
 plans,err:=store.AdminPlanCatalog();if err!=nil{writeError(w,http.StatusServiceUnavailable,"could not load administrator plan catalog");return}
 writeJSON(w,http.StatusOK,map[string]any{"plans":plans})
}
func (a *API) adminCreatePlan(w http.ResponseWriter,r *http.Request){
 store,ok:=a.adminCatalogStore(w);if !ok{return}
 var in AdminPlan
 if decodeBody(w,r,&in)!=nil || validateAdminPlan(in)!=nil { writeError(w,http.StatusBadRequest,"invalid plan definition");return }
 actor,ok:=adminActor(r);if !ok{writeError(w,http.StatusUnauthorized,"administrator authentication required");return}
 if err:=store.CreateAdminPlan(in,actor,adminRequestID(r));err!=nil{
  if strings.Contains(strings.ToLower(err.Error()),"duplicate")||strings.Contains(strings.ToLower(err.Error()),"unique"){writeError(w,http.StatusConflict,"plan id already exists");return}
  writeError(w,http.StatusInternalServerError,"could not create plan");return
 }
 writeJSON(w,http.StatusCreated,map[string]any{"id":in.ID,"version":1,"is_public":false})
}
func (a *API) adminUpdatePlan(w http.ResponseWriter,r *http.Request){
 store,ok:=a.adminCatalogStore(w);if !ok{return}
 var in struct{ExpectedVersion int `json:"expected_version"`;Plan AdminPlan `json:"plan"`}
 if decodeBody(w,r,&in)!=nil || in.ExpectedVersion<1 {writeError(w,http.StatusBadRequest,"expected_version and plan are required");return}
 id:=r.PathValue("planID");in.Plan.ID=id
 if err:=validateAdminPlan(in.Plan);err!=nil{writeError(w,http.StatusBadRequest,err.Error());return}
 actor,ok:=adminActor(r);if !ok{writeError(w,http.StatusUnauthorized,"administrator authentication required");return}
 err:=store.UpdateAdminPlan(id,in.ExpectedVersion,in.Plan,actor,adminRequestID(r))
 if errors.Is(err,ErrAdminPlanNotFound){writeError(w,http.StatusNotFound,"plan not found");return}
 if errors.Is(err,ErrAdminPlanArchived){writeError(w,http.StatusConflict,"archived plan cannot be edited");return}
 if errors.Is(err,ErrAdminPlanVersionConflict){writeError(w,http.StatusConflict,"plan version conflict; reload before editing");return}
 if err!=nil{writeError(w,http.StatusInternalServerError,"could not update plan");return}
 writeJSON(w,http.StatusOK,map[string]any{"id":id,"version":in.ExpectedVersion+1})
}
func decodeExpectedVersion(w http.ResponseWriter,r *http.Request)(int,bool){
 var in struct{ExpectedVersion int `json:"expected_version"`}
 if decodeBody(w,r,&in)!=nil||in.ExpectedVersion<1{writeError(w,http.StatusBadRequest,"expected_version is required");return 0,false}
 return in.ExpectedVersion,true
}
func (a *API) adminPublishPlan(w http.ResponseWriter,r *http.Request){a.adminSetPlanPublication(w,r,true)}
func (a *API) adminUnpublishPlan(w http.ResponseWriter,r *http.Request){a.adminSetPlanPublication(w,r,false)}
func (a *API) adminSetPlanPublication(w http.ResponseWriter,r *http.Request,publish bool){
 store,ok:=a.adminCatalogStore(w);if !ok{return}
 version,ok:=decodeExpectedVersion(w,r);if !ok{return}
 actor,_:=adminActor(r)
 err:=store.SetAdminPlanPublication(r.PathValue("planID"),version,publish,actor,adminRequestID(r))
 if errors.Is(err,ErrAdminPlanNotFound){writeError(w,http.StatusNotFound,"plan not found");return}
 if errors.Is(err,ErrAdminPlanArchived){writeError(w,http.StatusConflict,"archived plan cannot be published");return}
 if errors.Is(err,ErrAdminPlanVersionConflict){writeError(w,http.StatusConflict,"plan version conflict; reload before editing");return}
 if err!=nil{writeError(w,http.StatusInternalServerError,"could not change plan publication");return}
 writeJSON(w,http.StatusOK,map[string]any{"id":r.PathValue("planID"),"is_public":publish,"version":version+1})
}
func (a *API) adminArchivePlan(w http.ResponseWriter,r *http.Request){
 store,ok:=a.adminCatalogStore(w);if !ok{return}
 version,ok:=decodeExpectedVersion(w,r);if !ok{return}
 actor,_:=adminActor(r)
 err:=store.ArchiveAdminPlan(r.PathValue("planID"),version,actor,adminRequestID(r))
 if errors.Is(err,ErrAdminPlanNotFound){writeError(w,http.StatusNotFound,"plan not found");return}
 if errors.Is(err,ErrAdminPlanVersionConflict)||errors.Is(err,ErrAdminPlanArchived){writeError(w,http.StatusConflict,"plan is archived or its version changed");return}
 if err!=nil{writeError(w,http.StatusInternalServerError,"could not archive plan");return}
 writeJSON(w,http.StatusOK,map[string]any{"id":r.PathValue("planID"),"archived":true,"version":version+1})
}
func (a *API) adminGetTrialPolicy(w http.ResponseWriter,r *http.Request){
 store,ok:=a.adminCatalogStore(w);if !ok{return}
 policy,err:=store.AdminTrialPolicy();if err!=nil{writeError(w,http.StatusServiceUnavailable,"could not load trial policy");return}
 writeJSON(w,http.StatusOK,policy)
}
func (a *API) adminUpdateTrialPolicy(w http.ResponseWriter,r *http.Request){
 store,ok:=a.adminCatalogStore(w);if !ok{return}
 var in struct{ExpectedVersion int64 `json:"expected_version"`;Policy TrialPolicy `json:"policy"`}
 if decodeBody(w,r,&in)!=nil||in.ExpectedVersion<1{writeError(w,http.StatusBadRequest,"expected_version and policy are required");return}
 if in.Policy.DurationDays<1||in.Policy.DurationDays>90||in.Policy.DeviceLimit<1||in.Policy.DeviceLimit>maximumDeviceCount||(in.Policy.Enabled&&!planIDPattern.MatchString(in.Policy.PlanID)){writeError(w,http.StatusBadRequest,"enabled trial policy requires a plan_id, duration 1-90 days and device limit 1-100");return}
 actor,ok:=adminActor(r);if !ok{writeError(w,http.StatusUnauthorized,"administrator authentication required");return}
 err:=store.UpdateAdminTrialPolicy(in.ExpectedVersion,in.Policy,actor,adminRequestID(r))
 if errors.Is(err,ErrTrialPolicyNotFound){writeError(w,http.StatusNotFound,"trial policy not found");return}
 if errors.Is(err,ErrTrialPlanUnavailable)||errors.Is(err,ErrTrialPolicyInvalid){writeError(w,http.StatusBadRequest,"trial policy or selected plan is invalid");return}
 if errors.Is(err,ErrTrialPolicyVersionConflict){writeError(w,http.StatusConflict,"trial policy version conflict; reload before editing");return}
 if err!=nil{writeError(w,http.StatusInternalServerError,"could not update trial policy");return}
 writeJSON(w,http.StatusOK,map[string]any{"policy":in.Policy,"version":in.ExpectedVersion+1})
}

// SQL transaction helpers below ensure every successful catalog mutation and its
// audit event commit atomically.
func insertAdminAudit(tx *sql.Tx,actor AdminIdentity,requestID,action,resourceType,resourceID string,details any)error{
 raw,err:=json.Marshal(details);if err!=nil{return fmt.Errorf("encode admin audit details: %w",err)}
 _,err=tx.Exec(`INSERT INTO admin_audit_events(actor_admin_id,actor_email,actor_role,action,resource_type,resource_id,request_id,details)
 VALUES($1::uuid,$2,$3,$4,$5,$6,$7,$8::jsonb)`,actor.ID,actor.Email,actor.Role,action,resourceType,resourceID,requestID,string(raw))
 if err!=nil{return fmt.Errorf("write admin audit event: %w",err)}
 return nil
}
func (s *PostgresStore) AdminPlanCatalog()([]AdminPlan,error){
 rows,err:=s.db.Query(`SELECT id,name,category,billing_interval,monthly_price_kopecks,price_on_request,included_devices,max_devices,extra_device_monthly_kopecks,max_members,features,version,is_active,is_public,sort_order,archived_at FROM plans ORDER BY sort_order,category,id`)
 if err!=nil{return nil,fmt.Errorf("query admin plans: %w",err)}
 defer rows.Close()
 result:=make([]AdminPlan,0)
 for rows.Next(){var p AdminPlan;var features []byte;var archived sql.NullTime
  if err:=rows.Scan(&p.ID,&p.Name,&p.Category,&p.BillingInterval,&p.MonthlyPriceKopecks,&p.PriceOnRequest,&p.IncludedDevices,&p.MaxDevices,&p.ExtraDeviceMonthlyKopecks,&p.MaxMembers,&features,&p.Version,&p.IsActive,&p.IsPublic,&p.SortOrder,&archived);err!=nil{return nil,err}
  if !json.Valid(features){return nil,errors.New("invalid plan features JSON")}
  p.Features=append(json.RawMessage(nil),features...);if archived.Valid{v:=archived.Time;p.ArchivedAt=&v};result=append(result,p)
 }
 if err:=rows.Err();err!=nil{return nil,err};return result,nil
}
func (s *PostgresStore) CreateAdminPlan(p AdminPlan,actor AdminIdentity,requestID string)error{
 if err:=validateAdminPlan(p);err!=nil{return err}
 tx,err:=s.db.Begin();if err!=nil{return err};defer tx.Rollback()
 _,err=tx.Exec(`INSERT INTO plans(id,name,monthly_price_kopecks,included_devices,max_devices,extra_device_monthly_kopecks,is_active,category,billing_interval,sort_order,is_public,features,max_members,version,price_on_request)
 VALUES($1,$2,$3,$4,$5,$6,TRUE,$7,$8,$9,FALSE,$10::jsonb,$11,1,$12)`,p.ID,strings.TrimSpace(p.Name),p.MonthlyPriceKopecks,p.IncludedDevices,p.MaxDevices,p.ExtraDeviceMonthlyKopecks,p.Category,p.BillingInterval,p.SortOrder,string(p.Features),p.MaxMembers,p.PriceOnRequest)
 if err!=nil{return fmt.Errorf("insert admin plan: %w",err)}
 if err=insertPlanVersion(tx,p.ID,actor.Email);err!=nil{return err}
 if err=insertAdminAudit(tx,actor,requestID,"plan.created","plan",p.ID,map[string]any{"version":1,"is_public":false});err!=nil{return err}
 return tx.Commit()
}
func (s *PostgresStore) UpdateAdminPlan(id string,expected int,p AdminPlan,actor AdminIdentity,requestID string)error{
 if err:=validateAdminPlan(p);err!=nil{return err}
 tx,err:=s.db.Begin();if err!=nil{return err};defer tx.Rollback()
 res,err:=tx.Exec(`UPDATE plans SET name=$1,category=$2,billing_interval=$3,monthly_price_kopecks=$4,price_on_request=$5,included_devices=$6,max_devices=$7,extra_device_monthly_kopecks=$8,max_members=$9,features=$10::jsonb,sort_order=$11,version=version+1,updated_at=now() WHERE id=$12 AND version=$13 AND archived_at IS NULL`,strings.TrimSpace(p.Name),p.Category,p.BillingInterval,p.MonthlyPriceKopecks,p.PriceOnRequest,p.IncludedDevices,p.MaxDevices,p.ExtraDeviceMonthlyKopecks,p.MaxMembers,string(p.Features),p.SortOrder,id,expected)
 if err!=nil{return err};n,_:=res.RowsAffected();if n==0{return s.classifyPlanVersion(tx,id,expected)}
 if err=insertPlanVersion(tx,id,actor.Email);err!=nil{return err}
 if err=insertAdminAudit(tx,actor,requestID,"plan.updated","plan",id,map[string]any{"version":expected+1});err!=nil{return err}
 return tx.Commit()
}
func (s *PostgresStore) classifyPlanVersion(tx *sql.Tx,id string,expected int)error{
 var version int;var archived sql.NullTime
 err:=tx.QueryRow(`SELECT version,archived_at FROM plans WHERE id=$1`,id).Scan(&version,&archived)
 if errors.Is(err,sql.ErrNoRows){return ErrAdminPlanNotFound};if err!=nil{return err};if archived.Valid{return ErrAdminPlanArchived};if version!=expected{return ErrAdminPlanVersionConflict};return ErrAdminPlanVersionConflict
}
func (s *PostgresStore) SetAdminPlanPublication(id string,expected int,publish bool,actor AdminIdentity,requestID string)error{
 tx,err:=s.db.Begin();if err!=nil{return err};defer tx.Rollback()
 res,err:=tx.Exec(`UPDATE plans SET is_public=$1,version=version+1,updated_at=now() WHERE id=$2 AND version=$3 AND archived_at IS NULL AND is_active=TRUE`,publish,id,expected)
 if err!=nil{return err};n,_:=res.RowsAffected();if n==0{return s.classifyPlanVersion(tx,id,expected)}
 action:="plan.unpublished";if publish{action="plan.published"}
 if err=insertPlanVersion(tx,id,actor.Email);err!=nil{return err}
 if err=insertAdminAudit(tx,actor,requestID,action,"plan",id,map[string]any{"version":expected+1,"is_public":publish});err!=nil{return err}
 return tx.Commit()
}
func (s *PostgresStore) ArchiveAdminPlan(id string,expected int,actor AdminIdentity,requestID string)error{
 tx,err:=s.db.Begin();if err!=nil{return err};defer tx.Rollback()
 res,err:=tx.Exec(`UPDATE plans SET is_public=FALSE,is_active=FALSE,archived_at=now(),version=version+1,updated_at=now() WHERE id=$1 AND version=$2 AND archived_at IS NULL`,id,expected)
 if err!=nil{return err};n,_:=res.RowsAffected();if n==0{return s.classifyPlanVersion(tx,id,expected)}
 if err=insertPlanVersion(tx,id,actor.Email);err!=nil{return err}
 if err=insertAdminAudit(tx,actor,requestID,"plan.archived","plan",id,map[string]any{"version":expected+1});err!=nil{return err}
 return tx.Commit()
}
func (s *PostgresStore) AdminTrialPolicy()(VersionedTrialPolicy,error){
 var raw []byte;var result VersionedTrialPolicy
 err:=s.db.QueryRow(`SELECT value,version FROM billing_settings WHERE key='trial_policy'`).Scan(&raw,&result.Version)
 if err!=nil{return result,fmt.Errorf("load trial policy: %w",err)}
 if err=json.Unmarshal(raw,&result.TrialPolicy);err!=nil{return result,err}
 if result.DurationDays<1||result.DurationDays>90||result.DeviceLimit<1||result.DeviceLimit>maximumDeviceCount{return result,errors.New("stored trial policy outside supported limits")}
 return result,nil
}
func (s *PostgresStore) UpdateAdminTrialPolicy(expected int64,p TrialPolicy,actor AdminIdentity,requestID string)error{
 if p.DurationDays<1||p.DurationDays>90||p.DeviceLimit<1||p.DeviceLimit>maximumDeviceCount{return ErrTrialPolicyInvalid}
 if p.Enabled && !planIDPattern.MatchString(p.PlanID){return ErrTrialPolicyInvalid}
 tx,err:=s.db.Begin();if err!=nil{return err};defer tx.Rollback()
 if p.PlanID!=""{
  var maxDevices int;var priceOnRequest bool;var monthlyPrice int64
  err=tx.QueryRow("SELECT max_devices,price_on_request,monthly_price_kopecks FROM plans WHERE id=$1 AND is_active=TRUE AND archived_at IS NULL",p.PlanID).Scan(&maxDevices,&priceOnRequest,&monthlyPrice)
  if errors.Is(err,sql.ErrNoRows){return ErrTrialPlanUnavailable};if err!=nil{return err}
  if p.DeviceLimit>maxDevices{return ErrTrialPolicyInvalid}
  if p.AutoRenew&&(priceOnRequest||monthlyPrice<=0){return ErrTrialPolicyInvalid}
 }
 raw,err:=json.Marshal(p);if err!=nil{return err}
 res,err:=tx.Exec(`UPDATE billing_settings SET value=$1::jsonb,version=version+1,updated_by=$2,updated_at=now() WHERE key='trial_policy' AND version=$3`,string(raw),actor.Email,expected)
 if err!=nil{return err};n,_:=res.RowsAffected();if n==0{var exists bool;if err=tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM billing_settings WHERE key='trial_policy')`).Scan(&exists);err!=nil{return err};if !exists{return ErrTrialPolicyNotFound};return ErrTrialPolicyVersionConflict}
 if err=insertAdminAudit(tx,actor,requestID,"trial_policy.updated","billing_settings","trial_policy",map[string]any{"version":expected+1,"duration_days":p.DurationDays,"device_limit":p.DeviceLimit,"enabled":p.Enabled,"auto_renew":p.AutoRenew,"plan_id":p.PlanID});err!=nil{return err}
 return tx.Commit()
}

func insertPlanVersion(tx *sql.Tx,planID,createdBy string)error{
 _,err:=tx.Exec(`INSERT INTO plan_versions(
 plan_id,version,category,billing_interval,monthly_price_kopecks,price_on_request,
 included_devices,max_devices,extra_device_monthly_kopecks,max_members,features,created_by)
 SELECT id,version,category,billing_interval,monthly_price_kopecks,price_on_request,
 included_devices,max_devices,extra_device_monthly_kopecks,max_members,features,$2
 FROM plans WHERE id=$1
 ON CONFLICT(plan_id,version) DO NOTHING`,planID,createdBy)
 if err!=nil{return fmt.Errorf("create immutable plan version: %w",err)}
 return nil
}
