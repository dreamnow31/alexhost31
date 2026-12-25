package accountapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type billingHistoryTestStore struct {
	AccountStore
	result AccountBillingHistory
	err error
	token string
	calls int
}

func (s *billingHistoryTestStore) ListAccountBillingHistory(token string) (AccountBillingHistory, error) {
	s.calls++
	s.token = token
	return s.result, s.err
}

func TestAccountBillingHistoryRequiresBearerToken(t *testing.T) {
	_, base := testAPI(t)
	store := &billingHistoryTestStore{AccountStore: base}
	handler := NewHTTPHandler(store)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/account/billing-history", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s, want 401", rec.Code, rec.Body.String())
	}
	if store.calls != 0 {
		t.Fatalf("billing history store called without a token")
	}
}

func TestAccountBillingHistoryReturnsItemsInClientContract(t *testing.T) {
	_, base := testAPI(t)
	item := BillingHistoryItem{
		ID: "11111111-1111-4111-8111-111111111111",
		Kind: "top_up",
		Status: "completed",
		AmountKopecks: 25000,
		Currency: "RUB",
		Description: "YooMoney top-up",
		CreatedAt: "2026-12-25T10:00:00Z",
	}
	store := &billingHistoryTestStore{
		AccountStore: base,
		result: AccountBillingHistory{Items: []BillingHistoryItem{item}},
	}
	handler := NewHTTPHandler(store)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/account/billing-history", nil)
	req.Header.Set("Authorization", "Bearer billing-history-token")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s, want 200", rec.Code, rec.Body.String())
	}
	if store.token != "billing-history-token" || store.calls != 1 {
		t.Fatalf("store token=%q calls=%d", store.token, store.calls)
	}
	var payload AccountBillingHistory
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Items) != 1 || payload.Items[0].ID != item.ID ||
		payload.Items[0].Kind != item.Kind || payload.Items[0].AmountKopecks != item.AmountKopecks {
		t.Fatalf("unexpected billing history response: %+v", payload)
	}
}

func TestAccountBillingHistoryMapsSessionAndStorageErrors(t *testing.T) {
	_, base := testAPI(t)
	for _, tc := range []struct {
		name string
		err error
		want int
	}{
		{name: "expired session", err: ErrBillingHistorySessionInvalid, want: http.StatusUnauthorized},
		{name: "database failure", err: errors.New("database unavailable"), want: http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &billingHistoryTestStore{AccountStore: base, err: tc.err}
			req := httptest.NewRequest(http.MethodGet, "/api/v1/account/billing-history", nil)
			req.Header.Set("Authorization", "Bearer billing-history-token")
			rec := httptest.NewRecorder()
			NewHTTPHandler(store).ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status=%d body=%s, want %d", rec.Code, rec.Body.String(), tc.want)
			}
		})
	}
}
