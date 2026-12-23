package accountapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// RegionAgentTokenSource supplies per-region secrets from an external secret
// manager or process environment. Plaintext tokens are never read from SQL.
type RegionAgentTokenSource interface {
	RegionAgentToken(context.Context, string) (string, error)
}

type PostgresRegionalAgentResolver struct {
	store  *PostgresStore
	tokens RegionAgentTokenSource
}

func NewPostgresRegionalAgentResolver(store *PostgresStore, tokens RegionAgentTokenSource) (*PostgresRegionalAgentResolver, error) {
	if store == nil || store.db == nil { return nil, errors.New("PostgreSQL region store is required") }
	if tokens == nil { return nil, errors.New("regional agent token source is required") }
	return &PostgresRegionalAgentResolver{store: store, tokens: tokens}, nil
}

func (r *PostgresRegionalAgentResolver) ResolveRegionalAgent(ctx context.Context, regionID string) (RegionalAgentTarget, error) {
	if r == nil || r.store == nil || r.tokens == nil { return RegionalAgentTarget{}, errors.New("regional agent resolver is not configured") }
	if !regionIDPattern.MatchString(regionID) { return RegionalAgentTarget{}, errors.New("invalid region id") }
	var baseURL string
	err := r.store.db.QueryRowContext(ctx, `SELECT api_base_url FROM regions WHERE id=$1 AND is_enabled=TRUE`, regionID).Scan(&baseURL)
	if errors.Is(err, sql.ErrNoRows) { return RegionalAgentTarget{}, ErrRegionNotFound }
	if err != nil { return RegionalAgentTarget{}, fmt.Errorf("resolve regional agent endpoint: %w", err) }
	token, err := r.tokens.RegionAgentToken(ctx, regionID)
	if err != nil { return RegionalAgentTarget{}, errors.New("regional agent secret is unavailable") }
	target := RegionalAgentTarget{BaseURL: strings.TrimSpace(baseURL), BearerToken: strings.TrimSpace(token)}
	if _, err := validateRegionalAgentTarget(target); err != nil { return RegionalAgentTarget{}, err }
	return target, nil
}
