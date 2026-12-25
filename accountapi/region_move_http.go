package accountapi

import (
	"errors"
	"net/http"
	"strings"
)

// NewHTTPHandlerWithRegionMove exposes customer-initiated region migration
// only when the caller explicitly supplies a configured coordinator. Existing
// constructors remain unchanged and do not enable this endpoint.
func NewHTTPHandlerWithRegionMove(store AccountStore, cfg YooMoneyConfig, adminEnabled bool, fingerprintKey []byte, cipher *RegistrationDeliveryCipher, coordinator *RegionMoveCoordinator) http.Handler {
	return NewHTTPHandlerWithRegionMoveAndSharedRateLimiter(store, cfg, adminEnabled, fingerprintKey, cipher, nil, coordinator)
}

func NewHTTPHandlerWithRegionMoveAndSharedRateLimiter(store AccountStore, cfg YooMoneyConfig, adminEnabled bool, fingerprintKey []byte, cipher *RegistrationDeliveryCipher, limiter *SharedRateLimiter, coordinator *RegionMoveCoordinator) http.Handler {
	base := newHTTPHandler(store, cfg, adminEnabled, fingerprintKey, cipher, limiter)
	api := &API{store: store, regionMoveCoordinator: coordinator, limiter: newLoginLimiter(), sharedLimiter: limiter}
	if _, ok := store.(*PostgresStore); ok { api.requireSharedRateLimiter = true }
	mux := http.NewServeMux()
	if coordinator != nil {
		mux.HandleFunc("POST /api/v1/account/region/move", api.moveAccountRegion)
		mux.HandleFunc("GET /api/v1/account/region/move", api.regionMoveStatus)
	}
	mux.Handle("/", base)
	return securityHeaders(mux)
}

func (a *API) moveAccountRegion(w http.ResponseWriter, r *http.Request) {
	if !a.rateCheck(w, r, a.limiter, "customer-region-move") { return }
	if a.regionMoveCoordinator == nil {
		writeError(w, http.StatusServiceUnavailable, "region migration is not configured")
		return
	}
	token, ok := bearerToken(r)
	if !ok {
		if !a.rateFail(w, r, a.limiter, "customer-region-move") { return }
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	identityStore, ok := a.store.(interface{ AccountIDForToken(string) (string, error) })
	if !ok {
		writeError(w, http.StatusNotImplemented, "account identity lookup is unavailable")
		return
	}
	accountID, err := identityStore.AccountIDForToken(token)
	if err != nil {
		if !a.rateFail(w, r, a.limiter, "customer-region-move") { return }
		if errors.Is(err, ErrRegionSessionInvalid) {
			writeError(w, http.StatusUnauthorized, "session expired or revoked")
		} else {
			writeError(w, http.StatusInternalServerError, "could not validate account session")
		}
		return
	}
	var in struct {
		TargetRegionID string `json:"target_region_id"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if decodeBody(w, r, &in) != nil || strings.TrimSpace(in.TargetRegionID) == "" || strings.TrimSpace(in.IdempotencyKey) == "" {
		if !a.rateFail(w, r, a.limiter, "customer-region-move") { return }
		writeError(w, http.StatusBadRequest, "target_region_id and idempotency_key are required")
		return
	}
	if !a.rateSuccess(w, r, a.limiter, "customer-region-move") { return }
	move, err := a.regionMoveCoordinator.RequestAccountMove(r.Context(), accountID, in.TargetRegionID, in.IdempotencyKey)
	if err != nil {
		switch {
		case errors.Is(err, ErrRegionMoveConflict):
			writeJSON(w, http.StatusConflict, map[string]any{"message": "another region move is active or the idempotency key conflicts", "operation": move})
		case errors.Is(err, ErrRegionMoveUnavailable):
			writeError(w, http.StatusServiceUnavailable, "target region is unavailable")
		case errors.Is(err, ErrClientConfigSubscriptionRequired):
			writeError(w, http.StatusPaymentRequired, "an active subscription is required")
		default:
			writeError(w, http.StatusBadRequest, "region move request could not be accepted")
		}
		return
	}
	if move.Status == regionMoveCompleted || move.Status == regionMoveRolledBack {
		writeJSON(w, http.StatusOK, map[string]any{"operation": move})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"operation": move, "queued": true})
}

func (a *API) regionMoveStatus(w http.ResponseWriter, r *http.Request) {
	if !a.rateCheck(w, r, a.limiter, "customer-region-move-status") { return }
	if a.regionMoveCoordinator == nil {
		writeError(w, http.StatusServiceUnavailable, "region migration is not configured")
		return
	}
	token, ok := bearerToken(r)
	if !ok {
		if !a.rateFail(w, r, a.limiter, "customer-region-move-status") { return }
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	identityStore, ok := a.store.(interface{ AccountIDForToken(string) (string, error) })
	if !ok {
		writeError(w, http.StatusNotImplemented, "account identity lookup is unavailable")
		return
	}
	accountID, err := identityStore.AccountIDForToken(token)
	if err != nil {
		if !a.rateFail(w, r, a.limiter, "customer-region-move-status") { return }
		if errors.Is(err, ErrRegionSessionInvalid) {
			writeError(w, http.StatusUnauthorized, "session expired or revoked")
		} else {
			writeError(w, http.StatusInternalServerError, "could not validate account session")
		}
		return
	}
	if !a.rateSuccess(w, r, a.limiter, "customer-region-move-status") { return }
	statusStore, ok := a.regionMoveCoordinator.Store.(RegionMoveStatusStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "region move status lookup is unavailable")
		return
	}
	move, err := statusStore.LatestRegionMove(r.Context(), accountID)
	if errors.Is(err, ErrRegionMoveNotFound) {
		writeError(w, http.StatusNotFound, "no region move operation found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load region move status")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"operation": move})
}
