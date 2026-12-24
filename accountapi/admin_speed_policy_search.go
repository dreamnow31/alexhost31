package accountapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
)

type AdminSpeedPolicyAccount struct {
	ID string `json:"id"`
	Username string `json:"username"`
	SubscriptionStatus string `json:"subscription_status"`
	PlanName string `json:"plan_name,omitempty"`
	ActiveDevices int `json:"active_devices"`
	RegionName string `json:"region_name,omitempty"`
	RegionAvailable bool `json:"region_available"`
}

type AdminSpeedPolicyDevice struct {
	ID string `json:"id"`
	DisplayName string `json:"display_name"`
	Platform string `json:"platform"`
	LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
	BillingPeriodEndsAt *time.Time `json:"billing_period_ends_at,omitempty"`
}

type AdminSpeedPolicyDirectory interface {
	SearchAdminSpeedPolicyAccounts(context.Context, string, int) ([]AdminSpeedPolicyAccount, error)
	ListAdminSpeedPolicyDevices(context.Context, string) ([]AdminSpeedPolicyDevice, error)
}

func (s *PostgresStore) SearchAdminSpeedPolicyAccounts(ctx context.Context, query string, limit int) ([]AdminSpeedPolicyAccount, error) {
	if s == nil || s.db == nil { return nil, errors.New("PostgreSQL store is not configured") }
	query = strings.ToLower(strings.TrimSpace(query))
	if len(query) < 2 || len(query) > 80 { return nil, errors.New("search query must contain 2-80 characters") }
	if limit < 1 || limit > 50 { limit = 20 }
	rows, err := s.db.QueryContext(ctx, `
		SELECT a.id::text,a.username,
			COALESCE(sub.status,'none'),COALESCE(p.name,''),
			COALESCE(dev.active_count,0)::int,COALESCE(reg.display_name,''),COALESCE(reg.is_available,FALSE)
		FROM accounts a
		LEFT JOIN LATERAL (
			SELECT s.status,s.plan_id FROM subscriptions s
			WHERE s.account_id=a.id AND s.status IN ('trial','active')
				AND (s.ends_at IS NULL OR s.ends_at>now())
			ORDER BY s.starts_at DESC LIMIT 1
		) sub ON TRUE
		LEFT JOIN plans p ON p.id=sub.plan_id
		LEFT JOIN LATERAL (
			SELECT COUNT(*)::int AS active_count FROM account_devices d
			WHERE d.account_id=a.id AND d.revoked_at IS NULL
				AND d.billing_status='active'
				AND (d.billing_period_ends_at IS NULL OR d.billing_period_ends_at>now())
				AND EXISTS (SELECT 1 FROM subscriptions s WHERE s.account_id=a.id
					AND s.status IN ('trial','active') AND (s.ends_at IS NULL OR s.ends_at>now()))
		) dev ON TRUE
		LEFT JOIN LATERAL (
			SELECT CASE WHEN COUNT(*)=1 THEN MAX(r.display_name)
				WHEN COUNT(*)>1 THEN 'Несколько активных привязок'
				ELSE '' END AS display_name,
				(COUNT(*)=1 AND BOOL_AND(r.is_enabled AND COALESCE(r.last_heartbeat_at>=now()-interval '2 minutes',FALSE))) AS is_available
			FROM vpn_account_bindings b
			JOIN regions r ON r.id=b.region_id
			WHERE b.account_id=a.id AND b.status='active'
		) reg ON TRUE
		WHERE a.is_active=TRUE
			AND (lower(a.id::text)=$1 OR position($1 in lower(a.username))>0)
		ORDER BY CASE WHEN a.id::text=$1 THEN 0 WHEN lower(a.username)=lower($1) THEN 1 ELSE 2 END,
			a.username_normalized
		LIMIT $2`, query, limit)
	if err != nil { return nil, err }
	defer rows.Close()
	result := make([]AdminSpeedPolicyAccount, 0)
	for rows.Next() {
		var item AdminSpeedPolicyAccount
		if err := rows.Scan(&item.ID,&item.Username,&item.SubscriptionStatus,&item.PlanName,&item.ActiveDevices,&item.RegionName,&item.RegionAvailable); err != nil { return nil, err }
		result = append(result,item)
	}
	if err := rows.Err(); err != nil { return nil, err }
	return result,nil
}

func (s *PostgresStore) ListAdminSpeedPolicyDevices(ctx context.Context, accountID string) ([]AdminSpeedPolicyDevice,error) {
	if s == nil || s.db == nil { return nil, errors.New("PostgreSQL store is not configured") }
	if !clientConfigUUIDPattern.MatchString(strings.ToLower(accountID)) { return nil, ErrAccountSpeedPolicyAccountInvalid }
	var active bool
	err := s.db.QueryRowContext(ctx,`SELECT is_active FROM accounts WHERE id=$1::uuid`,accountID).Scan(&active)
	if errors.Is(err,sql.ErrNoRows) || !active { return nil,ErrAccountSpeedPolicyAccountInvalid }
	if err != nil { return nil,err }
	rows,err := s.db.QueryContext(ctx,`
		SELECT id::text,display_name,platform,last_seen_at,billing_period_ends_at
		FROM account_devices
		WHERE account_id=$1::uuid AND revoked_at IS NULL AND billing_status='active'
			AND (billing_period_ends_at IS NULL OR billing_period_ends_at>now())
			AND EXISTS (SELECT 1 FROM subscriptions s WHERE s.account_id=account_devices.account_id
				AND s.status IN ('trial','active') AND (s.ends_at IS NULL OR s.ends_at>now()))
		ORDER BY last_seen_at DESC NULLS LAST,created_at DESC`,accountID)
	if err != nil { return nil,err }
	defer rows.Close()
	result:=make([]AdminSpeedPolicyDevice,0)
	for rows.Next() {
		var item AdminSpeedPolicyDevice
		var lastSeen,periodEnd sql.NullTime
		if err:=rows.Scan(&item.ID,&item.DisplayName,&item.Platform,&lastSeen,&periodEnd);err!=nil{return nil,err}
		if lastSeen.Valid { v:=lastSeen.Time;item.LastSeenAt=&v }
		if periodEnd.Valid { v:=periodEnd.Time;item.BillingPeriodEndsAt=&v }
		result=append(result,item)
	}
	if err:=rows.Err();err!=nil{return nil,err}
	return result,nil
}

func (a *API) adminSearchSpeedPolicyAccounts(w http.ResponseWriter,r *http.Request) {
	if !a.rateCheck(w,r,a.adminLimiter,"admin-account-directory") { return }
	query:=strings.TrimSpace(r.URL.Query().Get("q"))
	if len(query)<2 || len(query)>80 { if !a.rateFail(w,r,a.adminLimiter,"admin-account-directory"){return};writeError(w,http.StatusBadRequest,"q must contain 2-80 characters");return }
	store,ok:=a.store.(AdminSpeedPolicyDirectory)
	if !ok { writeError(w,http.StatusServiceUnavailable,"account search requires PostgreSQL storage");return }
	items,err:=store.SearchAdminSpeedPolicyAccounts(r.Context(),query,20)
	if err!=nil { writeError(w,http.StatusInternalServerError,"could not search accounts");return }
	if !a.rateSuccess(w,r,a.adminLimiter,"admin-account-directory") { return }
	writeJSON(w,http.StatusOK,map[string]any{"accounts":items})
}

func (a *API) adminListSpeedPolicyDevices(w http.ResponseWriter,r *http.Request) {
	if !a.rateCheck(w,r,a.adminLimiter,"admin-account-directory") { return }
	accountID:=strings.ToLower(strings.TrimSpace(r.PathValue("accountID")))
	if !clientConfigUUIDPattern.MatchString(accountID) { if !a.rateFail(w,r,a.adminLimiter,"admin-account-directory"){return};writeError(w,http.StatusBadRequest,"invalid account ID");return }
	store,ok:=a.store.(AdminSpeedPolicyDirectory)
	if !ok { writeError(w,http.StatusServiceUnavailable,"device directory requires PostgreSQL storage");return }
	items,err:=store.ListAdminSpeedPolicyDevices(r.Context(),accountID)
	if errors.Is(err,ErrAccountSpeedPolicyAccountInvalid) { writeError(w,http.StatusNotFound,"account not found or inactive");return }
	if err!=nil { writeError(w,http.StatusInternalServerError,"could not load active devices");return }
	if !a.rateSuccess(w,r,a.adminLimiter,"admin-account-directory") { return }
	writeJSON(w,http.StatusOK,map[string]any{"devices":items})
}
