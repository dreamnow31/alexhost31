package accountapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeDeviceStore struct { devices []Device; registerErr error; revoked string }
func (f *fakeDeviceStore) ListDevices(string) ([]Device,error) { return f.devices,nil }
func (f *fakeDeviceStore) RegisterDevice(_,_,_,_ string) (Device,error) {
	if f.registerErr != nil { return Device{},f.registerErr }
	return Device{ID:"device-1",DisplayName:"Phone",Platform:"android"},nil
}
func (f *fakeDeviceStore) RevokeDevice(_,id string) error {
	if id != "device-1" { return ErrDeviceNotFound }
	f.revoked=id; return nil
}
type fakeAccountStore struct{}
func (fakeAccountStore) Authenticate(string,string)(string,error){ return "token",nil }
func (fakeAccountStore) SummaryForToken(string)(Summary,error){ return Summary{},nil }
func (fakeAccountStore) RevokeToken(string)error{return nil}

func TestDeviceRoutesRequireBearerToken(t *testing.T) {
	h:=NewHTTPHandler(fakeAccountStore{})
	for _,tc:=range []struct{method,path string}{
		{http.MethodGet,"/api/v1/account/devices"},
		{http.MethodPost,"/api/v1/account/devices"},
		{http.MethodDelete,"/api/v1/account/devices/device-1"},
	}{
		r:=httptest.NewRequest(tc.method,tc.path,strings.NewReader(`{"device_key":"1234567890123456","display_name":"Phone","platform":"android"}`))
		w:=httptest.NewRecorder(); h.ServeHTTP(w,r)
		if w.Code!=http.StatusUnauthorized { t.Fatalf("%s %s: got %d",tc.method,tc.path,w.Code) }
	}
}
func TestDeviceRoutesAndPaymentGate(t *testing.T) {
	store:=&fakeDeviceStore{}
	h:=NewHTTPHandler(fakeAccountStoreWithDevices{store})
	r:=httptest.NewRequest(http.MethodGet,"/api/v1/account/devices",nil); r.Header.Set("Authorization","Bearer token")
	w:=httptest.NewRecorder(); h.ServeHTTP(w,r)
	if w.Code!=http.StatusOK || !strings.Contains(w.Body.String(),`"included_devices":5`) { t.Fatalf("list: %d %s",w.Code,w.Body.String()) }

	store.registerErr=ErrDevicePaymentRequired
	r=httptest.NewRequest(http.MethodPost,"/api/v1/account/devices",strings.NewReader(`{"device_key":"1234567890123456","display_name":"Phone","platform":"android"}`)); r.Header.Set("Authorization","Bearer token")
	w=httptest.NewRecorder(); h.ServeHTTP(w,r)
	if w.Code!=http.StatusPaymentRequired || !strings.Contains(w.Body.String(),"2000") { t.Fatalf("payment gate: %d %s",w.Code,w.Body.String()) }

	store.registerErr=nil
	r=httptest.NewRequest(http.MethodPost,"/api/v1/account/devices",strings.NewReader(`{"device_key":"1234567890123456","display_name":"Phone","platform":"android"}`)); r.Header.Set("Authorization","Bearer token")
	w=httptest.NewRecorder(); h.ServeHTTP(w,r)
	if w.Code!=http.StatusCreated { t.Fatalf("register: %d %s",w.Code,w.Body.String()) }

	r=httptest.NewRequest(http.MethodDelete,"/api/v1/account/devices/device-1",nil); r.Header.Set("Authorization","Bearer token")
	w=httptest.NewRecorder(); h.ServeHTTP(w,r)
	if w.Code!=http.StatusNoContent { t.Fatalf("revoke: %d %s",w.Code,w.Body.String()) }
}
type fakeAccountStoreWithDevices struct{ *fakeDeviceStore }
func (fakeAccountStoreWithDevices) Authenticate(string,string)(string,error){return "token",nil}
func (fakeAccountStoreWithDevices) SummaryForToken(string)(Summary,error){return Summary{},nil}
func (fakeAccountStoreWithDevices) RevokeToken(string)error{return nil}

func TestDeviceInputValidation(t *testing.T) {
	if err:=validDeviceInput("short","Phone","android"); err==nil { t.Fatal("short device key accepted") }
	if err:=validDeviceInput(strings.Repeat("x",16),"","android"); err==nil { t.Fatal("empty name accepted") }
	if err:=validDeviceInput(strings.Repeat("x",16),"Phone","unknown"); err==nil { t.Fatal("unknown platform accepted") }
	if !errors.Is(ErrDevicePaymentRequired,ErrDevicePaymentRequired) { t.Fatal("sentinel error mismatch") }
}
