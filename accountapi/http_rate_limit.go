package accountapi

import (
 "net/http"
 "strconv"
 "time"
)

func (a *API) rateCheck(w http.ResponseWriter, r *http.Request, local *loginLimiter, scope string) bool {
	if a.requireSharedRateLimiter {
		if a.sharedLimiter == nil {
			writeError(w, http.StatusServiceUnavailable, "authentication protection is temporarily unavailable")
			return false
		}
		retry, limited, err := a.sharedLimiter.Check(r.Context(), scope, clientIP(r))
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "authentication protection is temporarily unavailable")
			return false
		}
		if limited {
			seconds:=int((retry+time.Second-1)/time.Second); if seconds<1 { seconds=1 }; w.Header().Set("Retry-After", strconv.Itoa(seconds))
			writeError(w, http.StatusTooManyRequests, "too many attempts")
			return false
		}
		return true
	}
	if retry, limited := local.blocked(clientIP(r)); limited {
		seconds:=int((retry+time.Second-1)/time.Second); if seconds<1 { seconds=1 }; w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeError(w, http.StatusTooManyRequests, "too many attempts")
		return false
	}
	return true
}

func (a *API) rateFail(w http.ResponseWriter, r *http.Request, local *loginLimiter, scope string) bool {
	if a.requireSharedRateLimiter {
		if a.sharedLimiter == nil || a.sharedLimiter.Fail(r.Context(), scope, clientIP(r)) != nil {
			writeError(w, http.StatusServiceUnavailable, "authentication protection is temporarily unavailable")
			return false
		}
		return true
	}
	local.fail(clientIP(r))
	return true
}

func (a *API) rateSuccess(w http.ResponseWriter, r *http.Request, local *loginLimiter, scope string) bool {
	if a.requireSharedRateLimiter {
		if a.sharedLimiter == nil || a.sharedLimiter.Success(r.Context(), scope, clientIP(r)) != nil {
			writeError(w, http.StatusServiceUnavailable, "authentication protection is temporarily unavailable")
			return false
		}
		return true
	}
	local.success(clientIP(r))
	return true
}

