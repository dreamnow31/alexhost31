package accountapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type RegionalTrafficBindings struct {
	RemoteAccountRefs []string `json:"remote_account_refs"`
}

// ListRegionalTrafficBindings authenticates the region and returns only
// server-owned account references for which this region retains a binding.
// It intentionally includes retired bindings so a region can flush its
// already-associated historical traffic sessions after a move.
func (s *PostgresStore) ListRegionalTrafficBindings(ctx context.Context, regionID, token string) (RegionalTrafficBindings, error) {
	if s == nil || s.db == nil || !regionIDPattern.MatchString(regionID) {
		return RegionalTrafficBindings{}, ErrRegionNotFound
	}
	token = strings.TrimSpace(token)
	if len(token) < 32 || len(token) > 256 {
		return RegionalTrafficBindings{}, ErrRegionalTrafficInvalid
	}
	tokenHash := sha256.Sum256([]byte(token))
	var expected []byte
	err := s.db.QueryRowContext(ctx, `SELECT agent_token_hash FROM regions WHERE id=$1`, regionID).Scan(&expected)
	if errors.Is(err, sql.ErrNoRows) {
		return RegionalTrafficBindings{}, ErrRegionNotFound
	}
	if err != nil {
		return RegionalTrafficBindings{}, fmt.Errorf("load region traffic binding credentials: %w", err)
	}
	if len(expected) != sha256.Size || !equalHash(expected, tokenHash[:]) {
		return RegionalTrafficBindings{}, ErrRegionalTrafficUnauthorized
	}
	rows, err := s.db.QueryContext(ctx, `SELECT remote_account_ref FROM vpn_account_bindings
		WHERE region_id=$1 AND status IN ('active','disabled','error')
		UNION
		SELECT remote_account_ref FROM regional_traffic_sessions WHERE region_id=$1
		ORDER BY remote_account_ref`, regionID)
	if err != nil {
		return RegionalTrafficBindings{}, fmt.Errorf("list regional traffic account bindings: %w", err)
	}
	defer rows.Close()
	result := RegionalTrafficBindings{RemoteAccountRefs: make([]string, 0)}
	for rows.Next() {
		var ref string
		if err := rows.Scan(&ref); err != nil {
			return RegionalTrafficBindings{}, fmt.Errorf("read regional traffic account binding: %w", err)
		}
		result.RemoteAccountRefs = append(result.RemoteAccountRefs, ref)
	}
	if err := rows.Err(); err != nil {
		return RegionalTrafficBindings{}, fmt.Errorf("iterate regional traffic account bindings: %w", err)
	}
	return result, nil
}
