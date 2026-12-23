package accountapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type catalogTestStore struct {
	*Store
	catalog PlanCatalog
	err error
}

func (s *catalogTestStore) PublicPlanCatalog() (PlanCatalog, error) {
	return s.catalog, s.err
}

func TestPublicPlanCatalogDoesNotRequireAuthentication(t *testing.T) {
	base, err := OpenStore(privateTempPath(t, "catalog-accounts.json"))
	if err != nil {
		t.Fatal(err)
	}
	store := &catalogTestStore{
		Store: base,
		catalog: PlanCatalog{
			Plans: []CatalogPlan{{
				ID: "personal", Name: "Personal", Category: "personal",
				BillingInterval: "month", MonthlyPriceKopecks: 14900,
				IncludedDevices: 5, MaxDevices: 100,
				ExtraDeviceMonthlyKopecks: 2000, MaxMembers: 1,
				Features: json.RawMessage(`{"locations":"all"}`), Version: 1,
			}},
			Trial: TrialPolicy{Enabled: true, DurationDays: 7, DeviceLimit: 1},
		},
	}
	handler := NewHTTPHandler(store)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/plans", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("catalog status=%d body=%s", rec.Code, rec.Body.String())
	}
	var got PlanCatalog
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Plans) != 1 || got.Plans[0].ID != "personal" {
		t.Fatalf("unexpected plans: %+v", got.Plans)
	}
	if got.Plans[0].MonthlyPriceKopecks != 14900 {
		t.Fatalf("price=%d kopecks", got.Plans[0].MonthlyPriceKopecks)
	}
	if got.Trial.DurationDays != 7 || got.Trial.DeviceLimit != 1 || got.Trial.AutoRenew {
		t.Fatalf("unexpected trial policy: %+v", got.Trial)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("expected security middleware cache policy")
	}
}

func TestPublicPlanCatalogUnavailableWhenStorageFails(t *testing.T) {
	base, err := OpenStore(privateTempPath(t, "catalog-error-accounts.json"))
	if err != nil {
		t.Fatal(err)
	}
	store := &catalogTestStore{Store: base, err: errors.New("database unavailable")}
	handler := NewHTTPHandler(store)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/plans", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("catalog error status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestPublicPlanCatalogRequiresCatalogCapableStore(t *testing.T) {
	handler, _ := testAPI(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/plans", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("catalog status=%d, want 501", rec.Code)
	}
}
