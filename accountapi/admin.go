package accountapi

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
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
	"super_admin": {
		"admin.profile.read": true, "admin.audit.read": true, "admins.manage": true,
		"plans.read": true, "plans.write": true, "plans.publish": true,
		"billing.read": true, "billing.write": true,
	},
	"billing_admin": {
		"admin.profile.read": true, "admin.audit.read": true,
		"plans.read": true, "plans.write": true, "plans.publish": true,
		"billing.read": true, "billing.write": true,
	},
	"support_readonly": {
		"admin.profile.read": true, "admin.audit.read": true,
		"plans.read": true, "billing.read": true,
	},
}

func AdminHasPermission(role, permission string) bool {
	permissions, ok := adminPermissions[role]
	return ok && permissions[permission]
}

func (a *API) registerAdminRoutes(m *http.ServeMux) {
	m.HandleFunc("POST /api/v1/admin/auth/login", a.adminLogin)
	m.Handle("POST /api/v1/admin/auth/logout", a.requireAdminPermission("", http.HandlerFunc(a.adminLogout)))
	m.Handle("GET /api/v1/admin/me", a.requireAdminPermission("admin.profile.read", http.HandlerFunc(a.adminMe)))
}

func (a *API) adminLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if retry, limited := a.adminLimiter.blocked(ip); limited {
		w.Header().Set("Retry-After", retry.String())
		writeError(w, http.StatusTooManyRequests, "too many administrator login attempts")
		return
	}
	var in struct {
		Email string `json:"email"`
		Password string `json:"password"`
	}
	if decodeBody(w, r, &in) != nil || strings.TrimSpace(in.Email) == "" || in.Password == "" {
		a.adminLimiter.fail(ip)
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	store, ok := a.store.(AdminStore)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "administrator authentication is unavailable")
		return
	}
	token, err := store.AuthenticateAdmin(in.Email, in.Password)
	if err != nil {
		a.adminLimiter.fail(ip)
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	a.adminLimiter.success(ip)
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": token, "token_type": "Bearer", "expires_in": int(adminSessionTTL.Seconds()),
	})
}

type adminIdentityContextKey struct{}

func (a *API) requireAdminPermission(permission string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := bearerToken(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "administrator authentication required")
			return
		}
		store, ok := a.store.(AdminStore)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "administrator authentication is unavailable")
			return
		}
		identity, err := store.AdminForToken(token)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "administrator session expired or revoked")
			return
		}
		if permission != "" && !AdminHasPermission(identity.Role, permission) {
			writeError(w, http.StatusForbidden, "administrator permission denied")
			return
		}
		ctx := r.Context()
		_ = ctx
		next.ServeHTTP(w, r.WithContext(withAdminIdentity(r, identity)))
	})
}

func withAdminIdentity(r *http.Request, identity AdminIdentity) *http.Request {
	return r.WithContext(contextWithAdmin(r, identity))
}

func (a *API) adminMe(w http.ResponseWriter, r *http.Request) {
	identity, ok := adminIdentityFromRequest(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "administrator authentication required")
		return
	}
	writeJSON(w, http.StatusOK, identity)
}

func (a *API) adminLogout(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "administrator authentication required")
		return
	}
	store, ok := a.store.(AdminStore)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "administrator authentication is unavailable")
		return
	}
	if err := store.RevokeAdminToken(token); err != nil {
		writeError(w, http.StatusInternalServerError, "could not revoke administrator session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func adminTokenDigest(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func decodeAdminIdentity(raw json.RawMessage) (AdminIdentity, error) {
	var identity AdminIdentity
	if err := json.Unmarshal(raw, &identity); err != nil {
		return AdminIdentity{}, err
	}
	if identity.ID == "" || identity.Email == "" || !validAdminRole(identity.Role) {
		return AdminIdentity{}, errors.New("invalid administrator identity")
	}
	return identity, nil
}

func validAdminRole(role string) bool {
	_, ok := adminPermissions[role]
	return ok
}
