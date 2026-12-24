package accountapi

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"wg-turn-client/wdttimport"
)

type QWDTTImportPreviewRequest struct {
	PanelURL string `json:"panel_url"`
	AdminToken string `json:"admin_token"`
}

type QWDTTImportCommitRequest struct {
	PanelURL string `json:"panel_url"`
	AdminToken string `json:"admin_token"`
	PlanID string `json:"plan_id"`
	IdempotencyKey string `json:"idempotency_key"`
	SelectedSourceKeys []string `json:"selected_source_keys"`
}

func (a *API) registerQWDTTImportRoutes(m *http.ServeMux) {
	m.Handle("POST /api/v1/admin/import/qwdtt/preview", a.requireAdminPermission("clients.import.preview", http.HandlerFunc(a.adminPreviewQWDTTImport)))
	m.Handle("POST /api/v1/admin/import/qwdtt/commit", a.requireAdminPermission("clients.import.commit", http.HandlerFunc(a.adminCommitQWDTTImport)))
}

func qwdttImportSource(panelURL string) (*wdttimport.QWDTTClient, string, error) {
	parsed, err := url.Parse(strings.TrimSpace(panelURL))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, "", ErrWDTTImportSelectionInvalid
	}
	namespace := "qwdtt+" + parsed.Scheme + "://" + parsed.Host + strings.TrimRight(parsed.EscapedPath(), "/")
	if len(namespace) > 512 {
		return nil, "", ErrWDTTImportSelectionInvalid
	}
	return nil, namespace, nil
}

func (a *API) newQWDTTImportClient(panelURL, adminToken string) (*wdttimport.QWDTTClient, string, error) {
	_, namespace, err := qwdttImportSource(panelURL)
	if err != nil {
		return nil, "", err
	}
	client, err := wdttimport.NewQWDTTClient(panelURL, adminToken, nil)
	if err != nil {
		return nil, "", err
	}
	return client, namespace, nil
}

func (a *API) fetchQWDTTImportPreview(r *http.Request, panelURL, adminToken string) (wdttimport.Preview, error) {
	client, namespace, err := a.newQWDTTImportClient(panelURL, adminToken)
	if err != nil {
		return wdttimport.Preview{}, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	users, err := client.FetchUsers(ctx)
	if err != nil {
		return wdttimport.Preview{}, err
	}
	preview, err := wdttimport.BuildPreview(users, wdttimport.ImportPolicy{
		Now: time.Now().UTC(),
		SourceNamespace: namespace,
		SourceSystem: "qwdtt",
		SourceVersion: "qwdtt-admin-api",
		FingerprintKey: a.wdttImportFingerprintKey,
	})
	if err != nil {
		return wdttimport.Preview{}, err
	}
	checker, ok := a.store.(WDTTImportUsernameChecker)
	if !ok {
		return wdttimport.Preview{}, ErrWDTTImportPlanInvalid
	}
	usernames := make([]string, 0, len(preview.Users))
	for _, item := range preview.Users {
		if item.Username != "" {
			usernames = append(usernames, item.Username)
		}
	}
	existing, err := checker.ExistingAccountUsernames(ctx, usernames)
	if err != nil {
		return wdttimport.Preview{}, err
	}
	for i := range preview.Users {
		item := &preview.Users[i]
		if item.Username != "" && existing[item.Username] {
			item.Importable = false
			item.Warnings = append(item.Warnings, "generated AlexHost31 username already exists")
		}
	}
	preview.Importable = 0
	for _, item := range preview.Users {
		if item.Importable {
			preview.Importable++
		}
	}
	return preview, nil
}

func (a *API) adminPreviewQWDTTImport(w http.ResponseWriter, r *http.Request) {
	if len(a.wdttImportFingerprintKey) < 32 {
		writeError(w, http.StatusServiceUnavailable, "qWDTT import fingerprint key is not configured")
		return
	}
	var in QWDTTImportPreviewRequest
	if decodeBody(w, r, &in) != nil || strings.TrimSpace(in.PanelURL) == "" || len(in.PanelURL) > 2048 || in.AdminToken == "" || len(in.AdminToken) > 1024 {
		writeError(w, http.StatusBadRequest, "panel_url and admin_token are required")
		return
	}
	preview, err := a.fetchQWDTTImportPreview(r, in.PanelURL, in.AdminToken)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not authenticate to or read the qWDTT admin API")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, preview)
}

func (a *API) adminCommitQWDTTImport(w http.ResponseWriter, r *http.Request) {
	if len(a.wdttImportFingerprintKey) < 32 {
		writeError(w, http.StatusServiceUnavailable, "qWDTT import fingerprint key is not configured")
		return
	}
	committer, ok := a.store.(WDTTImportCommitter)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "transactional qWDTT import requires PostgreSQL storage")
		return
	}
	var in QWDTTImportCommitRequest
	if decodeBody(w, r, &in) != nil || strings.TrimSpace(in.PanelURL) == "" || len(in.PanelURL) > 2048 ||
		in.AdminToken == "" || len(in.AdminToken) > 1024 || !planIDPattern.MatchString(in.PlanID) ||
		!wdttIdempotencyPattern.MatchString(in.IdempotencyKey) || len(in.SelectedSourceKeys) == 0 || len(in.SelectedSourceKeys) > 20 {
		writeError(w, http.StatusBadRequest, "invalid qWDTT import selection or commit settings")
		return
	}
	seen := make(map[string]bool, len(in.SelectedSourceKeys))
	for _, key := range in.SelectedSourceKeys {
		if !wdttFingerprintPattern.MatchString(key) || seen[key] {
			writeError(w, http.StatusBadRequest, "invalid qWDTT source selection")
			return
		}
		seen[key] = true
	}
	preview, err := a.fetchQWDTTImportPreview(r, in.PanelURL, in.AdminToken)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not authenticate to or re-read the qWDTT admin API")
		return
	}
	selected := make(map[string]bool, len(in.SelectedSourceKeys))
	for _, key := range in.SelectedSourceKeys {
		selected[key] = true
	}
	chosen := make([]wdttimport.PreviewUser, 0, len(selected))
	for _, item := range preview.Users {
		if !selected[item.SourceKey] {
			continue
		}
		if !item.Importable {
			writeError(w, http.StatusConflict, "one or more selected qWDTT clients are no longer eligible; refresh the preview")
			return
		}
		chosen = append(chosen, item)
		delete(selected, item.SourceKey)
	}
	if len(selected) != 0 || len(chosen) != len(in.SelectedSourceKeys) {
		writeError(w, http.StatusConflict, "qWDTT source selection changed; refresh the preview")
		return
	}
	actor, ok := adminIdentityFromRequest(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "administrator authentication required")
		return
	}
	_, namespace, err := qwdttImportSource(in.PanelURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid qWDTT source URL")
		return
	}
	result, err := committer.ImportWDTTAccounts(r.Context(), namespace, in.PlanID, in.IdempotencyKey, actor, adminRequestID(r), chosen)
	switch {
	case err == nil:
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusCreated, result)
	case err == ErrWDTTImportAlreadyCommitted, err == ErrWDTTImportSourceAlreadyImported:
		writeError(w, http.StatusConflict, "this qWDTT source or import batch has already been imported")
	case err == ErrWDTTImportPlanInvalid:
		writeError(w, http.StatusConflict, "selected plan is unavailable or cannot support the imported device limits and tariff")
	case err == ErrWDTTImportSelectionInvalid:
		writeError(w, http.StatusBadRequest, "selected qWDTT clients are invalid or require review")
	default:
		writeError(w, http.StatusInternalServerError, "qWDTT import transaction failed; no accounts were committed")
	}
}
