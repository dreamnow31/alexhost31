package accountapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type regionMoveHTTPStore struct {
	AccountStore
	accountID string
	err error
}
func (s regionMoveHTTPStore) AccountIDForToken(string) (string,error) { return s.accountID,s.err }

type regionMoveRecoveryFakeStore struct { moves []RegionMove }
func (s regionMoveRecoveryFakeStore) ListRecoverableRegionMoves(context.Context,int)([]RegionMove,error){ return s.moves,nil }

func TestRegionMoveHTTPRequiresCustomerSession(t *testing.T) {
	_, accountStore := testAPI(t)
	events:=[]string{}
	coordinator:=&RegionMoveCoordinator{Store:&fakeRegionMoveStore{events:&events},Agents:fakeRegionMoveAgents{}}
	handler:=NewHTTPHandlerWithRegionMove(accountStore,YooMoneyConfig{},false,nil,nil,coordinator)
	req:=httptest.NewRequest(http.MethodPost,"/api/v1/account/region/move",strings.NewReader(`{"target_region_id":"nl-new","idempotency_key":"idempotency-key-001"}`))
	rec:=httptest.NewRecorder()
	handler.ServeHTTP(rec,req)
	if rec.Code!=http.StatusUnauthorized { t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String()) }
}

func TestRegionMoveHTTPDistinguishesInvalidSessionFromDatabaseFailure(t *testing.T) {
	_, baseStore := testAPI(t)
	for _, endpoint := range []struct {
		name string
		method string
		path string
		body string
	}{
		{name: "request", method: http.MethodPost, path: "/api/v1/account/region/move", body: `{"target_region_id":"nl-new","idempotency_key":"idempotency-key-001"}`},
		{name: "status", method: http.MethodGet, path: "/api/v1/account/region/move"},
	} {
		for _, failure := range []struct {
			name string
			err error
			want int
		}{
			{name: "invalid session", err: ErrRegionSessionInvalid, want: http.StatusUnauthorized},
			{name: "database failure", err: errors.New("database unavailable"), want: http.StatusInternalServerError},
		} {
			t.Run(endpoint.name+"/"+failure.name, func(t *testing.T) {
				events := []string{}
				coordinator := &RegionMoveCoordinator{Store: &fakeRegionMoveStore{events: &events}, Agents: fakeRegionMoveAgents{}}
				authStore := regionMoveHTTPStore{AccountStore: baseStore, accountID: "123e4567-e89b-12d3-a456-426614174000", err: failure.err}
				handler := NewHTTPHandlerWithRegionMove(authStore, YooMoneyConfig{}, false, nil, nil, coordinator)
				req := httptest.NewRequest(endpoint.method, endpoint.path, strings.NewReader(endpoint.body))
				req.Header.Set("Authorization", "Bearer test-account-session-token")
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				if rec.Code != failure.want {
					t.Fatalf("status=%d body=%s, want %d", rec.Code, rec.Body.String(), failure.want)
				}
				if len(events) != 0 {
					t.Fatalf("region move started before session validation completed: %v", events)
				}
			})
		}
	}
}

func TestRegionMoveHTTPQueuesAuthenticatedAccountMove(t *testing.T) {
	_, accountStore := testAPI(t)
	token,err:=accountStore.Authenticate("test.user","correct-horse-battery-42")
	if err!=nil { t.Fatal(err) }
	accountID:="123e4567-e89b-12d3-a456-426614174000"
	events:=[]string{}
	moveStore:=&fakeRegionMoveStore{events:&events}
	source:=&fakeRegionMoveAgent{region:"de-old",events:&events}
	target:=&fakeRegionMoveAgent{region:"nl-new",events:&events}
	coordinator:=&RegionMoveCoordinator{Store:moveStore,Agents:fakeRegionMoveAgents{"de-old":source,"nl-new":target}}
	authStore:=regionMoveHTTPStore{AccountStore:accountStore,accountID:accountID}
	handler:=NewHTTPHandlerWithRegionMove(authStore,YooMoneyConfig{},false,nil,nil,coordinator)
	req:=httptest.NewRequest(http.MethodPost,"/api/v1/account/region/move",strings.NewReader(`{"target_region_id":"nl-new","idempotency_key":"idempotency-key-001"}`))
	req.Header.Set("Authorization","Bearer "+token)
	rec:=httptest.NewRecorder()
	handler.ServeHTTP(rec,req)
	if rec.Code!=http.StatusAccepted { t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String()) }
	if !strings.Contains(rec.Body.String(),`"status":"requested"`) || !strings.Contains(rec.Body.String(),`"queued":true`) { t.Fatalf("unexpected queued operation response: %s",rec.Body.String()) }
	if len(events)!=0 { t.Fatalf("HTTP request performed remote side effects instead of queueing: %v",events) }
}

func TestRegionMoveRecoveryWorkerRetriesPendingOperations(t *testing.T) {
	events:=[]string{}
	accountID:="123e4567-e89b-12d3-a456-426614174000"
	pending:=RegionMove{AccountID:accountID,TargetRegionID:"nl-new",IdempotencyKey:"idempotency-key-002",Status:regionMoveVerifying}
	store:=&fakeRegionMoveStore{events:&events,move:pending}
	// The fake's existing operation must have a valid expiry and source data.
	store.move.SourceRegionID="de-old"
	store.move.SourceRemoteRef=accountID
	store.move.ExpiresAt=time.Now().Add(time.Hour)
	source:=&fakeRegionMoveAgent{region:"de-old",events:&events}
	target:=&fakeRegionMoveAgent{region:"nl-new",events:&events}
	coordinator:=&RegionMoveCoordinator{Store:store,Agents:fakeRegionMoveAgents{"de-old":source,"nl-new":target}}
	worker:=&RegionMoveRecoveryWorker{Store:regionMoveRecoveryFakeStore{moves:[]RegionMove{pending}},Coordinator:coordinator}
	count,err:=worker.RunOnce(context.Background())
	if err!=nil { t.Fatalf("RunOnce() error=%v",err) }
	if count!=1 || store.move.Status!=regionMoveCompleted { t.Fatalf("count=%d final status=%s",count,store.move.Status) }
}

func TestRegionMoveRecoveryWorkerReportsStoreFailure(t *testing.T) {
	reported:=false
	worker:=&RegionMoveRecoveryWorker{Store:regionMoveRecoveryErrorStore{},Coordinator:&RegionMoveCoordinator{},OnError:func(error){reported=true}}
	if _,err:=worker.RunOnce(context.Background());err==nil { t.Fatal("expected recovery store failure") }
	if reported { t.Fatal("RunOnce should return the error; reporting callback is used by Run") }
}
type regionMoveRecoveryErrorStore struct{}
func (regionMoveRecoveryErrorStore) ListRecoverableRegionMoves(context.Context,int)([]RegionMove,error){return nil,errors.New("database unavailable")}
