package accountapi

import (
	"errors"
	"net/http"
	"strings"
)

func (a *API) regionAgentStore() (RegionAgentStore, bool) {
	store, ok := a.store.(RegionAgentStore)
	return store, ok
}

func (a *API) authenticateRegionAgentRequest(w http.ResponseWriter, r *http.Request, store RegionAgentStore) (string, bool) {
	token, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "region agent authentication required")
		return "", false
	}
	regionID, err := store.AuthenticateRegionAgent(token)
	if errors.Is(err, ErrRegionAgentUnauthorized) {
		writeError(w, http.StatusUnauthorized, "invalid region agent credential")
		return "", false
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not authenticate region agent")
		return "", false
	}
	return regionID, true
}

func (a *API) claimRegionSpeedPolicy(w http.ResponseWriter, r *http.Request) {
	store, ok := a.regionAgentStore()
	if !ok {
		writeError(w, http.StatusNotImplemented, "region agent delivery requires PostgreSQL storage")
		return
	}
	regionID, ok := a.authenticateRegionAgentRequest(w, r, store)
	if !ok {
		return
	}
	event, err := store.ClaimRegionSpeedPolicy(regionID)
	if errors.Is(err, ErrNoRegionSpeedPolicy) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not claim region speed policy")
		return
	}
	writeJSON(w, http.StatusOK, event)
}

func (a *API) acknowledgeRegionSpeedPolicy(w http.ResponseWriter, r *http.Request) {
	store, ok := a.regionAgentStore()
	if !ok {
		writeError(w, http.StatusNotImplemented, "region agent delivery requires PostgreSQL storage")
		return
	}
	regionID, ok := a.authenticateRegionAgentRequest(w, r, store)
	if !ok {
		return
	}
	var input struct {
		LeaseToken string `json:"lease_token"`
		Success *bool `json:"success"`
		ErrorCode string `json:"error_code,omitempty"`
	}
	if decodeBody(w, r, &input) != nil || input.Success == nil {
		writeError(w, http.StatusBadRequest, "lease_token and success are required")
		return
	}
	input.ErrorCode = strings.TrimSpace(input.ErrorCode)
	err := store.AcknowledgeRegionSpeedPolicy(
		regionID,
		r.PathValue("eventID"),
		input.LeaseToken,
		*input.Success,
		input.ErrorCode,
	)
	switch {
	case errors.Is(err, ErrRegionSpeedPolicyNotFound):
		writeError(w, http.StatusNotFound, "region speed policy event not found")
	case errors.Is(err, ErrRegionSpeedPolicyLeaseLost):
		writeError(w, http.StatusConflict, "region speed policy lease is no longer valid")
	case err != nil:
		if strings.Contains(err.Error(), "invalid") {
			writeError(w, http.StatusBadRequest, err.Error())
		} else {
			writeError(w, http.StatusInternalServerError, "could not acknowledge region speed policy")
		}
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
