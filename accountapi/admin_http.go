package accountapi

import (
	"errors"
	"net/http"
	"strings"
)

func (a *API) requireAdminRequest(w http.ResponseWriter, r *http.Request) (string, bool) {
	token, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return "", false
	}
	authorizer, ok := a.store.(interface { IsAdminSession(string) (bool, error) })
	if !ok {
		writeError(w, http.StatusNotImplemented, "administrator access requires PostgreSQL role storage")
		return "", false
	}
	allowed, err := authorizer.IsAdminSession(token)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not validate administrator session")
		return "", false
	}
	if !allowed {
		writeError(w, http.StatusForbidden, "administrator role required")
		return "", false
	}
	return token, true
}

func (a *API) adminMe(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdminRequest(w, r); !ok { return }
	writeJSON(w, http.StatusOK, map[string]string{"role":"admin"})
}

func (a *API) adminListAccounts(w http.ResponseWriter, r *http.Request) {
	token, ok := a.requireAdminRequest(w, r); if !ok { return }
	store, ok := a.store.(AdminStore)
	if !ok { writeError(w,http.StatusNotImplemented,"administrator account management requires PostgreSQL storage");return }
	items, err := store.ListAdminAccounts(token,r.URL.Query().Get("q"))
	if err != nil { writeError(w,http.StatusInternalServerError,"could not list accounts");return }
	writeJSON(w,http.StatusOK,map[string]any{"accounts":items,"limit":200})
}

func (a *API) adminGetAccount(w http.ResponseWriter, r *http.Request) {
	token, ok := a.requireAdminRequest(w,r);if !ok{return}
	store,ok:=a.store.(AdminStore);if !ok{writeError(w,http.StatusNotImplemented,"administrator account management requires PostgreSQL storage");return}
	items,err:=store.ListAdminAccounts(token,r.PathValue("accountID"))
	if err!=nil{writeError(w,http.StatusInternalServerError,"could not load account");return}
	if len(items)==0||items[0].ID!=r.PathValue("accountID"){writeError(w,http.StatusNotFound,"account not found");return}
	writeJSON(w,http.StatusOK,items[0])
}

func (a *API) adminCreateAccount(w http.ResponseWriter, r *http.Request) {
	token,ok:=a.requireAdminRequest(w,r);if !ok{return}
	store,ok:=a.store.(AdminStore);if !ok{writeError(w,http.StatusNotImplemented,"administrator account management requires PostgreSQL storage");return}
	var in struct{Username string `json:"username"`;Password string `json:"password"`}
	if decodeBody(w,r,&in)!=nil{writeError(w,http.StatusBadRequest,"invalid request");return}
	result,err:=store.CreateAdminAccount(token,in.Username,in.Password)
	if err!=nil{if strings.Contains(err.Error(),"username")||strings.Contains(err.Error(),"password"){writeError(w,http.StatusBadRequest,err.Error())}else if strings.Contains(strings.ToLower(err.Error()),"unique"){writeError(w,http.StatusConflict,"username already exists")}else{writeError(w,http.StatusInternalServerError,"could not create account")};return}
	writeJSON(w,http.StatusCreated,result)
}

func (a *API) adminUpdateAccount(w http.ResponseWriter, r *http.Request) {
	token,ok:=a.requireAdminRequest(w,r);if !ok{return}
	store,ok:=a.store.(AdminStore);if !ok{writeError(w,http.StatusNotImplemented,"administrator account management requires PostgreSQL storage");return}
	var in AdminAccountUpdate
	if decodeBody(w,r,&in)!=nil{writeError(w,http.StatusBadRequest,"invalid request");return}
	result,err:=store.UpdateAdminAccount(token,r.PathValue("accountID"),in)
	switch{case errors.Is(err,ErrAdminAccountNotFound):writeError(w,http.StatusNotFound,"account not found")
	case errors.Is(err,ErrLastAdministrator):writeError(w,http.StatusConflict,"the last active administrator cannot be deactivated")
	case err!=nil:if strings.Contains(err.Error(),"invalid")||strings.Contains(err.Error(),"cannot")||strings.Contains(err.Error(),"must"){writeError(w,http.StatusBadRequest,err.Error())}else{writeError(w,http.StatusInternalServerError,"could not update account")};return
	default:writeJSON(w,http.StatusOK,result)}
}

func (a *API) adminDeleteAccount(w http.ResponseWriter, r *http.Request) {
	token,ok:=a.requireAdminRequest(w,r);if !ok{return}
	store,ok:=a.store.(AdminStore);if !ok{writeError(w,http.StatusNotImplemented,"administrator account management requires PostgreSQL storage");return}
	err:=store.DeactivateAdminAccount(token,r.PathValue("accountID"))
	switch{case errors.Is(err,ErrAdminAccountNotFound):writeError(w,http.StatusNotFound,"account not found")
	case errors.Is(err,ErrLastAdministrator):writeError(w,http.StatusConflict,"the last active administrator cannot be deactivated")
	case err!=nil:if strings.Contains(err.Error(),"invalid"){writeError(w,http.StatusBadRequest,"invalid account ID")}else{writeError(w,http.StatusInternalServerError,"could not deactivate account")};return
	default:w.WriteHeader(http.StatusNoContent)}
}

func (a *API) adminResetPassword(w http.ResponseWriter, r *http.Request) {
	token,ok:=a.requireAdminRequest(w,r);if !ok{return}
	store,ok:=a.store.(AdminStore);if !ok{writeError(w,http.StatusNotImplemented,"administrator account management requires PostgreSQL storage");return}
	var in struct{Password string `json:"password"`;RevokeSessions *bool `json:"revoke_sessions"`}
	if decodeBody(w,r,&in)!=nil||in.RevokeSessions==nil{writeError(w,http.StatusBadRequest,"password and revoke_sessions are required");return}
	if err:=store.ResetAdminAccountPassword(token,r.PathValue("accountID"),in.Password,*in.RevokeSessions);err!=nil{
		if strings.Contains(err.Error(),"invalid")||strings.Contains(err.Error(),"password"){writeError(w,http.StatusBadRequest,err.Error())}else if errors.Is(err,ErrAdminAccountNotFound){writeError(w,http.StatusNotFound,"account not found")}else{writeError(w,http.StatusInternalServerError,"could not reset password")};return
	}
	writeJSON(w,http.StatusOK,map[string]bool{"password_reset":true,"sessions_revoked":*in.RevokeSessions})
}

func (a *API) adminListPlans(w http.ResponseWriter, r *http.Request) {
	token,ok:=a.requireAdminRequest(w,r);if !ok{return}
	store,ok:=a.store.(AdminStore);if !ok{writeError(w,http.StatusNotImplemented,"administrator tariff management requires PostgreSQL storage");return}
	items,err:=store.ListAdminPlans(token);if err!=nil{writeError(w,http.StatusInternalServerError,"could not list tariffs");return}
	writeJSON(w,http.StatusOK,map[string]any{"plans":items})
}

func (a *API) adminCreatePlan(w http.ResponseWriter, r *http.Request) {
	token,ok:=a.requireAdminRequest(w,r);if !ok{return}
	store,ok:=a.store.(AdminStore);if !ok{writeError(w,http.StatusNotImplemented,"administrator tariff management requires PostgreSQL storage");return}
	var in AdminPlan
	if decodeBody(w,r,&in)!=nil{writeError(w,http.StatusBadRequest,"invalid request");return}
	result,err:=store.CreateAdminPlan(token,in)
	if err!=nil{if strings.Contains(err.Error(),"invalid")||strings.Contains(err.Error(),"cannot")||strings.Contains(err.Error(),"must"){writeError(w,http.StatusBadRequest,err.Error())}else if strings.Contains(strings.ToLower(err.Error()),"unique"){writeError(w,http.StatusConflict,"tariff ID already exists")}else{writeError(w,http.StatusInternalServerError,"could not create tariff")};return}
	writeJSON(w,http.StatusCreated,result)
}

func (a *API) adminUpdatePlan(w http.ResponseWriter, r *http.Request) {
	token,ok:=a.requireAdminRequest(w,r);if !ok{return}
	store,ok:=a.store.(AdminStore);if !ok{writeError(w,http.StatusNotImplemented,"administrator tariff management requires PostgreSQL storage");return}
	var in AdminPlan
	if decodeBody(w,r,&in)!=nil{writeError(w,http.StatusBadRequest,"invalid request");return}
	result,err:=store.UpdateAdminPlan(token,r.PathValue("planID"),in)
	if errors.Is(err,ErrAdminPlanNotFound){writeError(w,http.StatusNotFound,"tariff not found");return}
	if err!=nil{if strings.Contains(err.Error(),"invalid")||strings.Contains(err.Error(),"cannot")||strings.Contains(err.Error(),"must"){writeError(w,http.StatusBadRequest,err.Error())}else{writeError(w,http.StatusInternalServerError,"could not update tariff")};return}
	writeJSON(w,http.StatusOK,result)
}

func (a *API) adminDeletePlan(w http.ResponseWriter, r *http.Request) {
	token,ok:=a.requireAdminRequest(w,r);if !ok{return}
	store,ok:=a.store.(AdminStore);if !ok{writeError(w,http.StatusNotImplemented,"administrator tariff management requires PostgreSQL storage");return}
	err:=store.DeactivateAdminPlan(token,r.PathValue("planID"))
	if errors.Is(err,ErrAdminPlanNotFound){writeError(w,http.StatusNotFound,"tariff not found");return}
	if err!=nil{writeError(w,http.StatusInternalServerError,"could not deactivate tariff");return}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) adminAssignSubscription(w http.ResponseWriter, r *http.Request) {
	token,ok:=a.requireAdminRequest(w,r);if !ok{return}
	store,ok:=a.store.(AdminStore);if !ok{writeError(w,http.StatusNotImplemented,"administrator subscription management requires PostgreSQL storage");return}
	var in AdminSubscriptionRequest
	if decodeBody(w,r,&in)!=nil{writeError(w,http.StatusBadRequest,"invalid request");return}
	result,err:=store.AssignAdminSubscription(token,r.PathValue("accountID"),in)
	switch{case errors.Is(err,ErrAdminAccountNotFound):writeError(w,http.StatusNotFound,"account not found")
	case errors.Is(err,ErrTariffUnavailable):writeError(w,http.StatusNotFound,"active tariff not found")
	case err!=nil:if strings.Contains(err.Error(),"invalid")||strings.Contains(err.Error(),"required")||strings.Contains(err.Error(),"cannot"){writeError(w,http.StatusBadRequest,err.Error())}else{writeError(w,http.StatusInternalServerError,"could not assign tariff")};return
	default:writeJSON(w,http.StatusCreated,result)}
}

func (a *API) adminUpdateSubscription(w http.ResponseWriter, r *http.Request) {
	token,ok:=a.requireAdminRequest(w,r);if !ok{return}
	store,ok:=a.store.(AdminStore);if !ok{writeError(w,http.StatusNotImplemented,"administrator subscription management requires PostgreSQL storage");return}
	var in AdminSubscriptionUpdate
	if decodeBody(w,r,&in)!=nil{writeError(w,http.StatusBadRequest,"invalid request");return}
	result,err:=store.UpdateAdminSubscription(token,r.PathValue("subscriptionID"),in)
	if errors.Is(err,ErrAdminSubscriptionNotFound){writeError(w,http.StatusNotFound,"subscription not found");return}
	if err!=nil{if strings.Contains(err.Error(),"invalid")||strings.Contains(err.Error(),"cannot"){writeError(w,http.StatusBadRequest,err.Error())}else{writeError(w,http.StatusInternalServerError,"could not update subscription")};return}
	writeJSON(w,http.StatusOK,result)
}

func (a *API) adminListAddons(w http.ResponseWriter, r *http.Request) {
	token,ok:=a.requireAdminRequest(w,r);if !ok{return}
	store,ok:=a.store.(AdminStore);if !ok{writeError(w,http.StatusNotImplemented,"administrator add-on management requires PostgreSQL storage");return}
	items,err:=store.ListAdminAddons(token);if err!=nil{writeError(w,http.StatusInternalServerError,"could not list add-ons");return}
	writeJSON(w,http.StatusOK,map[string]any{"addons":items})
}

func (a *API) adminCreateAddon(w http.ResponseWriter, r *http.Request) {
	token,ok:=a.requireAdminRequest(w,r);if !ok{return}
	store,ok:=a.store.(AdminStore);if !ok{writeError(w,http.StatusNotImplemented,"administrator add-on management requires PostgreSQL storage");return}
	var in AdminAddon
	if decodeBody(w,r,&in)!=nil{writeError(w,http.StatusBadRequest,"invalid request");return}
	result,err:=store.CreateAdminAddon(token,in)
	if err!=nil{if strings.Contains(err.Error(),"invalid")||strings.Contains(err.Error(),"cannot")||strings.Contains(err.Error(),"must")||strings.Contains(err.Error(),"too long"){writeError(w,http.StatusBadRequest,err.Error())}else if strings.Contains(strings.ToLower(err.Error()),"unique"){writeError(w,http.StatusConflict,"add-on ID already exists")}else{writeError(w,http.StatusInternalServerError,"could not create add-on")};return}
	writeJSON(w,http.StatusCreated,result)
}

func (a *API) adminUpdateAddon(w http.ResponseWriter, r *http.Request) {
	token,ok:=a.requireAdminRequest(w,r);if !ok{return}
	store,ok:=a.store.(AdminStore);if !ok{writeError(w,http.StatusNotImplemented,"administrator add-on management requires PostgreSQL storage");return}
	var in AdminAddon
	if decodeBody(w,r,&in)!=nil{writeError(w,http.StatusBadRequest,"invalid request");return}
	result,err:=store.UpdateAdminAddon(token,r.PathValue("addonID"),in)
	if errors.Is(err,ErrAdminAddonNotFound){writeError(w,http.StatusNotFound,"add-on not found");return}
	if err!=nil{if strings.Contains(err.Error(),"invalid")||strings.Contains(err.Error(),"cannot")||strings.Contains(err.Error(),"must")||strings.Contains(err.Error(),"too long"){writeError(w,http.StatusBadRequest,err.Error())}else{writeError(w,http.StatusInternalServerError,"could not update add-on")};return}
	writeJSON(w,http.StatusOK,result)
}

func (a *API) adminDeleteAddon(w http.ResponseWriter, r *http.Request) {
	token,ok:=a.requireAdminRequest(w,r);if !ok{return}
	store,ok:=a.store.(AdminStore);if !ok{writeError(w,http.StatusNotImplemented,"administrator add-on management requires PostgreSQL storage");return}
	err:=store.DeactivateAdminAddon(token,r.PathValue("addonID"))
	if errors.Is(err,ErrAdminAddonNotFound){writeError(w,http.StatusNotFound,"add-on not found");return}
	if err!=nil{writeError(w,http.StatusInternalServerError,"could not deactivate add-on");return}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) adminListAccountAddons(w http.ResponseWriter, r *http.Request) {
	token,ok:=a.requireAdminRequest(w,r);if !ok{return}
	store,ok:=a.store.(AdminStore);if !ok{writeError(w,http.StatusNotImplemented,"administrator add-on management requires PostgreSQL storage");return}
	items,err:=store.ListAccountAddons(token,r.PathValue("accountID"))
	if err!=nil{if strings.Contains(err.Error(),"invalid"){writeError(w,http.StatusBadRequest,"invalid account ID")}else{writeError(w,http.StatusInternalServerError,"could not list account add-ons")};return}
	writeJSON(w,http.StatusOK,map[string]any{"addons":items})
}

func (a *API) adminAssignAddon(w http.ResponseWriter, r *http.Request) {
	token,ok:=a.requireAdminRequest(w,r);if !ok{return}
	store,ok:=a.store.(AdminStore);if !ok{writeError(w,http.StatusNotImplemented,"administrator add-on management requires PostgreSQL storage");return}
	var in struct{IdempotencyKey string `json:"idempotency_key"`;ChargeBalance bool `json:"charge_balance"`}
	if decodeBody(w,r,&in)!=nil{writeError(w,http.StatusBadRequest,"invalid request");return}
	result,err:=store.AssignAdminAddon(token,r.PathValue("accountID"),r.PathValue("addonID"),in.IdempotencyKey,in.ChargeBalance)
	switch{case errors.Is(err,ErrAdminAccountNotFound):writeError(w,http.StatusNotFound,"account not found")
	case errors.Is(err,ErrAdminAddonNotFound):writeError(w,http.StatusNotFound,"active add-on not found")
	case errors.Is(err,ErrInsufficientBalance):writeError(w,http.StatusPaymentRequired,"insufficient account balance")
	case errors.Is(err,ErrIdempotencyConflict):writeError(w,http.StatusConflict,"idempotency key already used")
	case err!=nil:if strings.Contains(err.Error(),"invalid")||strings.Contains(err.Error(),"must")||strings.Contains(err.Error(),"cannot"){writeError(w,http.StatusBadRequest,err.Error())}else if strings.Contains(strings.ToLower(err.Error()),"duplicate"){writeError(w,http.StatusConflict,"this add-on is already active")}else{writeError(w,http.StatusInternalServerError,"could not assign add-on")};return
	default:writeJSON(w,http.StatusCreated,result)}
}

func (a *API) adminRevokeAddon(w http.ResponseWriter, r *http.Request) {
	token,ok:=a.requireAdminRequest(w,r);if !ok{return}
	store,ok:=a.store.(AdminStore);if !ok{writeError(w,http.StatusNotImplemented,"administrator add-on management requires PostgreSQL storage");return}
	err:=store.RevokeAdminAddon(token,r.PathValue("accountID"),r.PathValue("addonInstanceID"))
	if errors.Is(err,ErrAdminAddonNotFound){writeError(w,http.StatusNotFound,"active account add-on not found");return}
	if err!=nil{if strings.Contains(err.Error(),"invalid"){writeError(w,http.StatusBadRequest,"invalid account or add-on ID")}else{writeError(w,http.StatusInternalServerError,"could not revoke add-on")};return}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) adminListRegions(w http.ResponseWriter, r *http.Request) {
	token, ok := a.requireAdminRequest(w, r)
	if !ok {
		return
	}
	store, ok := a.store.(interface {
		ListAdminRegions(string) (AccountLocations, error)
	})
	if !ok {
		writeError(w, http.StatusNotImplemented, "administrator region listing requires PostgreSQL storage")
		return
	}
	result, err := store.ListAdminRegions(token)
	if err != nil {
		if errors.Is(err, ErrInvalidAccountSession) {
			writeError(w, http.StatusUnauthorized, "administrator session expired or revoked")
		} else {
			writeError(w, http.StatusInternalServerError, "could not list target regions")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
