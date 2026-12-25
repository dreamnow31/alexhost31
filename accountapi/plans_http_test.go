package accountapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type accountPlanCatalogTestStore struct {
	AccountStore
	catalog AccountPlanCatalog
	err error
	calls int
}

func (s *accountPlanCatalogTestStore) ListPublicAccountPlans() (AccountPlanCatalog, error) {
	s.calls++
	return s.catalog, s.err
}

func TestAccountPlansReturnsPublicCatalogWithoutAuthentication(t *testing.T) {
	_, base := testAPI(t)
	store := &accountPlanCatalogTestStore{
		AccountStore: base,
		catalog: AccountPlanCatalog{Plans: []AccountPlan{{
			ID: "standard",
			Name: "Стандарт",
			Category: "personal",
			BillingInterval: "month",
			MonthlyPriceKopecks: 9900,
			IncludedDevices: 5,
			MaxDevices: 50,
			ExtraDeviceMonthlyKopecks: 2000,
			MaxMembers: 1,
			Version: 1,
		}}},
	}
	rec := httptest.NewRecorder()
	NewHTTPHandler(store).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/account/plans", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s, want 200", rec.Code, rec.Body.String())
	}
	if store.calls != 1 {
		t.Fatalf("catalog calls=%d, want 1", store.calls)
	}
	var got AccountPlanCatalog
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Plans) != 1 || got.Plans[0].ID != "standard" ||
		got.Plans[0].MonthlyPriceKopecks != 9900 || got.Plans[0].IncludedDevices != 5 {
		t.Fatalf("unexpected plan catalog: %+v", got)
	}
}

func TestAccountPlansMapsStorageFailure(t *testing.T) {
	_, base := testAPI(t)
	store := &accountPlanCatalogTestStore{AccountStore: base, err: errors.New("database unavailable")}
	rec := httptest.NewRecorder()
	NewHTTPHandler(store).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/account/plans", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d body=%s, want 500", rec.Code, rec.Body.String())
	}
}
