package accountapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type speedPolicyTestStore struct {
	*Store
	op AccountSpeedPolicyOperation
	completed bool
	retryCode string
}

func (s *speedPolicyTestStore) BeginAccountSpeedPolicy(_ context.Context, token, deviceID, key string, speed float64) (AccountSpeedPolicyOperation, error) {
	if token == "" { return AccountSpeedPolicyOperation{}, ErrClientConfigSessionInvalid }
	if s.op.OperationID == "" {
		s.op = AccountSpeedPolicyOperation{
			OperationID: "123e4567-e89b-12d3-a456-426614174002",
			AccountID: "123e4567-e89b-12d3-a456-426614174000",
			DeviceID: deviceID, RegionID: "de-frankfurt", RemoteAccountRef: "123e4567-e89b-12d3-a456-426614174000",
			IdempotencyKey: key, SpeedMbps: speed, State: "pending",
		}
	}
	if s.op.DeviceID != deviceID || s.op.IdempotencyKey != key || s.op.SpeedMbps != speed {
		return AccountSpeedPolicyOperation{}, ErrAccountSpeedPolicyConflict
	}
	return s.op, nil
}
func (s *speedPolicyTestStore) CompleteAccountSpeedPolicy(_ context.Context, _ string, applied *int) error {
	s.completed = true
	s.op.State = "committed"
	s.op.AppliedDevices = applied
	return nil
}
func (s *speedPolicyTestStore) RecordAccountSpeedPolicyRetry(_ context.Context, _ string, code string) error {
	s.retryCode = code
	return nil
}

func (s *speedPolicyTestStore) BeginAccountSpeedPolicyForAdmin(ctx context.Context, accountID, deviceID, key string, speed float64, adminID string) (AccountSpeedPolicyOperation,error) {
	return s.BeginAccountSpeedPolicy(ctx,"admin:"+adminID,deviceID,key,speed)
}
func (s *speedPolicyTestStore) LatestAccountSpeedPolicyForAccount(_ context.Context, accountID string) (AccountSpeedPolicyOperation,error) {
	if s.op.AccountID=="" { return AccountSpeedPolicyOperation{AccountID:accountID,State:"default",SpeedMbps:0},nil }
	return s.op,nil
}
func (s *speedPolicyTestStore) AuthenticateAdmin(email,password string)(string,error){return "admin-token",nil}
func (s *speedPolicyTestStore) AdminForToken(token string)(AdminIdentity,error){
	if token=="admin-token" { return AdminIdentity{ID:"admin-123",Email:"root@example.test",Role:"super_admin"},nil }
	if token=="billing-token" { return AdminIdentity{ID:"billing-123",Email:"billing@example.test",Role:"billing_admin"},nil }
	return AdminIdentity{},errors.New("invalid admin token")
}
func (s *speedPolicyTestStore) RevokeAdminToken(string)error{return nil}
func (s *speedPolicyTestStore) BootstrapSuperAdmin(string,string)error{return nil}

type speedPolicyTestAgent struct {
	calls int
	result RegionalAccountSpeedPolicyResult
	err error
}
func (a *speedPolicyTestAgent) SetAccountSpeedLimit(_ context.Context, regionID, accountRef, deviceID, operationID string, speed float64) (RegionalAccountSpeedPolicyResult, error) {
	a.calls++
	if regionID != "de-frankfurt" || accountRef == "" || deviceID == "" || operationID == "" || speed != 0.1 {
		return RegionalAccountSpeedPolicyResult{}, context.Canceled
	}
	if a.err != nil { return RegionalAccountSpeedPolicyResult{}, a.err }
	return a.result, nil
}

func TestValidateAccountSpeedPolicyInput(t *testing.T) {
	valid := accountSpeedPolicyInput{
		DeviceID: "123e4567-e89b-12d3-a456-426614174001",
		IdempotencyKey: "speed-policy-request-0001",
		SpeedMbps: ptrFloat(0.1),
	}
	if err := validateAccountSpeedPolicyInput(valid); err != nil { t.Fatalf("valid input rejected: %v", err) }
	for _, speed := range []float64{0.099, 0.1011, -1, 10000.001} {
		in := valid
		in.SpeedMbps = ptrFloat(speed)
		if err := validateAccountSpeedPolicyInput(in); err == nil { t.Fatalf("invalid speed %.4f accepted", speed) }
	}
}
func ptrFloat(value float64) *float64 { return &value }

func TestAdminAccountSpeedPolicyEndpointRequiresSuperAdminPermission(t *testing.T) {
	_, fileStore := testAPI(t)
	store := &speedPolicyTestStore{Store:fileStore}
	agent := &speedPolicyTestAgent{result:RegionalAccountSpeedPolicyResult{
		AccountRef:"123e4567-e89b-12d3-a456-426614174000",
		OperationID:"123e4567-e89b-12d3-a456-426614174002",
		State:"committed",SpeedMbps:0.1,AppliedDevices:ptrInt(2),
	}}
	handler:=NewHTTPHandlerWithAccountSpeedPolicy(store,YooMoneyConfig{},true,nil,nil,nil,nil,agent)
	body:=`{"device_id":"123e4567-e89b-12d3-a456-426614174001","idempotency_key":"admin-speed-policy-request-0001","speed_mbps":0.1}`
	request:=func(token string) *httptest.ResponseRecorder {
		req:=httptest.NewRequest(http.MethodPost,"/api/v1/admin/accounts/123e4567-e89b-12d3-a456-426614174000/speed-limit",strings.NewReader(body))
		req.Header.Set("Authorization","Bearer "+token)
		rec:=httptest.NewRecorder()
		handler.ServeHTTP(rec,req)
		return rec
	}
	allowed:=request("admin-token")
	if allowed.Code!=http.StatusOK||agent.calls!=1 {
		t.Fatalf("super admin status=%d calls=%d body=%s",allowed.Code,agent.calls,allowed.Body.String())
	}
	getReq:=httptest.NewRequest(http.MethodGet,"/api/v1/admin/accounts/123e4567-e89b-12d3-a456-426614174000/speed-limit",nil)
	getReq.Header.Set("Authorization","Bearer admin-token")
	getRec:=httptest.NewRecorder()
	handler.ServeHTTP(getRec,getReq)
	if getRec.Code!=http.StatusOK { t.Fatalf("admin speed policy GET status=%d body=%s",getRec.Code,getRec.Body.String()) }
	forbidden:=request("billing-token")
	if forbidden.Code!=http.StatusForbidden||agent.calls!=1 {
		t.Fatalf("billing admin status=%d calls=%d body=%s",forbidden.Code,agent.calls,forbidden.Body.String())
	}
	customer:=httptest.NewRequest(http.MethodPost,"/api/v1/account/speed-limit",strings.NewReader(body))
	customer.Header.Set("Authorization","Bearer customer-token")
	customerRec:=httptest.NewRecorder()
	handler.ServeHTTP(customerRec,customer)
	if customerRec.Code!=http.StatusNotFound { t.Fatalf("customer speed endpoint status=%d, want 404",customerRec.Code) }
}



func TestGetAdminAccountSpeedPolicyIsRateLimited(t *testing.T) {
	_, fileStore := testAPI(t)
	api := &API{
		store: fileStore,
		speedPolicyAgent: &speedPolicyTestAgent{},
		adminLimiter: newLoginLimiter(),
	}
	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/admin/accounts/123e4567-e89b-12d3-a456-426614174000/speed-limit", nil)
	req.SetPathValue("accountID", "123e4567-e89b-12d3-a456-426614174000")
	for i := 0; i < 5; i++ {
		if !api.rateFail(httptest.NewRecorder(), req, api.adminLimiter, "admin-account-speed-policy") {
			t.Fatal("recording a failed attempt unexpectedly failed")
		}
	}
	recorder := httptest.NewRecorder()
	api.getAdminAccountSpeedPolicy(recorder, req)
	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("GET speed policy status=%d body=%s, want 429", recorder.Code, recorder.Body.String())
	}
}
