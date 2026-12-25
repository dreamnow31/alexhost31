package accountapi

import (
	"context"
	"errors"
	"net/http"
)

type regionalTrafficBindingsStore interface {
	ListRegionalTrafficBindings(ctx context.Context, regionID, token string) (RegionalTrafficBindings, error)
}

func (a *API) regionTrafficBindings(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "region agent authentication required")
		return
	}
	store, ok := a.store.(regionalTrafficBindingsStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "regional traffic bindings require PostgreSQL storage")
		return
	}
	result, err := store.ListRegionalTrafficBindings(r.Context(), r.PathValue("regionID"), token)
	switch {
	case errors.Is(err, ErrRegionNotFound):
		writeError(w, http.StatusNotFound, "region not found")
		return
	case errors.Is(err, ErrRegionalTrafficUnauthorized):
		writeError(w, http.StatusUnauthorized, "invalid regional agent credentials")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "could not load regional traffic bindings")
		return
	}
	writeJSON(w, http.StatusOK, result)
}
