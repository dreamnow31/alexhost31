package accountapi

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var countryCodePattern = regexp.MustCompile(`^[A-Z]{2}$`)

type AdminRegion struct {
	ID string `json:"id"`
	DisplayName string `json:"display_name"`
	CountryCode string `json:"country_code"`
	APIBaseURL string `json:"api_base_url"`
	Enabled bool `json:"enabled"`
	LoadPercent int `json:"load_percent"`
	ActiveClients int `json:"active_clients"`
	CapacityClients int `json:"capacity_clients"`
	AgentVersion string `json:"agent_version"`
	LastHeartbeatAt *time.Time `json:"last_heartbeat_at,omitempty"`
	Status string `json:"status"`
	Available bool `json:"available"`
}

type AdminRegionInput struct {
	ID string `json:"id"`
	DisplayName string `json:"display_name"`
	CountryCode string `json:"country_code"`
	APIBaseURL string `json:"api_base_url"`
	Enabled *bool `json:"enabled,omitempty"`
}

type RegionAdminStore interface {
	AdminRegions() ([]AdminRegion, error)
	CreateAdminRegion(AdminRegionInput) (AdminRegion, string, error)
	UpdateAdminRegion(string, AdminRegionInput) (AdminRegion, error)
	RotateAdminRegionToken(string) (string, error)
}

func validateAdminRegionInput(in AdminRegionInput, creating bool) (AdminRegionInput, error) {
	in.ID = strings.TrimSpace(in.ID)
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	in.CountryCode = strings.ToUpper(strings.TrimSpace(in.CountryCode))
	in.APIBaseURL = strings.TrimRight(strings.TrimSpace(in.APIBaseURL), "/")
	if creating && !regionIDPattern.MatchString(in.ID) { return in, errors.New("invalid region id") }
	if !creating && in.ID != "" { return in, errors.New("region id is immutable") }
	if in.DisplayName == "" || len(in.DisplayName) > 120 { return in, errors.New("display name must contain 1-120 characters") }
	if !countryCodePattern.MatchString(in.CountryCode) { return in, errors.New("country code must be a two-letter ISO code") }
	if len(in.APIBaseURL) > 512 { return in, errors.New("region API URL is too long") }
	u, err := url.ParseRequestURI(in.APIBaseURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return in, errors.New("region API URL must be an HTTPS URL without credentials, query, or fragment")
	}
	if creating && in.Enabled == nil { enabled := true; in.Enabled = &enabled }
	return in, nil
}

func (a *API) registerAdminRegionRoutes(m *http.ServeMux) {
	a.registerAdminRegionUIRoutes(m)
	m.Handle("GET /api/v1/admin/regions", a.requireAdminPermission("regions.read", http.HandlerFunc(a.adminListRegions)))
	m.Handle("POST /api/v1/admin/regions", a.requireAdminPermission("regions.write", http.HandlerFunc(a.adminCreateRegion)))
	m.Handle("PATCH /api/v1/admin/regions/{regionID}", a.requireAdminPermission("regions.write", http.HandlerFunc(a.adminUpdateRegion)))
	m.Handle("POST /api/v1/admin/regions/{regionID}/rotate-token", a.requireAdminPermission("regions.write", http.HandlerFunc(a.adminRotateRegionToken)))
}

func (a *API) regionAdminStore(w http.ResponseWriter) (RegionAdminStore, bool) {
	store, ok := a.store.(RegionAdminStore)
	if !ok { writeError(w, http.StatusServiceUnavailable, "region administration requires PostgreSQL storage"); return nil, false }
	return store, true
}

func (a *API) adminListRegions(w http.ResponseWriter, _ *http.Request) {
	store, ok := a.regionAdminStore(w); if !ok { return }
	regions, err := store.AdminRegions()
	if err != nil { writeError(w, http.StatusInternalServerError, "could not load region settings"); return }
	writeJSON(w, http.StatusOK, map[string]any{"regions": regions})
}

func (a *API) adminCreateRegion(w http.ResponseWriter, r *http.Request) {
	store, ok := a.regionAdminStore(w); if !ok { return }
	var in AdminRegionInput
	if decodeBody(w, r, &in) != nil { writeError(w, http.StatusBadRequest, "invalid region settings"); return }
	in, err := validateAdminRegionInput(in, true)
	if err != nil { writeError(w, http.StatusBadRequest, err.Error()); return }
	region, token, err := store.CreateAdminRegion(in)
	if err != nil { writeError(w, http.StatusConflict, "could not create region; check that its id is unique"); return }
	writeJSON(w, http.StatusCreated, map[string]any{"region": region, "agent_token": token, "token_notice": "The agent token is shown once. Store it in the region secret manager."})
}

func (a *API) adminUpdateRegion(w http.ResponseWriter, r *http.Request) {
	store, ok := a.regionAdminStore(w); if !ok { return }
	var in AdminRegionInput
	if decodeBody(w, r, &in) != nil { writeError(w, http.StatusBadRequest, "invalid region settings"); return }
	in, err := validateAdminRegionInput(in, false)
	if err != nil { writeError(w, http.StatusBadRequest, err.Error()); return }
	region, err := store.UpdateAdminRegion(r.PathValue("regionID"), in)
	if errors.Is(err, ErrRegionNotFound) { writeError(w, http.StatusNotFound, "region not found"); return }
	if err != nil { writeError(w, http.StatusInternalServerError, "could not update region settings"); return }
	writeJSON(w, http.StatusOK, map[string]any{"region": region})
}

func (a *API) adminRotateRegionToken(w http.ResponseWriter, r *http.Request) {
	store, ok := a.regionAdminStore(w); if !ok { return }
	token, err := store.RotateAdminRegionToken(r.PathValue("regionID"))
	if errors.Is(err, ErrRegionNotFound) { writeError(w, http.StatusNotFound, "region not found"); return }
	if err != nil { writeError(w, http.StatusInternalServerError, "could not rotate region agent token"); return }
	writeJSON(w, http.StatusOK, map[string]string{"agent_token": token, "token_notice": "The previous token is now invalid. Store this token in the region secret manager."})
}

func (s *PostgresStore) AdminRegions() ([]AdminRegion, error) {
	rows, err := s.db.Query(`SELECT id,display_name,country_code,api_base_url,is_enabled,load_percent,active_clients,capacity_clients,agent_version,last_heartbeat_at FROM regions ORDER BY display_name,id`)
	if err != nil { return nil, fmt.Errorf("list admin regions: %w", err) }
	defer rows.Close()
	result := make([]AdminRegion, 0)
	now := time.Now().UTC()
	for rows.Next() {
		var item AdminRegion
		var last sql.NullTime
		if err := rows.Scan(&item.ID,&item.DisplayName,&item.CountryCode,&item.APIBaseURL,&item.Enabled,&item.LoadPercent,&item.ActiveClients,&item.CapacityClients,&item.AgentVersion,&last); err != nil { return nil, fmt.Errorf("scan admin region: %w", err) }
		item.Status, _ = regionHealth(last,item.Enabled,now)
		item.Available = item.Status == "online" && (item.CapacityClients == 0 || item.ActiveClients < item.CapacityClients)
		if last.Valid { t := last.Time; item.LastHeartbeatAt = &t }
		result = append(result,item)
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("iterate admin regions: %w", err) }
	return result,nil
}

func (s *PostgresStore) CreateAdminRegion(in AdminRegionInput) (AdminRegion,string,error) {
	var raw [32]byte
	if _,err := rand.Read(raw[:]); err != nil { return AdminRegion{},"",fmt.Errorf("generate region agent token: %w",err) }
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	hash := sha256.Sum256([]byte(token))
	_,err := s.db.Exec(`INSERT INTO regions(id,display_name,country_code,api_base_url,is_enabled,agent_token_hash) VALUES($1,$2,$3,$4,$5,$6)`,in.ID,in.DisplayName,in.CountryCode,in.APIBaseURL,*in.Enabled,hash[:])
	if err != nil { return AdminRegion{},"",fmt.Errorf("create admin region: %w",err) }
	region := AdminRegion{ID:in.ID,DisplayName:in.DisplayName,CountryCode:in.CountryCode,APIBaseURL:in.APIBaseURL,Enabled:*in.Enabled,Status:"offline"}
	return region,token,nil
}

func (s *PostgresStore) UpdateAdminRegion(id string,in AdminRegionInput) (AdminRegion,error) {
	if !regionIDPattern.MatchString(id) { return AdminRegion{},ErrRegionNotFound }
	result,err := s.db.Exec(`UPDATE regions SET display_name=$1,country_code=$2,api_base_url=$3,is_enabled=COALESCE($4,is_enabled),updated_at=now() WHERE id=$5`,in.DisplayName,in.CountryCode,in.APIBaseURL,in.Enabled,id)
	if err != nil { return AdminRegion{},fmt.Errorf("update admin region: %w",err) }
	n,err := result.RowsAffected(); if err != nil { return AdminRegion{},err }; if n != 1 { return AdminRegion{},ErrRegionNotFound }
	regions,err := s.AdminRegions(); if err != nil { return AdminRegion{},err }
	for _,region := range regions { if region.ID == id { return region,nil } }
	return AdminRegion{},ErrRegionNotFound
}

func (s *PostgresStore) RotateAdminRegionToken(id string) (string,error) {
	if !regionIDPattern.MatchString(id) { return "",ErrRegionNotFound }
	var raw [32]byte
	if _,err := rand.Read(raw[:]); err != nil { return "",fmt.Errorf("generate region agent token: %w",err) }
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	hash := sha256.Sum256([]byte(token))
	result,err := s.db.Exec(`UPDATE regions SET agent_token_hash=$1,updated_at=now() WHERE id=$2`,hash[:],id)
	if err != nil { return "",fmt.Errorf("rotate region agent token: %w",err) }
	n,err := result.RowsAffected(); if err != nil { return "",err }; if n != 1 { return "",ErrRegionNotFound }
	return token,nil
}
