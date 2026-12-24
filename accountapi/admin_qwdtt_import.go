package accountapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"wg-turn-client/wdttimport"
)

type QWDTTImportPreviewRequest struct {
	SourceURL string `json:"source_url"`
	Passwords map[string]json.RawMessage `json:"passwords"`
}

type QWDTTImportCommitRequest struct {
	SourceURL string `json:"source_url"`
	Passwords map[string]json.RawMessage `json:"passwords"`
	SnapshotToken string `json:"snapshot_token"`
	PlanID string `json:"plan_id"`
	IdempotencyKey string `json:"idempotency_key"`
	SelectedSourceKeys []string `json:"selected_source_keys"`
}

func (a *API) registerQWDTTImportRoutes(m *http.ServeMux) {
	m.Handle("POST /api/v1/admin/import/qwdtt/preview", a.requireAdminPermission("clients.import.preview", http.HandlerFunc(a.adminPreviewQWDTTImport)))
	m.Handle("POST /api/v1/admin/import/qwdtt/commit", a.requireAdminPermission("clients.import.commit", http.HandlerFunc(a.adminCommitQWDTTImport)))
}

func qwdttImportNamespace(sourceURL string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(sourceURL))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", ErrWDTTImportSelectionInvalid
	}
	hostname := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if hostname == "" {
		return "", ErrWDTTImportSelectionInvalid
	}
	port := parsed.Port()
	if port == "443" {
		port = ""
	}
	host := hostname
	if port != "" {
		host = net.JoinHostPort(hostname, port)
	} else if strings.Contains(hostname, ":") {
		host = "[" + hostname + "]"
	}
	namespace := "qwdtt+https://" + host + strings.TrimRight(parsed.EscapedPath(), "/")
	if len(namespace) > 512 {
		return "", ErrWDTTImportSelectionInvalid
	}
	return namespace, nil
}

func decodeQWDTTImportBody(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, wdttimport.QWDTTBackupMaxRequestBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return err
	}
	return nil
}

func qwdttSnapshotToken(namespace string, passwords map[string]json.RawMessage, key []byte) (string, error) {
	encoded, err := json.Marshal(passwords)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte("qwdtt-file-snapshot-v1\x00"))
	_, _ = mac.Write([]byte(namespace))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write(encoded)
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func (a *API) fetchQWDTTFilePreview(r *http.Request, sourceURL string, passwords map[string]json.RawMessage) (wdttimport.Preview, error) {
	namespace, err := qwdttImportNamespace(sourceURL)
	if err != nil {
		return wdttimport.Preview{}, err
	}
	if len(passwords) == 0 {
		return wdttimport.Preview{}, ErrWDTTImportSelectionInvalid
	}
	encoded, err := json.Marshal(struct {
		Passwords map[string]json.RawMessage `json:"passwords"`
	}{Passwords: passwords})
	if err != nil {
		return wdttimport.Preview{}, err
	}
	users, err := wdttimport.ParseQWDTTBackup(encoded)
	if err != nil {
		return wdttimport.Preview{}, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	preview, err := wdttimport.BuildPreview(users, wdttimport.ImportPolicy{
		Now: time.Now().UTC(),
		SourceNamespace: namespace,
		SourceSystem: "qwdtt",
		SourceVersion: "qwdtt-passwords-json",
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
	preview.SnapshotToken, err = qwdttSnapshotToken(namespace, passwords, a.wdttImportFingerprintKey)
	if err != nil {
		return wdttimport.Preview{}, err
	}
	return preview, nil
}

func (a *API) adminPreviewQWDTTImport(w http.ResponseWriter, r *http.Request) {
	if len(a.wdttImportFingerprintKey) < 32 {
		writeError(w, http.StatusServiceUnavailable, "qWDTT import fingerprint key is not configured")
		return
	}
	var in QWDTTImportPreviewRequest
	if decodeQWDTTImportBody(w, r, &in) != nil || strings.TrimSpace(in.SourceURL) == "" || len(in.SourceURL) > 2048 || len(in.Passwords) == 0 {
		writeError(w, http.StatusBadRequest, "source_url and a sanitized qWDTT passwords object are required")
		return
	}
	preview, err := a.fetchQWDTTFilePreview(r, in.SourceURL, in.Passwords)
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not validate the qWDTT passwords backup")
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
	if decodeQWDTTImportBody(w, r, &in) != nil || strings.TrimSpace(in.SourceURL) == "" || len(in.SourceURL) > 2048 ||
		len(in.Passwords) == 0 || !wdttFingerprintPattern.MatchString(in.SnapshotToken) ||
		!planIDPattern.MatchString(in.PlanID) || !wdttIdempotencyPattern.MatchString(in.IdempotencyKey) ||
		len(in.SelectedSourceKeys) == 0 || len(in.SelectedSourceKeys) > 20 {
		writeError(w, http.StatusBadRequest, "invalid qWDTT backup, snapshot, or commit selection")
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
	preview, err := a.fetchQWDTTFilePreview(r, in.SourceURL, in.Passwords)
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not validate the qWDTT passwords backup")
		return
	}
	if !hmac.Equal([]byte(preview.SnapshotToken), []byte(in.SnapshotToken)) {
		writeError(w, http.StatusConflict, "qWDTT backup changed after preview; refresh the preview")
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
			writeError(w, http.StatusConflict, "one or more selected qWDTT clients are not eligible; refresh the preview")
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
	namespace, err := qwdttImportNamespace(in.SourceURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid qWDTT source namespace")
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
