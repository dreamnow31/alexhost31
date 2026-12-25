package accountapi

import (
	"errors"
	"net/http"
	"time"
)

func (a *API) listRegions(w http.ResponseWriter, r *http.Request) {
	store, ok := a.store.(RegionStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "region registry requires PostgreSQL storage")
		return
	}
	regions, err := store.ListRegions()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load regions")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"regions": regions,
		"heartbeat_ttl_seconds": 120,
	})
}

func (a *API) accountRegion(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	store, ok := a.store.(RegionStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "region registry requires PostgreSQL storage")
		return
	}
	binding, err := store.RegionForToken(token)
	switch {
	case errors.Is(err, ErrRegionSessionInvalid):
		writeError(w, http.StatusUnauthorized, "session expired or revoked")
		return
	case errors.Is(err, ErrRegionBindingNotFound):
		writeError(w, http.StatusNotFound, "account has no active VPN region")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "could not load account region")
		return
	}
	writeJSON(w, http.StatusOK, binding)
}

func (a *API) regionHeartbeat(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "region agent authentication required")
		return
	}
	store, ok := a.store.(RegionStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "region registry requires PostgreSQL storage")
		return
	}
	var in RegionHeartbeat
	if decodeBody(w, r, &in) != nil {
		writeError(w, http.StatusBadRequest, "invalid heartbeat")
		return
	}
	err := store.RecordRegionHeartbeat(r.PathValue("regionID"), token, in)
	switch {
	case errors.Is(err, ErrRegionNotFound):
		writeError(w, http.StatusNotFound, "region not found or disabled")
		return
	case errors.Is(err, ErrRegionAgentUnauthorized):
		writeError(w, http.StatusUnauthorized, "invalid region agent credentials")
		return
	case err != nil:
		writeError(w, http.StatusBadRequest, "invalid or unprocessable heartbeat")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"accepted": true,
		"server_time": time.Now().UTC(),
	})
}


// accountLocations exposes the central region catalog in the shape consumed by
// the Android personal cabinet. The account session is validated independently
// of the active VPN binding so customers can browse locations before connecting.
func (a *API) accountLocations(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	validator, ok := a.store.(AccountSessionValidator)
	if !ok {
		writeError(w, http.StatusNotImplemented, "account session validation is unavailable")
		return
	}
	if err := validator.ValidateAccountSession(token); err != nil {
		if errors.Is(err, ErrAccountSessionInvalid) {
			writeError(w, http.StatusUnauthorized, "session expired or revoked")
		} else {
			writeError(w, http.StatusInternalServerError, "could not validate account session")
		}
		return
	}
	store, ok := a.store.(RegionStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "region registry requires PostgreSQL storage")
		return
	}
	regions, err := store.ListRegions()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load account locations")
		return
	}
	locations := make([]map[string]any, 0, len(regions))
	for _, region := range regions {
		status := "offline"
		if region.Status == "online" {
			if region.Available {
				status = "available"
			} else {
				status = "busy"
			}
		}
		locations = append(locations, map[string]any{
			"id": region.ID,
			"name": region.DisplayName,
			"country_code": region.CountryCode,
			"city": "",
			"status": status,
			"load_percent": region.LoadPercent,
			"maintenance": false,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"locations": locations,
		"generated_at": time.Now().UTC(),
	})
}
