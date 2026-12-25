package accountapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

var (
	ErrTrafficPaygPolicyNotFound = errors.New("traffic pay-as-you-go policy not found")
	ErrTrafficPaygPolicyVersionConflict = errors.New("traffic pay-as-you-go policy version conflict")
)

const maxTrafficPaygPriceKopecksPerGB int64 = 1_000_000_000

type TrafficPaygPolicy struct {
	Enabled bool `json:"enabled"`
	PriceKopecksPerGB int64 `json:"price_kopecks_per_gb"`
}

type VersionedTrafficPaygPolicy struct {
	TrafficPaygPolicy
	Version int64 `json:"version"`
}

type AdminTrafficBillingStore interface {
	AdminTrafficPaygPolicy() (VersionedTrafficPaygPolicy, error)
	UpdateAdminTrafficPaygPolicy(int64, TrafficPaygPolicy, AdminIdentity, string) error
}

func validateTrafficPaygPolicy(policy TrafficPaygPolicy) error {
	if policy.PriceKopecksPerGB < 0 || policy.PriceKopecksPerGB > maxTrafficPaygPriceKopecksPerGB {
		return errors.New("traffic price must be between 0 and 1000000000 kopecks per GB")
	}
	if policy.Enabled && policy.PriceKopecksPerGB == 0 {
		return errors.New("a positive traffic price is required when pay-as-you-go is enabled")
	}
	return nil
}

func (a *API) registerAdminTrafficBillingRoutes(m *http.ServeMux) {
	m.Handle("GET /api/v1/admin/billing/traffic-policy", a.requireAdminPermission("billing.read", http.HandlerFunc(a.adminGetTrafficPaygPolicy)))
	m.Handle("PUT /api/v1/admin/billing/traffic-policy", a.requireAdminPermission("billing.write", http.HandlerFunc(a.adminUpdateTrafficPaygPolicy)))
}

func (a *API) adminTrafficBillingStore(w http.ResponseWriter) (AdminTrafficBillingStore, bool) {
	store, ok := a.store.(AdminTrafficBillingStore)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "traffic billing settings storage is unavailable")
		return nil, false
	}
	return store, true
}

func (a *API) adminGetTrafficPaygPolicy(w http.ResponseWriter, _ *http.Request) {
	store, ok := a.adminTrafficBillingStore(w)
	if !ok { return }
	policy, err := store.AdminTrafficPaygPolicy()
	if errors.Is(err, ErrTrafficPaygPolicyNotFound) {
		writeError(w, http.StatusServiceUnavailable, "traffic billing policy migration is not applied")
		return
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "could not load traffic billing policy")
		return
	}
	writeJSON(w, http.StatusOK, policy)
}

func (a *API) adminUpdateTrafficPaygPolicy(w http.ResponseWriter, r *http.Request) {
	store, ok := a.adminTrafficBillingStore(w)
	if !ok { return }
	var in struct {
		ExpectedVersion int64 `json:"expected_version"`
		Policy TrafficPaygPolicy `json:"policy"`
	}
	if decodeBody(w, r, &in) != nil || in.ExpectedVersion < 1 || validateTrafficPaygPolicy(in.Policy) != nil {
		writeError(w, http.StatusBadRequest, "invalid traffic billing policy or expected_version")
		return
	}
	actor, ok := adminIdentityFromRequest(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "administrator authentication required")
		return
	}
	err := store.UpdateAdminTrafficPaygPolicy(in.ExpectedVersion, in.Policy, actor, adminRequestID(r))
	if errors.Is(err, ErrTrafficPaygPolicyNotFound) {
		writeError(w, http.StatusServiceUnavailable, "traffic billing policy migration is not applied")
		return
	}
	if errors.Is(err, ErrTrafficPaygPolicyVersionConflict) {
		writeError(w, http.StatusConflict, "traffic billing policy changed; reload before saving")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save traffic billing policy")
		return
	}
	writeJSON(w, http.StatusOK, VersionedTrafficPaygPolicy{TrafficPaygPolicy: in.Policy, Version: in.ExpectedVersion + 1})
}

func (s *PostgresStore) AdminTrafficPaygPolicy() (VersionedTrafficPaygPolicy, error) {
	var raw []byte
	var result VersionedTrafficPaygPolicy
	err := s.db.QueryRow(`SELECT value,version FROM billing_settings WHERE key='traffic_payg_policy'`).Scan(&raw, &result.Version)
	if errors.Is(err, sql.ErrNoRows) { return result, ErrTrafficPaygPolicyNotFound }
	if err != nil { return result, fmt.Errorf("load traffic billing policy: %w", err) }
	if err := json.Unmarshal(raw, &result.TrafficPaygPolicy); err != nil {
		return result, fmt.Errorf("decode traffic billing policy: %w", err)
	}
	if err := validateTrafficPaygPolicy(result.TrafficPaygPolicy); err != nil {
		return result, fmt.Errorf("stored traffic billing policy is invalid: %w", err)
	}
	if result.Version < 1 { return result, errors.New("stored traffic billing policy version is invalid") }
	return result, nil
}

func (s *PostgresStore) UpdateAdminTrafficPaygPolicy(expectedVersion int64, policy TrafficPaygPolicy, actor AdminIdentity, requestID string) error {
	if expectedVersion < 1 { return ErrTrafficPaygPolicyVersionConflict }
	if err := validateTrafficPaygPolicy(policy); err != nil { return err }
	raw, err := json.Marshal(policy)
	if err != nil { return fmt.Errorf("encode traffic billing policy: %w", err) }
	tx, err := s.db.Begin()
	if err != nil { return fmt.Errorf("begin traffic billing policy update: %w", err) }
	defer tx.Rollback()
	result, err := tx.Exec(`UPDATE billing_settings SET value=$1::jsonb,version=version+1,updated_by=$2,updated_at=now()
		WHERE key='traffic_payg_policy' AND version=$3`, string(raw), actor.Email, expectedVersion)
	if err != nil { return fmt.Errorf("update traffic billing policy: %w", err) }
	affected, err := result.RowsAffected()
	if err != nil { return fmt.Errorf("check traffic billing policy update: %w", err) }
	if affected == 0 {
		var exists bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM billing_settings WHERE key='traffic_payg_policy')`).Scan(&exists); err != nil {
			return fmt.Errorf("check traffic billing policy existence: %w", err)
		}
		if !exists { return ErrTrafficPaygPolicyNotFound }
		return ErrTrafficPaygPolicyVersionConflict
	}
	if err := insertAdminAudit(tx, actor, requestID, "traffic_payg_policy.updated", "billing_settings", "traffic_payg_policy", map[string]any{
		"version": expectedVersion + 1,
		"enabled": policy.Enabled,
		"price_kopecks_per_gb": policy.PriceKopecksPerGB,
	}); err != nil { return err }
	if err := tx.Commit(); err != nil { return fmt.Errorf("commit traffic billing policy update: %w", err) }
	return nil
}

func trafficPaygPriceRubles(policy TrafficPaygPolicy) string {
	return strings.TrimSpace(fmt.Sprintf("%.2f", float64(policy.PriceKopecksPerGB)/100))
}
