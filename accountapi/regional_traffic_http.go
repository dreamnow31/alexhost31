package accountapi

import (
	"context"
	"errors"
	"net/http"
	"time"
)

type regionalTrafficSnapshotStore interface {
	RecordRegionalTrafficSnapshot(ctx context.Context, regionID, token string, in RegionalTrafficSnapshot) (RegionalTrafficSnapshotResult, error)
}

func (a *API) regionTrafficSnapshot(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "region agent authentication required")
		return
	}
	store, ok := a.store.(regionalTrafficSnapshotStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "regional traffic ingestion requires PostgreSQL storage")
		return
	}
	var in RegionalTrafficSnapshot
	if decodeBody(w, r, &in) != nil {
		writeError(w, http.StatusBadRequest, "invalid traffic snapshot")
		return
	}
	result, err := store.RecordRegionalTrafficSnapshot(r.Context(), r.PathValue("regionID"), token, in)
	switch {
	case errors.Is(err, ErrRegionNotFound):
		writeError(w, http.StatusNotFound, "region not found or disabled")
		return
	case errors.Is(err, ErrRegionalTrafficUnauthorized):
		writeError(w, http.StatusUnauthorized, "invalid regional agent credentials")
		return
	case errors.Is(err, ErrRegionalTrafficBinding):
		writeError(w, http.StatusNotFound, "regional account binding not found")
		return
	case errors.Is(err, ErrRegionalTrafficStale):
		writeError(w, http.StatusConflict, "traffic snapshot is stale")
		return
	case errors.Is(err, ErrRegionalTrafficConflict):
		writeError(w, http.StatusConflict, "traffic snapshot sequence conflicts")
		return
	case errors.Is(err, ErrRegionalTrafficInvalid):
		writeError(w, http.StatusBadRequest, "invalid traffic snapshot")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "could not record regional traffic snapshot")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"accepted": result.Accepted,
		"duplicate": result.Duplicate,
		"stale": result.Stale,
		"sequence": result.Sequence,
		"server_time": time.Now().UTC(),
	})
}
