package accountapi

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type AccountStore interface {
	Authenticate(username, password string) (string, error)
	SummaryForToken(token string) (Summary, error)
	RevokeToken(token string) error
}

type API struct {
	store AccountStore
	limiter *loginLimiter
}

func NewHTTPHandler(store AccountStore) http.Handler {
	api := &API{store: store, limiter: newLoginLimiter()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", api.health)
	mux.HandleFunc("POST /api/v1/auth/login", api.login)
	mux.HandleFunc("POST /api/v1/auth/logout", api.logout)
	mux.HandleFunc("GET /api/v1/account/summary", api.summary)
	mux.HandleFunc("GET /api/v1/account/devices", api.listDevices)
	mux.HandleFunc("POST /api/v1/account/devices", api.registerDevice)
	mux.HandleFunc("DELETE /api/v1/account/devices/{deviceID}", api.revokeDevice)
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func (a *API) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status":"ok"})
}

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if retry, limited := a.limiter.blocked(ip); limited {
		w.Header().Set("Retry-After", retry.String())
		writeError(w, http.StatusTooManyRequests, "too many login attempts")
		return
	}
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeBody(w, r, &input); err != nil {
		a.limiter.fail(ip)
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if strings.TrimSpace(input.Username) == "" || input.Password == "" {
		a.limiter.fail(ip)
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	token, err := a.store.Authenticate(input.Username, input.Password)
	if err != nil {
		a.limiter.fail(ip)
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	a.limiter.success(ip)
	writeJSON(w, http.StatusOK, map[string]string{"access_token": token, "token_type":"Bearer"})
}

func (a *API) summary(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	summary, err := a.store.SummaryForToken(token)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "session expired or revoked")
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	if err := a.store.RevokeToken(token); err != nil {
		writeError(w, http.StatusInternalServerError, "could not revoke session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok":true})
}

func (a *API) listDevices(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok { writeError(w, http.StatusUnauthorized, "authentication required"); return }
	store, ok := a.store.(DeviceStore)
	if !ok { writeError(w, http.StatusNotImplemented, "device management requires PostgreSQL storage"); return }
	devices, err := store.ListDevices(token)
	if err != nil { writeError(w, http.StatusUnauthorized, "session expired or revoked"); return }
	writeJSON(w, http.StatusOK, map[string]any{"devices":devices, "included_devices":5, "max_devices":50, "extra_device_monthly_kopecks":2000})
}

func (a *API) registerDevice(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok { writeError(w, http.StatusUnauthorized, "authentication required"); return }
	store, ok := a.store.(DeviceStore)
	if !ok { writeError(w, http.StatusNotImplemented, "device management requires PostgreSQL storage"); return }
	var input struct {
		DeviceKey string `json:"device_key"`
		DisplayName string `json:"display_name"`
		Platform string `json:"platform"`
	}
	if err := decodeBody(w, r, &input); err != nil { writeError(w, http.StatusBadRequest, "invalid request"); return }
	device, err := store.RegisterDevice(token, input.DeviceKey, input.DisplayName, input.Platform)
	if errors.Is(err, ErrDevicePaymentRequired) {
		writeJSON(w, http.StatusPaymentRequired, map[string]any{"code":"additional_device_payment_required", "message":"the first five devices are included; an additional device costs 20 RUB per month", "monthly_price_kopecks":2000})
		return
	}
	if err != nil {
		if strings.Contains(err.Error(), "device_key") || strings.Contains(err.Error(), "display_name") || strings.Contains(err.Error(), "platform") {
			writeError(w, http.StatusBadRequest, err.Error()); return
		}
		if strings.Contains(err.Error(), "session") { writeError(w, http.StatusUnauthorized, "session expired or revoked"); return }
		writeError(w, http.StatusInternalServerError, "could not register device"); return
	}
	writeJSON(w, http.StatusCreated, device)
}

func (a *API) revokeDevice(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok { writeError(w, http.StatusUnauthorized, "authentication required"); return }
	store, ok := a.store.(DeviceStore)
	if !ok { writeError(w, http.StatusNotImplemented, "device management requires PostgreSQL storage"); return }
	if err := store.RevokeDevice(token, r.PathValue("deviceID")); err != nil {
		if errors.Is(err, ErrDeviceNotFound) { writeError(w, http.StatusNotFound, "device not found"); return }
		if strings.Contains(err.Error(), "invalid input syntax") { writeError(w, http.StatusBadRequest, "invalid device id"); return }
		writeError(w, http.StatusInternalServerError, "could not revoke device"); return
	}
	w.WriteHeader(http.StatusNoContent)
}

func bearerToken(r *http.Request) (string, bool) {
	const prefix = "Bearer "
	value := r.Header.Get("Authorization")
	if !strings.HasPrefix(value, prefix) { return "", false }
	token := strings.TrimSpace(strings.TrimPrefix(value, prefix))
	return token, token != "" && len(token) <= 256
}

func decodeBody(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	defer r.Body.Close()
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil { return err }
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("request must contain one JSON object")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"message":message})
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		ip := net.ParseIP(host)
		if ip != nil && ip.IsLoopback() {
			if forwarded := net.ParseIP(strings.TrimSpace(r.Header.Get("X-Real-IP"))); forwarded != nil { return forwarded.String() }
		}
		return host
	}
	return r.RemoteAddr
}

type attemptState struct {
	count int
	start time.Time
	blockedUntil time.Time
}

type loginLimiter struct {
	mu sync.Mutex
	attempts map[string]attemptState
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{attempts: make(map[string]attemptState)}
}

func (l *loginLimiter) blocked(ip string) (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	state := l.attempts[ip]
	if now.Before(state.blockedUntil) { return time.Until(state.blockedUntil).Round(time.Second), true }
	if !state.start.IsZero() && now.Sub(state.start) > 15*time.Minute { delete(l.attempts, ip) }
	return 0, false
}

func (l *loginLimiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.attempts) > 4096 {
		for key, value := range l.attempts {
			if now.Sub(value.start) > 15*time.Minute && now.After(value.blockedUntil) { delete(l.attempts, key) }
		}
	}
	state := l.attempts[ip]
	if state.start.IsZero() || now.Sub(state.start) > 15*time.Minute { state = attemptState{start:now} }
	state.count++
	if state.count >= 5 { state.blockedUntil = now.Add(15*time.Minute) }
	l.attempts[ip] = state
}

func (l *loginLimiter) success(ip string) {
	l.mu.Lock()
	delete(l.attempts, ip)
	l.mu.Unlock()
}
