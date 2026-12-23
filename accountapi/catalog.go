package accountapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

type CatalogPlan struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Category string `json:"category"`
	BillingInterval string `json:"billing_interval"`
	MonthlyPriceKopecks int64 `json:"monthly_price_kopecks"`
	PriceOnRequest bool `json:"price_on_request"`
	IncludedDevices int `json:"included_devices"`
	MaxDevices int `json:"max_devices"`
	ExtraDeviceMonthlyKopecks int64 `json:"extra_device_monthly_kopecks"`
	MaxMembers int `json:"max_members"`
	Features json.RawMessage `json:"features"`
	Version int `json:"version"`
}

type TrialPolicy struct {
	Enabled bool `json:"enabled"`
	PlanID string `json:"plan_id"`
	DurationDays int `json:"duration_days"`
	DeviceLimit int `json:"device_limit"`
	AutoRenew bool `json:"auto_renew"`
}

type PlanCatalog struct {
	Plans []CatalogPlan `json:"plans"`
	Trial TrialPolicy `json:"trial"`
}

type CatalogReader interface {
	PublicPlanCatalog() (PlanCatalog, error)
}

func (s *PostgresStore) PublicPlanCatalog() (PlanCatalog, error) {
	catalog := PlanCatalog{
		Plans: make([]CatalogPlan, 0),
		Trial: TrialPolicy{Enabled: false, DurationDays: 7, DeviceLimit: 1, AutoRenew: false},
	}
	rows, err := s.db.Query(`SELECT id, name, category, billing_interval, monthly_price_kopecks,
		price_on_request, included_devices, max_devices, extra_device_monthly_kopecks,
		max_members, features, version
		FROM plans
		WHERE is_public = TRUE AND is_active = TRUE AND archived_at IS NULL
		ORDER BY sort_order ASC, category ASC, id ASC`)
	if err != nil {
		return PlanCatalog{}, fmt.Errorf("query public plan catalog: %w", err)
	}
	for rows.Next() {
		var plan CatalogPlan
		var features []byte
		if err := rows.Scan(&plan.ID, &plan.Name, &plan.Category, &plan.BillingInterval,
			&plan.MonthlyPriceKopecks, &plan.PriceOnRequest, &plan.IncludedDevices,
			&plan.MaxDevices, &plan.ExtraDeviceMonthlyKopecks, &plan.MaxMembers,
			&features, &plan.Version); err != nil {
			_ = rows.Close()
			return PlanCatalog{}, fmt.Errorf("read public plan: %w", err)
		}
		if !json.Valid(features) || len(features) == 0 {
			_ = rows.Close()
			return PlanCatalog{}, errors.New("public plan contains invalid features JSON")
		}
		plan.Features = append(json.RawMessage(nil), features...)
		catalog.Plans = append(catalog.Plans, plan)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return PlanCatalog{}, fmt.Errorf("iterate public plans: %w", err)
	}
	if err := rows.Close(); err != nil {
		return PlanCatalog{}, fmt.Errorf("close public plans: %w", err)
	}

	var policyJSON []byte
	err = s.db.QueryRow(`SELECT value FROM billing_settings WHERE key = 'trial_policy'`).Scan(&policyJSON)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return PlanCatalog{}, fmt.Errorf("load trial policy: %w", err)
	}
	if err == nil {
		var policy TrialPolicy
		if err := json.Unmarshal(policyJSON, &policy); err != nil {
			return PlanCatalog{}, fmt.Errorf("decode trial policy: %w", err)
		}
		if policy.DurationDays < 1 || policy.DurationDays > 90 || policy.DeviceLimit < 1 || policy.DeviceLimit > maximumDeviceCount {
			return PlanCatalog{}, errors.New("stored trial policy is outside supported limits")
		}
		catalog.Trial = policy
	}
	return catalog, nil
}
