package accountapi

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
)

var ErrAnnouncementUnavailable = errors.New("announcement storage unavailable")

type ClientAnnouncement struct {
	Enabled   bool      `json:"enabled"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	UpdatedAt time.Time `json:"updated_at,omitempty"`
}

type AnnouncementStore interface {
	CurrentAnnouncement() (ClientAnnouncement, error)
	SaveAnnouncement(ClientAnnouncement, AdminIdentity) error
}

func (s *PostgresStore) CurrentAnnouncement() (ClientAnnouncement, error) {
	var item ClientAnnouncement
	err := s.db.QueryRow(`SELECT enabled, title, body, updated_at FROM client_announcements WHERE id = 1`).
		Scan(&item.Enabled, &item.Title, &item.Body, &item.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) { return ClientAnnouncement{}, ErrAnnouncementUnavailable }
		return ClientAnnouncement{}, err
	}
	return item, nil
}

func (s *PostgresStore) SaveAnnouncement(item ClientAnnouncement, actor AdminIdentity) error {
	result, err := s.db.Exec(`UPDATE client_announcements SET enabled=$1, title=$2, body=$3, updated_by=$4::uuid, updated_at=now() WHERE id=1`,
		item.Enabled, item.Title, item.Body, actor.ID)
	if err != nil { return err }
	count, err := result.RowsAffected()
	if err != nil { return err }
	if count != 1 { return ErrAnnouncementUnavailable }
	return nil
}

func (a *API) registerPublicAnnouncementRoute(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/announcements/current", a.currentAnnouncement)
}

func (a *API) registerAdminAnnouncementRoutes(m *http.ServeMux) {
	m.Handle("GET /api/v1/admin/announcement", a.requireAdminPermission("announcements.read", http.HandlerFunc(a.adminGetAnnouncement)))
	m.Handle("PUT /api/v1/admin/announcement", a.requireAdminPermission("announcements.write", http.HandlerFunc(a.adminSaveAnnouncement)))
}

func (a *API) announcementStore(w http.ResponseWriter) (AnnouncementStore, bool) {
	store, ok := a.store.(AnnouncementStore)
	if !ok { writeError(w, http.StatusServiceUnavailable, "announcement storage is unavailable"); return nil, false }
	return store, true
}

func (a *API) currentAnnouncement(w http.ResponseWriter, _ *http.Request) {
	store, ok := a.announcementStore(w); if !ok { return }
	item, err := store.CurrentAnnouncement()
	if err != nil { writeError(w, http.StatusServiceUnavailable, "announcement is temporarily unavailable"); return }
	if !item.Enabled { item.Title = ""; item.Body = "" }
	writeJSON(w, http.StatusOK, item)
}

func (a *API) adminGetAnnouncement(w http.ResponseWriter, _ *http.Request) {
	store, ok := a.announcementStore(w); if !ok { return }
	item, err := store.CurrentAnnouncement()
	if err != nil { writeError(w, http.StatusServiceUnavailable, "could not load announcement"); return }
	writeJSON(w, http.StatusOK, item)
}

func (a *API) adminSaveAnnouncement(w http.ResponseWriter, r *http.Request) {
	store, ok := a.announcementStore(w); if !ok { return }
	var item ClientAnnouncement
	if decodeBody(w, r, &item) != nil { writeError(w, http.StatusBadRequest, "invalid announcement"); return }
	item.Title = strings.TrimSpace(item.Title)
	item.Body = strings.TrimSpace(item.Body)
	if len(item.Title) > 120 || len(item.Body) > 2000 || (item.Enabled && (item.Title == "" || item.Body == "")) {
		writeError(w, http.StatusBadRequest, "enabled announcements require a title and body; title is limited to 120 and body to 2000 characters")
		return
	}
	actor, ok := adminIdentityFromRequest(r)
	if !ok { writeError(w, http.StatusUnauthorized, "administrator authentication required"); return }
	if err := store.SaveAnnouncement(item, actor); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save announcement")
		return
	}
	saved, err := store.CurrentAnnouncement()
	if err != nil { writeError(w, http.StatusInternalServerError, "announcement saved but could not be reloaded"); return }
	writeJSON(w, http.StatusOK, saved)
}
