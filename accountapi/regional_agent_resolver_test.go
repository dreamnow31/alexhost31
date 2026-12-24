package accountapi

import (
	"context"
	"strings"
	"testing"
)

func TestEnvironmentRegionAgentTokenSourceUsesRegionScopedSecret(t *testing.T) {
	lookups := map[string]string{
		"TEST_REGION_TOKEN_DE_FRANKFURT": strings.Repeat("a", 32),
		"TEST_REGION_TOKEN_US_EAST":      strings.Repeat("b", 48),
	}
	source := EnvironmentRegionAgentTokenSource{
		Prefix: "TEST_REGION_TOKEN_",
		LookupEnv: func(key string) (string, bool) { value, ok := lookups[key]; return value, ok },
	}
	got, err := source.RegionAgentToken(context.Background(), "de-frankfurt")
	if err != nil || got != strings.Repeat("a", 32) { t.Fatalf("token lookup failed: len=%d err=%v", len(got), err) }
	got, err = source.RegionAgentToken(context.Background(), "us-east")
	if err != nil || got != strings.Repeat("b", 48) { t.Fatalf("second region token lookup failed: len=%d err=%v", len(got), err) }
	if _, err := source.RegionAgentToken(context.Background(), "de-berlin"); err == nil { t.Fatal("missing region token was accepted") }
	if _, err := source.RegionAgentToken(context.Background(), "bad region"); err == nil { t.Fatal("invalid region id was accepted") }
}

func TestEnvironmentRegionAgentTokenSourceRejectsWeakSecret(t *testing.T) {
	source := EnvironmentRegionAgentTokenSource{
		Prefix: "TEST_",
		LookupEnv: func(string) (string, bool) { return "too-short", true },
	}
	if _, err := source.RegionAgentToken(context.Background(), "de-frankfurt"); err == nil { t.Fatal("weak region token was accepted") }
}

func TestPostgresRegionalAgentResolverRequiresDependencies(t *testing.T) {
	if _, err := NewPostgresRegionalAgentResolver(nil, EnvironmentRegionAgentTokenSource{}); err == nil { t.Fatal("nil store was accepted") }
}
