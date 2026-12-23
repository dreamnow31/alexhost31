package accountapi

import (
	"context"
	"errors"
	"os"
	"strings"
)

// EnvironmentRegionAgentTokenSource reads one distinct token per region from
// ALEXHOST31_REGION_AGENT_TOKEN_<REGION_ID>. Region IDs are normalized to
// uppercase underscore-separated suffixes; values are never logged.
type EnvironmentRegionAgentTokenSource struct {
	LookupEnv func(string) (string, bool)
	Prefix    string
}

func (s EnvironmentRegionAgentTokenSource) RegionAgentToken(_ context.Context, regionID string) (string, error) {
	if !regionIDPattern.MatchString(regionID) { return "", errors.New("invalid region id") }
	lookup := s.LookupEnv
	if lookup == nil { lookup = os.LookupEnv }
	prefix := s.Prefix
	if prefix == "" { prefix = "ALEXHOST31_REGION_AGENT_TOKEN_" }
	suffix := strings.ToUpper(strings.ReplaceAll(regionID, "-", "_"))
	value, ok := lookup(prefix + suffix)
	if !ok || len(strings.TrimSpace(value)) < 32 || len(strings.TrimSpace(value)) > 256 {
		return "", errors.New("regional agent token is missing or invalid")
	}
	return strings.TrimSpace(value), nil
}
