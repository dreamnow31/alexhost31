package accountapi

import (
	"fmt"
)

type AccountPlan struct {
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
	Version int `json:"version"`
}

type AccountPlanCatalog struct {
	Plans []AccountPlan `json:"plans"`
}

type AccountPlanCatalogStore interface {
	ListPublicAccountPlans() (AccountPlanCatalog, error)
}

// ListPublicAccountPlans uses only columns guaranteed by the core account schema.
// Optional catalog metadata receives stable defaults until the richer catalog
// migration is applied to this deployment.
func (s *PostgresStore) ListPublicAccountPlans() (AccountPlanCatalog, error) {
	rows, err := s.db.Query(`SELECT id, name, monthly_price_kopecks,
		included_devices, max_devices, extra_device_monthly_kopecks
		FROM plans WHERE is_active=TRUE ORDER BY id`)
	if err != nil {
		return AccountPlanCatalog{}, fmt.Errorf("query account plan catalog: %w", err)
	}
	defer rows.Close()

	result := AccountPlanCatalog{Plans: make([]AccountPlan, 0)}
	for rows.Next() {
		var plan AccountPlan
		if err := rows.Scan(&plan.ID, &plan.Name, &plan.MonthlyPriceKopecks,
			&plan.IncludedDevices, &plan.MaxDevices, &plan.ExtraDeviceMonthlyKopecks); err != nil {
			return AccountPlanCatalog{}, fmt.Errorf("read account plan: %w", err)
		}
		plan.Category = "personal"
		plan.BillingInterval = "month"
		plan.MaxMembers = 1
		plan.Version = 1
		result.Plans = append(result.Plans, plan)
	}
	if err := rows.Err(); err != nil {
		return AccountPlanCatalog{}, fmt.Errorf("iterate account plans: %w", err)
	}
	return result, nil
}

