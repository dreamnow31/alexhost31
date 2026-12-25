package accountapi

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"time"
)

const maxTrafficBillingPricePerGBKopecks int64 = 100_000_000

var (
	ErrAdminTrafficBillingSettingsNotFound = errors.New("traffic billing settings not found")
	ErrAdminTrafficBillingVersionConflict = errors.New("traffic billing settings version conflict")
)

type AdminTrafficBillingSettings struct {
	Enabled             bool      `json:"enabled"`
	PricePerGBKopecks   int64     `json:"price_per_gb_kopecks"`
	Version             int64     `json:"version"`
	UpdatedAt           time.Time `json:"updated_at"`
}

type AdminTrafficBillingStore interface {
	GetAdminTrafficBillingSettings() (AdminTrafficBillingSettings, error)
	UpdateAdminTrafficBillingSettings(int64, bool, int64, AdminIdentity, string) error
}

func (a *API) registerAdminTrafficBillingRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/admin/billing/traffic", a.requireAdminPermission("billing.read", http.HandlerFunc(a.adminGetTrafficBillingSettings)))
	mux.Handle("PUT /api/v1/admin/billing/traffic", a.requireAdminPermission("billing.write", http.HandlerFunc(a.adminUpdateTrafficBillingSettings)))
}

func (a *API) adminTrafficBillingStore(w http.ResponseWriter) (AdminTrafficBillingStore, bool) {
	store, ok := a.store.(AdminTrafficBillingStore)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "traffic billing settings storage is unavailable")
	}
	return store, ok
}

func (a *API) adminGetTrafficBillingSettings(w http.ResponseWriter, _ *http.Request) {
	store, ok := a.adminTrafficBillingStore(w)
	if !ok {
		return
	}
	settings, err := store.GetAdminTrafficBillingSettings()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "could not load traffic billing settings")
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (a *API) adminUpdateTrafficBillingSettings(w http.ResponseWriter, r *http.Request) {
	store, ok := a.adminTrafficBillingStore(w)
	if !ok {
		return
	}
	var in struct {
		ExpectedVersion   int64 `json:"expected_version"`
		Enabled           bool  `json:"enabled"`
		PricePerGBKopecks int64 `json:"price_per_gb_kopecks"`
	}
	if decodeBody(w, r, &in) != nil || in.ExpectedVersion < 1 {
		writeError(w, http.StatusBadRequest, "expected_version is required")
		return
	}
	if in.PricePerGBKopecks < 0 || in.PricePerGBKopecks > maxTrafficBillingPricePerGBKopecks || (in.Enabled && in.PricePerGBKopecks == 0) {
		writeError(w, http.StatusBadRequest, "price_per_gb_kopecks must be positive when enabled and no greater than 100000000")
		return
	}
	actor, ok := adminActor(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "administrator authentication required")
		return
	}
	err := store.UpdateAdminTrafficBillingSettings(in.ExpectedVersion, in.Enabled, in.PricePerGBKopecks, actor, adminRequestID(r))
	switch {
	case errors.Is(err, ErrAdminTrafficBillingSettingsNotFound):
		writeError(w, http.StatusNotFound, "traffic billing settings not found")
	case errors.Is(err, ErrAdminTrafficBillingVersionConflict):
		writeError(w, http.StatusConflict, "traffic billing settings changed; reload before editing")
	case err != nil:
		writeError(w, http.StatusInternalServerError, "could not update traffic billing settings")
	default:
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled": in.Enabled, "price_per_gb_kopecks": in.PricePerGBKopecks,
			"version": in.ExpectedVersion + 1,
		})
	}
}

func (s *PostgresStore) GetAdminTrafficBillingSettings() (AdminTrafficBillingSettings, error) {
	var settings AdminTrafficBillingSettings
	err := s.db.QueryRow(`SELECT enabled, price_per_gb_kopecks, version, updated_at
		FROM traffic_billing_settings WHERE id=1`).
		Scan(&settings.Enabled, &settings.PricePerGBKopecks, &settings.Version, &settings.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return settings, ErrAdminTrafficBillingSettingsNotFound
	}
	if err != nil {
		return settings, fmt.Errorf("load traffic billing settings: %w", err)
	}
	return settings, nil
}

func (s *PostgresStore) UpdateAdminTrafficBillingSettings(expectedVersion int64, enabled bool, pricePerGBKopecks int64, actor AdminIdentity, requestID string) error {
	if expectedVersion < 1 || pricePerGBKopecks < 0 || pricePerGBKopecks > maxTrafficBillingPricePerGBKopecks || (enabled && pricePerGBKopecks == 0) {
		return errors.New("invalid traffic billing settings")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin traffic billing settings update: %w", err)
	}
	defer tx.Rollback()

	var version int64
	err = tx.QueryRow(`UPDATE traffic_billing_settings
		SET enabled=$1, price_per_gb_kopecks=$2, version=version+1, updated_at=now()
		WHERE id=1 AND version=$3
		RETURNING version`, enabled, pricePerGBKopecks, expectedVersion).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		var exists bool
		if lookupErr := tx.QueryRow("SELECT TRUE FROM traffic_billing_settings WHERE id=1").Scan(&exists); errors.Is(lookupErr, sql.ErrNoRows) {
			return ErrAdminTrafficBillingSettingsNotFound
		} else if lookupErr != nil {
			return fmt.Errorf("check traffic billing settings version: %w", lookupErr)
		}
		return ErrAdminTrafficBillingVersionConflict
	}
	if err != nil {
		return fmt.Errorf("update traffic billing settings: %w", err)
	}
	if err := insertAdminAudit(tx, actor, requestID, "traffic_billing_settings.updated", "billing", "traffic", map[string]any{
		"enabled": enabled, "price_per_gb_kopecks": pricePerGBKopecks, "version": version,
	}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit traffic billing settings: %w", err)
	}
	return nil
}
