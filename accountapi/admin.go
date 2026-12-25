package accountapi

import (
 "context"
  "net/http"
 "strings"
 "time"
)

const adminSessionTTL = 8 * time.Hour

type AdminIdentity struct {
 ID string `json:"id"`
 Email string `json:"email"`
 Role string `json:"role"`
}

type AdminStore interface {
 AuthenticateAdmin(email, password string) (string, error)
 AdminForToken(token string) (AdminIdentity, error)
 RevokeAdminToken(token string) error
 BootstrapSuperAdmin(email, password string) error
}

var adminPermissions = map[string]map[string]bool{
 "super_admin": {"admin.profile.read":true,"admin.audit.read":true,"admins.manage":true,"plans.read":true,"plans.write":true,"plans.publish":true,"billing.read":true,"billing.write":true,"clients.import.preview":true,"clients.import.commit":true,"regions.read":true,"regions.write":true,"support.read":true,"support.write":true,"announcements.read":true,"announcements.write":true},
 "billing_admin": {"admin.profile.read":true,"admin.audit.read":true,"plans.read":true,"plans.write":true,"plans.publish":true,"billing.read":true,"billing.write":true,"regions.read":true},
 "support_readonly": {"admin.profile.read":true,"admin.audit.read":true,"plans.read":true,"billing.read":true,"regions.read":true,"support.read":true},
 "support_admin": {"admin.profile.read":true,"admin.audit.read":true,"support.read":true,"support.write":true},
}

func AdminHasPermission(role, permission string) bool {
 permissions, ok := adminPermissions[role]
 return ok && permissions[permission]
}

func validAdminRole(role string) bool { _, ok := adminPermissions[role]; return ok }

type adminIdentityContextKey struct{}

func (a *API) registerAdminRoutes(m *http.ServeMux) {
 m.HandleFunc("POST /api/v1/admin/auth/login", a.adminLogin)
 m.Handle("POST /api/v1/admin/auth/logout", a.requireAdminPermission("", http.HandlerFunc(a.adminLogout)))
 m.Handle("GET /api/v1/admin/me", a.requireAdminPermission("admin.profile.read", http.HandlerFunc(a.adminMe)))
 a.registerAdminCatalogRoutes(m)
 a.registerAdminTrafficBillingRoutes(m)
 a.registerAdminTrafficBillingUIRoutes(m)
 a.registerWDTTImportRoutes(m)
 a.registerAdminRegionRoutes(m)
 a.registerAdminCommunityRoutes(m)
 a.registerAdminAnnouncementRoutes(m)
 a.registerAdminAnnouncementUIRoutes(m)
 a.registerAdminSupportUIRoutes(m)
}

func (a *API) adminLogin(w http.ResponseWriter, r *http.Request) {
 if !a.rateCheck(w, r, a.adminLimiter, "admin-login") { return }
 var in struct { Email string `json:"email"`; Password string `json:"password"` }
 if decodeBody(w,r,&in) != nil || strings.TrimSpace(in.Email)=="" || in.Password=="" {
  if !a.rateFail(w,r,a.adminLimiter,"admin-login"){return}; writeError(w,http.StatusUnauthorized,"invalid credentials"); return
 }
 store, ok := a.store.(AdminStore)
 if !ok { writeError(w,http.StatusServiceUnavailable,"administrator authentication is unavailable"); return }
 token, err := store.AuthenticateAdmin(in.Email,in.Password)
 if err != nil { if !a.rateFail(w,r,a.adminLimiter,"admin-login"){return}; writeError(w,http.StatusUnauthorized,"invalid credentials"); return }
 if !a.rateSuccess(w,r,a.adminLimiter,"admin-login"){ _ = store.RevokeAdminToken(token); return }
 writeJSON(w,http.StatusOK,map[string]any{"access_token":token,"token_type":"Bearer","expires_in":int(adminSessionTTL.Seconds())})
}

func (a *API) requireAdminPermission(permission string, next http.Handler) http.Handler {
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request) {
  token,ok:=bearerToken(r)
  if !ok { writeError(w,http.StatusUnauthorized,"administrator authentication required"); return }
  store,ok:=a.store.(AdminStore)
  if !ok { writeError(w,http.StatusServiceUnavailable,"administrator authentication is unavailable"); return }
  identity,err:=store.AdminForToken(token)
  if err!=nil { writeError(w,http.StatusUnauthorized,"administrator session expired or revoked"); return }
  if permission!="" && !AdminHasPermission(identity.Role,permission) { writeError(w,http.StatusForbidden,"administrator permission denied"); return }
  ctx:=context.WithValue(r.Context(),adminIdentityContextKey{},identity)
  next.ServeHTTP(w,r.WithContext(ctx))
 })
}

func adminIdentityFromRequest(r *http.Request) (AdminIdentity,bool) {
 identity,ok:=r.Context().Value(adminIdentityContextKey{}).(AdminIdentity)
 return identity,ok
}

func (a *API) adminMe(w http.ResponseWriter,r *http.Request) {
 identity,ok:=adminIdentityFromRequest(r)
 if !ok { writeError(w,http.StatusUnauthorized,"administrator authentication required"); return }
 writeJSON(w,http.StatusOK,identity)
}

func (a *API) adminLogout(w http.ResponseWriter,r *http.Request) {
 token,ok:=bearerToken(r)
 if !ok { writeError(w,http.StatusUnauthorized,"administrator authentication required"); return }
 store,ok:=a.store.(AdminStore)
 if !ok { writeError(w,http.StatusServiceUnavailable,"administrator authentication is unavailable"); return }
 if err:=store.RevokeAdminToken(token); err!=nil { writeError(w,http.StatusInternalServerError,"could not revoke administrator session"); return }
 writeJSON(w,http.StatusOK,map[string]bool{"ok":true})
}

func adminClientIP(r *http.Request) string {
 return clientIP(r)
}
