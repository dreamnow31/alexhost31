package accountapi

import "errors"

// RegionalAccountHTTPAgentResolver adapts the shared HTTP client to the
// coordinator's region-agent resolver contract. Region-specific endpoints and
// tokens are resolved on every remote call by the client's configured resolver.
type RegionalAccountHTTPAgentResolver struct {
	Client *RegionalAccountAgentHTTPClient
}

func (r RegionalAccountHTTPAgentResolver) RegionalAccountAgentForRegion(regionID string) (RegionalAccountAgent, error) {
	if r.Client == nil || r.Client.Resolver == nil {
		return nil, errors.New("regional account agent client is not configured")
	}
	if !regionIDPattern.MatchString(regionID) {
		return nil, errors.New("invalid region id")
	}
	return r.Client, nil
}
