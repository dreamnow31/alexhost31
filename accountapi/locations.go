package accountapi

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

type Location struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	CountryCode  string `json:"country_code"`
	City         string `json:"city"`
	Status       string `json:"status"`
	LoadPercent  *int   `json:"load_percent"`
	Maintenance  bool   `json:"maintenance"`
}

type AccountLocations struct {
	Locations   []Location `json:"locations"`
	GeneratedAt time.Time  `json:"generated_at"`
}

var ErrInvalidAccountSession = errors.New("invalid or expired account session")

type LocationStore interface {
	ListLocations(token string) (AccountLocations, error)
}

func (s *PostgresStore) ListLocations(token string) (AccountLocations, error) {
	hash := sha256.Sum256([]byte(token))
	var accountID string
	err := s.db.QueryRow(`SELECT a.id::text
		FROM account_sessions x
		JOIN accounts a ON a.id = x.account_id
		WHERE x.token_hash = $1 AND x.revoked_at IS NULL
		  AND x.expires_at > now() AND a.is_active = TRUE`, hash[:]).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return AccountLocations{}, ErrInvalidAccountSession
	}
	if err != nil {
		return AccountLocations{}, fmt.Errorf("validate location-list session: %w", err)
	}

	rows, err := s.db.Query(`SELECT r.id, r.display_name, r.country_code, r.city,
		CASE WHEN r.maintenance THEN 'maintenance' ELSE r.status END,
		r.load_percent, r.maintenance
		FROM regions r
		JOIN account_region_entitlements e ON e.region_id = r.id
		WHERE e.account_id = $1::uuid AND e.is_enabled = TRUE
		  AND r.is_enabled = TRUE
		  AND EXISTS (
			SELECT 1 FROM subscriptions sub
			WHERE sub.account_id = $1::uuid
			  AND sub.status IN ('trial', 'active')
			  AND sub.starts_at <= now()
			  AND (sub.ends_at IS NULL OR sub.ends_at > now())
		  )
		ORDER BY r.display_name, r.id`, accountID)
	if err != nil {
		return AccountLocations{}, fmt.Errorf("query account locations: %w", err)
	}
	defer rows.Close()

	result := AccountLocations{
		Locations:   make([]Location, 0),
		GeneratedAt: time.Now().UTC(),
	}
	for rows.Next() {
		var item Location
		var load sql.NullInt64
		if err := rows.Scan(
			&item.ID, &item.Name, &item.CountryCode, &item.City,
			&item.Status, &load, &item.Maintenance,
		); err != nil {
			return AccountLocations{}, fmt.Errorf("read account location: %w", err)
		}
		if load.Valid {
			value := int(load.Int64)
			item.LoadPercent = &value
		}
		result.Locations = append(result.Locations, item)
	}
	if err := rows.Err(); err != nil {
		return AccountLocations{}, fmt.Errorf("iterate account locations: %w", err)
	}
	return result, nil
}

func (s *PostgresStore) ListAdminRegions(token string) (AccountLocations, error) {
	if _, err := s.requireAdmin(token); err != nil {
		return AccountLocations{}, err
	}
	rows, err := s.db.Query(`SELECT r.id, r.display_name, r.country_code, r.city,
		CASE WHEN r.maintenance THEN 'maintenance' ELSE r.status END,
		r.load_percent, r.maintenance
		FROM regions r
		WHERE r.is_enabled = TRUE AND r.maintenance = FALSE
		ORDER BY r.display_name, r.id`)
	if err != nil {
		return AccountLocations{}, fmt.Errorf("query administrator regions: %w", err)
	}
	defer rows.Close()

	result := AccountLocations{
		Locations: make([]Location, 0),
		GeneratedAt: time.Now().UTC(),
	}
	for rows.Next() {
		var item Location
		var load sql.NullInt64
		if err := rows.Scan(
			&item.ID, &item.Name, &item.CountryCode, &item.City,
			&item.Status, &load, &item.Maintenance,
		); err != nil {
			return AccountLocations{}, fmt.Errorf("read administrator region: %w", err)
		}
		if load.Valid {
			value := int(load.Int64)
			item.LoadPercent = &value
		}
		result.Locations = append(result.Locations, item)
	}
	if err := rows.Err(); err != nil {
		return AccountLocations{}, fmt.Errorf("iterate administrator regions: %w", err)
	}
	return result, nil
}
