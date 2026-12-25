package accountapi

import "net/http"

func (a *API) accountPlans(w http.ResponseWriter, _ *http.Request) {
	store, ok := a.store.(AccountPlanCatalogStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "plan catalog requires PostgreSQL storage")
		return
	}
	result, err := store.ListPublicAccountPlans()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load plan catalog")
		return
	}
	writeJSON(w, http.StatusOK, result)
}
