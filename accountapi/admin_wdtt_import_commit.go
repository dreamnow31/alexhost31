package accountapi

import (
 "context"
 "net/http"
 "net/url"
 "strings"
 "time"

 "wg-turn-client/wdttimport"
)

func(a *API)registerWDTTImportCommitRoutes(m *http.ServeMux) {
 m.Handle("POST /api/v1/admin/import/wdtt/commit",a.requireAdminPermission("clients.import.commit",http.HandlerFunc(a.adminCommitWDTTImport)))
 m.Handle("POST /api/v1/admin/import/wdtt/setup-token/reissue",a.requireAdminPermission("clients.import.commit",http.HandlerFunc(a.adminReissueWDTTSetupToken)))
}

func(a *API)adminCommitWDTTImport(w http.ResponseWriter,r *http.Request) {
 if len(a.wdttImportFingerprintKey)<32 {writeError(w,http.StatusServiceUnavailable,"WDTT import fingerprint key is not configured");return}
 committer,ok:=a.store.(WDTTImportCommitter)
 if !ok {writeError(w,http.StatusServiceUnavailable,"transactional WDTT import requires PostgreSQL storage");return}
 var in WDTTImportCommitRequest
 if decodeBody(w,r,&in)!=nil||validateWDTTImportCommit(in)!=nil {writeError(w,http.StatusBadRequest,"invalid WDTT import selection or commit settings");return}
 client,err:=wdttimport.NewClient(in.PanelURL,strings.TrimSpace(in.Username),in.Password,nil)
 if err!=nil {writeError(w,http.StatusBadRequest,"invalid WDTT panel connection settings");return}
 parsed,err:=url.Parse(strings.TrimSpace(in.PanelURL))
 if err!=nil {writeError(w,http.StatusBadRequest,"invalid WDTT panel URL");return}
 namespace:=parsed.Scheme+"://"+parsed.Host+strings.TrimRight(parsed.EscapedPath(),"/")
 if len(namespace)>512 {writeError(w,http.StatusBadRequest,"WDTT panel URL path is too long");return}
 fetchCtx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
 sourceUsers,err:=client.FetchUsers(fetchCtx)
 if err!=nil {writeError(w,http.StatusBadGateway,"could not authenticate to or read the WDTT panel");return}
 preview,err:=wdttimport.BuildPreview(sourceUsers,wdttimport.ImportPolicy{
  Now:time.Now().UTC(),SourceNamespace:namespace,FingerprintKey:a.wdttImportFingerprintKey,
 })
 if err!=nil {writeError(w,http.StatusInternalServerError,"could not validate WDTT source data");return}
 selected:=make(map[string]bool,len(in.SelectedSourceKeys))
 for _,key:=range in.SelectedSourceKeys {selected[key]=true}
 overrides:=make(map[string]WDTTImportUserOverride,len(in.UserOverrides))
 for _,override:=range in.UserOverrides {overrides[override.SourceFingerprint]=override}
 chosen:=make([]WDTTImportCommitUser,0,len(selected))
 for _,item:=range preview.Users {
  if !selected[item.SourceKey] {continue}
  if !item.Importable {writeError(w,http.StatusUnprocessableEntity,"one or more selected WDTT accounts are no longer eligible; refresh the preview");return}
  source:=item
  target:=item
  targetPlanID:=in.PlanID
  if override,ok:=overrides[item.SourceKey];ok {
   target.Username=override.Username
   target.TargetDeviceLimit=*override.TargetDeviceLimit
   target.QuotaBytes=*override.QuotaBytes
   if override.ExpiresAt==nil {writeError(w,http.StatusBadRequest,"missing per-account expiry override");return}
   if *override.ExpiresAt=="" {
    target.ExpiresAt=nil
   } else {
    expiry,parseErr:=time.Parse(time.RFC3339,*override.ExpiresAt)
    if parseErr!=nil {writeError(w,http.StatusBadRequest,"invalid per-account expiry override");return}
    expiry=expiry.UTC()
    target.ExpiresAt=&expiry
   }
   if override.PlanID!="" {targetPlanID=override.PlanID}
  }
  chosen=append(chosen,WDTTImportCommitUser{Source:source,Target:target,PlanID:targetPlanID})
  delete(selected,item.SourceKey)
 }
 if len(selected)!=0||len(chosen)!=len(in.SelectedSourceKeys) {writeError(w,http.StatusUnprocessableEntity,"WDTT source selection changed; refresh the preview");return}
 actor,ok:=adminIdentityFromRequest(r)
 if !ok {writeError(w,http.StatusUnauthorized,"administrator authentication required");return}
 result,err:=committer.ImportWDTTAccounts(r.Context(),namespace,in.PlanID,in.IdempotencyKey,actor,adminRequestID(r),chosen)
 switch {
 case err==nil:
  w.Header().Set("Cache-Control","no-store")
  writeJSON(w,http.StatusCreated,result)
 case err==ErrWDTTImportAlreadyCommitted,err==ErrWDTTImportSourceAlreadyImported:
  writeError(w,http.StatusConflict,"this WDTT source or import batch has already been imported")
 case err==ErrWDTTImportPlanInvalid:
  writeError(w,http.StatusUnprocessableEntity,"selected plan is unavailable or cannot support the imported device limits and tariff")
 case err==ErrWDTTImportUsernameConflict:
  writeError(w,http.StatusUnprocessableEntity,"one or more destination usernames already exist; edit the conflicting usernames and retry")
 case err==ErrWDTTImportSelectionInvalid:
  writeError(w,http.StatusBadRequest,"selected WDTT accounts are invalid or require review")
 default:
  writeError(w,http.StatusInternalServerError,"WDTT import transaction failed; no accounts were committed")
 }
}

func(a *API)completeImportedAccountSetup(w http.ResponseWriter,r *http.Request) {
 ip:=clientIP(r)
 if retry,limited:=a.limiter.blocked(ip);limited {w.Header().Set("Retry-After",retry.String());writeError(w,http.StatusTooManyRequests,"too many password setup attempts");return}
 var in struct { Token string `json:"token"`; Password string `json:"password"` }
 if decodeBody(w,r,&in)!=nil||len(in.Token)<32||len(in.Token)>128||len(in.Password)<12||len(in.Password)>72 {
  a.limiter.fail(ip);writeError(w,http.StatusBadRequest,"a valid setup token and a 12-72 byte password are required");return
 }
 committer,ok:=a.store.(WDTTImportCommitter)
 if !ok {writeError(w,http.StatusNotImplemented,"account password setup requires PostgreSQL storage");return}
 usernameReader,ok:=a.store.(interface{ImportedAccountUsernameForSetupToken(string)(string,error)})
 if !ok {writeError(w,http.StatusNotImplemented,"account credential export requires PostgreSQL storage");return}
 username,lookupErr:=usernameReader.ImportedAccountUsernameForSetupToken(in.Token)
 if lookupErr!=nil {a.limiter.fail(ip);writeError(w,http.StatusUnauthorized,"password setup token is invalid or expired");return}
 if err:=committer.CompleteImportedAccountSetup(in.Token,in.Password);err!=nil {
  if err==ErrPasswordSetupTokenInvalid {a.limiter.fail(ip);writeError(w,http.StatusUnauthorized,"password setup token is invalid or expired");return}
  writeError(w,http.StatusInternalServerError,"could not complete account password setup");return
 }
 a.limiter.success(ip)
 writeJSON(w,http.StatusOK,map[string]any{"password_set":true,"account_activated":true,"username":username})
}

func(a *API)adminReissueWDTTSetupToken(w http.ResponseWriter,r *http.Request){
 committer,ok:=a.store.(WDTTImportCommitter)
 if !ok{writeError(w,http.StatusServiceUnavailable,"WDTT import storage is unavailable");return}
 var in struct{SourceNamespace string `json:"source_namespace"`;SourceFingerprint string `json:"source_fingerprint"`}
 if decodeBody(w,r,&in)!=nil||strings.TrimSpace(in.SourceNamespace)==""||len(in.SourceNamespace)>512||!wdttFingerprintPattern.MatchString(in.SourceFingerprint){
  writeError(w,http.StatusBadRequest,"source namespace and fingerprint are required");return
 }
 actor,ok:=adminIdentityFromRequest(r);if !ok{writeError(w,http.StatusUnauthorized,"administrator authentication required");return}
 result,err:=committer.ReissueImportedAccountSetupToken(in.SourceNamespace,in.SourceFingerprint,actor,adminRequestID(r))
 switch{
 case err==nil:
  w.Header().Set("Cache-Control","no-store");writeJSON(w,http.StatusOK,result)
 case err==ErrWDTTImportSourceNotFound:
  writeError(w,http.StatusNotFound,"imported account not found")
 case err==ErrImportedAccountAlreadyActive:
  writeError(w,http.StatusConflict,"account has already completed password setup")
 case err==ErrWDTTImportSelectionInvalid:
  writeError(w,http.StatusBadRequest,"invalid imported account reference")
 default:
  writeError(w,http.StatusInternalServerError,"could not reissue imported account setup token")
 }
}
