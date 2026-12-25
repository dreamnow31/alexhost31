package accountapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type regionalTrafficBindingsHTTPStore struct {
	AccountStore
	result RegionalTrafficBindings
	err error
	called bool
	regionID string
	token string
}

func (s *regionalTrafficBindingsHTTPStore) ListRegionalTrafficBindings(_ context.Context, regionID, token string) (RegionalTrafficBindings, error) {
	s.called = true
	s.regionID, s.token = regionID, token
	return s.result, s.err
}

func TestRegionalTrafficBindingsHTTPRequiresRegionBearerToken(t *testing.T) {
	_, base := testAPI(t)
	store := &regionalTrafficBindingsHTTPStore{AccountStore:base}
	handler := NewHTTPHandler(store)
	req := httptest.NewRequest(http.MethodGet,"/internal/v1/regions/de-frankfurt/traffic-bindings",nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec,req)
	if rec.Code != http.StatusUnauthorized { t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String()) }
	if store.called { t.Fatal("unauthenticated request reached store") }
}

func TestRegionalTrafficBindingsHTTPReturnsOnlyServerOwnedRefs(t *testing.T) {
	_, base := testAPI(t)
	token := strings.Repeat("r",40)
	store := &regionalTrafficBindingsHTTPStore{
		AccountStore:base,
		result:RegionalTrafficBindings{RemoteAccountRefs:[]string{"123e4567-e89b-12d3-a456-426614174000"}},
	}
	handler := NewHTTPHandler(store)
	req := httptest.NewRequest(http.MethodGet,"/internal/v1/regions/de-frankfurt/traffic-bindings",nil)
	req.Header.Set("Authorization","Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec,req)
	if rec.Code != http.StatusOK { t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String()) }
	if !store.called || store.regionID!="de-frankfurt" || store.token!=token { t.Fatalf("store call mismatch: %+v",store) }
	for _, forbidden := range []string{"account_id","agent_token","bearer_token","password"} {
		if strings.Contains(rec.Body.String(),forbidden) { t.Fatalf("response leaked %q: %s",forbidden,rec.Body.String()) }
	}
	if !strings.Contains(rec.Body.String(),"123e4567-e89b-12d3-a456-426614174000") { t.Fatalf("binding ref missing: %s",rec.Body.String()) }
}

func TestRegionalTrafficBindingsHTTPMapsUnauthorizedAndUnknownRegion(t *testing.T) {
	_, base := testAPI(t)
	cases:=[]struct{name string;err error;status int}{
		{"unauthorized",ErrRegionalTrafficUnauthorized,http.StatusUnauthorized},
		{"unknown region",ErrRegionNotFound,http.StatusNotFound},
	}
	for _,tc:=range cases {
		t.Run(tc.name,func(t *testing.T){
			store:=&regionalTrafficBindingsHTTPStore{AccountStore:base,err:tc.err}
			handler:=NewHTTPHandler(store)
			req:=httptest.NewRequest(http.MethodGet,"/internal/v1/regions/de-frankfurt/traffic-bindings",nil)
			req.Header.Set("Authorization","Bearer "+strings.Repeat("r",40))
			rec:=httptest.NewRecorder()
			handler.ServeHTTP(rec,req)
			if rec.Code!=tc.status { t.Fatalf("status=%d want=%d body=%s",rec.Code,tc.status,rec.Body.String()) }
		})
	}
}
