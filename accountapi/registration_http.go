package accountapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

type registrationDeliveryCreator interface {
	CreatePendingRegistrationForDelivery(context.Context, string, string, string, *RegistrationDeliveryCipher) (string, error)
}
type pendingRegistrationCompleter interface {
	CompletePendingRegistration(context.Context, string) (string, error)
}

func (a *API) register(w http.ResponseWriter, r *http.Request) {
	if !a.rateCheck(w, r, a.registerLimiter, "registration-ip") { return }

	var in struct {
		Email string `json:"email"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if decodeBody(w, r, &in) != nil || strings.TrimSpace(in.Email) == "" ||
		strings.TrimSpace(in.Username) == "" || in.Password == "" {
		if !a.rateFail(w,r,a.registerLimiter,"registration-ip"){return}
		writeError(w, http.StatusBadRequest, "invalid registration request")
		return
	}
	creator, ok := a.store.(registrationDeliveryCreator)
	if !ok || a.registrationCipher == nil {
		if !a.rateFail(w,r,a.registerLimiter,"registration-ip"){return}
		writeError(w, http.StatusServiceUnavailable, "registration is temporarily unavailable")
		return
	}
	_, err := creator.CreatePendingRegistrationForDelivery(r.Context(), in.Email, in.Username, in.Password, a.registrationCipher)
	if errors.Is(err, ErrRegistrationUnavailable) {
		if !a.rateFail(w,r,a.registerLimiter,"registration-ip"){return}
	} else if err != nil {
		// Do not log or return the submitted address, username, password, or token.
		if !a.rateFail(w,r,a.registerLimiter,"registration-ip"){return}
		writeError(w, http.StatusServiceUnavailable, "registration is temporarily unavailable")
		return
	} else {
		if !a.rateSuccess(w,r,a.registerLimiter,"registration-ip"){return}
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"message": "If the details can be registered, a confirmation email will be sent.",
	})
}

func (a *API) verifyEmail(w http.ResponseWriter, r *http.Request) {
	if !a.rateCheck(w, r, a.verifyLimiter, "verify-ip") { return }

	var in struct { Token string `json:"token"` }
	if decodeBody(w, r, &in) != nil || in.Token == "" || len(in.Token) > 128 {
		if !a.rateFail(w,r,a.verifyLimiter,"verify-ip"){return}
		writeError(w, http.StatusBadRequest, "verification link is invalid or expired")
		return
	}
	completer, ok := a.store.(pendingRegistrationCompleter)
	if !ok {
		if !a.rateFail(w,r,a.verifyLimiter,"verify-ip"){return}
		writeError(w, http.StatusServiceUnavailable, "verification is temporarily unavailable")
		return
	}
	if _, err := completer.CompletePendingRegistration(r.Context(), in.Token); err != nil {
		if errors.Is(err, ErrRegistrationUnavailable) {
			if !a.rateFail(w,r,a.verifyLimiter,"verify-ip"){return}
			writeError(w, http.StatusBadRequest, "verification link is invalid or expired")
			return
		}
		writeError(w, http.StatusServiceUnavailable, "verification is temporarily unavailable")
		return
	}
	if !a.rateSuccess(w,r,a.verifyLimiter,"verify-ip"){return}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Email confirmed. You can now sign in."})
}

func (a *API) verifyEmailPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(verifyEmailHTML))
}

const verifyEmailHTML = `<!doctype html>
<html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="referrer" content="no-referrer"><title>Подтверждение email — AlexHost31</title>
<style>body{font:16px system-ui,sans-serif;background:#101522;color:#f4f6fb;display:grid;min-height:100vh;place-items:center;margin:0}
main{max-width:440px;padding:32px;border:1px solid #30394d;border-radius:18px;background:#192235}h1{font-size:24px}p{line-height:1.55;color:#c5ccda}</style></head>
<body><main><h1>Подтверждение email</h1><p id="status">Проверяем ссылку…</p></main>
<script>
(async()=>{const status=document.getElementById("status");const params=new URLSearchParams(location.hash.slice(1));const token=params.get("token");history.replaceState(null,"",location.pathname);
if(!token){status.textContent="Ссылка отсутствует или уже недействительна.";return;}
try{const response=await fetch("/api/v1/auth/verify-email",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({token})});
const data=await response.json();status.textContent=response.ok?data.message:"Ссылка недействительна или срок её действия истёк.";
}catch(_){status.textContent="Не удалось проверить ссылку. Попробуйте позже.";}
})();
</script></body></html>`
