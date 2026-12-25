package accountapi

import (
	"errors"
	"net/http"
)

func (a *API) accountBillingHistory(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	store, ok := a.store.(BillingHistoryStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "billing history requires PostgreSQL storage")
		return
	}
	result, err := store.ListAccountBillingHistory(token)
	if errors.Is(err, ErrBillingHistorySessionInvalid) {
		writeError(w, http.StatusUnauthorized, "session expired or revoked")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load billing history")
		return
	}
	writeJSON(w, http.StatusOK, result)
}
