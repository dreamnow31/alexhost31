package accountapi

import (
 "database/sql"
 "errors"
 "net/http"
 "net/url"
 "strconv"
 "strings"
 "time"
)

var ErrManagedAnnouncementNotFound = errors.New("managed announcement not found")

type ManagedAnnouncement struct {
 ID int64 `json:"id"`
 Title string `json:"title"`
 Body string `json:"body"`
 Enabled bool `json:"enabled"`
 StartsAt *time.Time `json:"starts_at,omitempty"`
 EndsAt *time.Time `json:"ends_at,omitempty"`
 Priority int `json:"priority"`
 Platforms []string `json:"platforms"`
 ActionURL string `json:"action_url,omitempty"`
 Mandatory bool `json:"mandatory"`
 CreatedAt time.Time `json:"created_at"`
 UpdatedAt time.Time `json:"updated_at"`
 ArchivedAt *time.Time `json:"archived_at,omitempty"`
}

type ManagedAnnouncementInput struct {
 Title string `json:"title"`
 Body string `json:"body"`
 Enabled bool `json:"enabled"`
 StartsAt *time.Time `json:"starts_at,omitempty"`
 EndsAt *time.Time `json:"ends_at,omitempty"`
 Priority int `json:"priority"`
 Platforms []string `json:"platforms"`
 ActionURL string `json:"action_url,omitempty"`
 Mandatory bool `json:"mandatory"`
}

type ManagedAnnouncementStore interface {
 PublicManagedAnnouncements(string, time.Time) ([]ManagedAnnouncement, error)
 AdminManagedAnnouncements() ([]ManagedAnnouncement, error)
 CreateManagedAnnouncement(ManagedAnnouncementInput, AdminIdentity) (ManagedAnnouncement, error)
 UpdateManagedAnnouncement(int64, ManagedAnnouncementInput, AdminIdentity) (ManagedAnnouncement, error)
 ArchiveManagedAnnouncement(int64, AdminIdentity) error
}

func validateManagedAnnouncement(in ManagedAnnouncementInput) (ManagedAnnouncementInput, error) {
 in.Title = strings.TrimSpace(in.Title)
 in.Body = strings.TrimSpace(in.Body)
 in.ActionURL = strings.TrimSpace(in.ActionURL)
 if in.Title == "" || len(in.Title) > 120 { return in, errors.New("title must contain 1-120 characters") }
 if in.Body == "" || len(in.Body) > 5000 { return in, errors.New("body must contain 1-5000 characters") }
 if in.Priority < 0 || in.Priority > 1000000 { return in, errors.New("priority must be between 0 and 1000000") }
 if in.StartsAt != nil && in.EndsAt != nil && !in.EndsAt.After(*in.StartsAt) { return in, errors.New("ends_at must be later than starts_at") }
 if len(in.Platforms) == 0 { in.Platforms = []string{"both"} }
 seen := map[string]bool{}
 for _, platform := range in.Platforms {
  if platform != "android" && platform != "windows" && platform != "both" { return in, errors.New("platforms may contain android, windows, or both") }
  if seen[platform] { return in, errors.New("platforms must not contain duplicates") }
  seen[platform] = true
 }
 if seen["both"] && len(in.Platforms) != 1 { return in, errors.New("both cannot be combined with a specific platform") }
 if len(in.Platforms) > 2 { return in, errors.New("at most two platforms may be selected") }
 if in.ActionURL != "" {
  u, err := url.ParseRequestURI(in.ActionURL)
  if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil { return in, errors.New("action_url must be a valid HTTPS URL") }
  if len(in.ActionURL) > 2048 { return in, errors.New("action_url is too long") }
 }
 return in, nil
}

func (a *API) registerPublicManagedAnnouncementRoute(m *http.ServeMux) {
 m.HandleFunc("GET /api/v1/announcements", a.publicManagedAnnouncements)
}
func (a *API) registerAdminManagedAnnouncementRoutes(m *http.ServeMux) {
 m.Handle("GET /api/v1/admin/announcements", a.requireAdminPermission("announcements.read", http.HandlerFunc(a.adminListManagedAnnouncements)))
 m.Handle("POST /api/v1/admin/announcements", a.requireAdminPermission("announcements.write", http.HandlerFunc(a.adminCreateManagedAnnouncement)))
 m.Handle("PUT /api/v1/admin/announcements/{announcementID}", a.requireAdminPermission("announcements.write", http.HandlerFunc(a.adminUpdateManagedAnnouncement)))
 m.Handle("POST /api/v1/admin/announcements/{announcementID}/archive", a.requireAdminPermission("announcements.write", http.HandlerFunc(a.adminArchiveManagedAnnouncement)))
}
func (a *API) managedAnnouncementStore(w http.ResponseWriter) (ManagedAnnouncementStore, bool) {
 store, ok := a.store.(ManagedAnnouncementStore)
 if !ok { writeError(w, http.StatusServiceUnavailable, "announcement feed storage is unavailable"); return nil, false }
 return store, true
}
func (a *API) publicManagedAnnouncements(w http.ResponseWriter, r *http.Request) {
 platform := r.URL.Query().Get("platform")
 if platform != "android" && platform != "windows" { writeError(w, http.StatusBadRequest, "platform must be android or windows"); return }
 store, ok := a.managedAnnouncementStore(w); if !ok { return }
 items, err := store.PublicManagedAnnouncements(platform, time.Now().UTC())
 if err != nil { writeError(w, http.StatusServiceUnavailable, "announcements are temporarily unavailable"); return }
 writeJSON(w, http.StatusOK, map[string]any{"announcements": items})
}
func (a *API) adminListManagedAnnouncements(w http.ResponseWriter, _ *http.Request) {
 store, ok := a.managedAnnouncementStore(w); if !ok { return }
 items, err := store.AdminManagedAnnouncements()
 if err != nil { writeError(w, http.StatusServiceUnavailable, "could not load announcements"); return }
 writeJSON(w, http.StatusOK, map[string]any{"announcements": items})
}
func (a *API) adminCreateManagedAnnouncement(w http.ResponseWriter, r *http.Request) {
 store, ok := a.managedAnnouncementStore(w); if !ok { return }
 var in ManagedAnnouncementInput
 if decodeBody(w, r, &in) != nil { writeError(w, http.StatusBadRequest, "invalid announcement"); return }
 in, err := validateManagedAnnouncement(in)
 if err != nil { writeError(w, http.StatusBadRequest, err.Error()); return }
 actor, ok := adminIdentityFromRequest(r)
 if !ok { writeError(w, http.StatusUnauthorized, "administrator authentication required"); return }
 item, err := store.CreateManagedAnnouncement(in, actor)
 if err != nil { writeError(w, http.StatusInternalServerError, "could not create announcement"); return }
 writeJSON(w, http.StatusCreated, item)
}
func (a *API) adminUpdateManagedAnnouncement(w http.ResponseWriter, r *http.Request) {
 store, ok := a.managedAnnouncementStore(w); if !ok { return }
 id, err := strconv.ParseInt(r.PathValue("announcementID"), 10, 64)
 if err != nil || id < 1 { writeError(w, http.StatusBadRequest, "invalid announcement id"); return }
 var in ManagedAnnouncementInput
 if decodeBody(w, r, &in) != nil { writeError(w, http.StatusBadRequest, "invalid announcement"); return }
 in, err = validateManagedAnnouncement(in)
 if err != nil { writeError(w, http.StatusBadRequest, err.Error()); return }
 actor, ok := adminIdentityFromRequest(r)
 if !ok { writeError(w, http.StatusUnauthorized, "administrator authentication required"); return }
 item, err := store.UpdateManagedAnnouncement(id, in, actor)
 if errors.Is(err, ErrManagedAnnouncementNotFound) { writeError(w, http.StatusNotFound, "announcement not found"); return }
 if err != nil { writeError(w, http.StatusInternalServerError, "could not update announcement"); return }
 writeJSON(w, http.StatusOK, item)
}
func (a *API) adminArchiveManagedAnnouncement(w http.ResponseWriter, r *http.Request) {
 store, ok := a.managedAnnouncementStore(w); if !ok { return }
 id, err := strconv.ParseInt(r.PathValue("announcementID"), 10, 64)
 if err != nil || id < 1 { writeError(w, http.StatusBadRequest, "invalid announcement id"); return }
 actor, ok := adminIdentityFromRequest(r)
 if !ok { writeError(w, http.StatusUnauthorized, "administrator authentication required"); return }
 err = store.ArchiveManagedAnnouncement(id, actor)
 if errors.Is(err, ErrManagedAnnouncementNotFound) { writeError(w, http.StatusNotFound, "announcement not found"); return }
 if err != nil { writeError(w, http.StatusInternalServerError, "could not archive announcement"); return }
 w.WriteHeader(http.StatusNoContent)
}

type managedAnnouncementScanner interface { Scan(...any) error }
func scanManagedAnnouncement(row managedAnnouncementScanner) (ManagedAnnouncement, error) {
 var item ManagedAnnouncement
 err := row.Scan(&item.ID, &item.Title, &item.Body, &item.Enabled, &item.StartsAt, &item.EndsAt, &item.Priority, &item.Platforms, &item.ActionURL, &item.Mandatory, &item.CreatedAt, &item.UpdatedAt, &item.ArchivedAt)
 return item, err
}
const managedAnnouncementColumns = "id,title,body,is_enabled,starts_at,ends_at,priority,platforms,action_url,is_mandatory,created_at,updated_at,archived_at"
func (s *PostgresStore) PublicManagedAnnouncements(platform string, now time.Time) ([]ManagedAnnouncement, error) {
 query := "SELECT " + managedAnnouncementColumns + " FROM managed_announcements WHERE is_enabled=TRUE AND archived_at IS NULL AND (starts_at IS NULL OR starts_at <= $2) AND (ends_at IS NULL OR ends_at > $2) AND ($1 = ANY(platforms) OR 'both' = ANY(platforms)) ORDER BY priority DESC, updated_at DESC, id DESC"
 rows, err := s.db.Query(query, platform, now)
 if err != nil { return nil, err }
 defer rows.Close()
 items := make([]ManagedAnnouncement, 0)
 for rows.Next() { item, err := scanManagedAnnouncement(rows); if err != nil { return nil, err }; items = append(items, item) }
 return items, rows.Err()
}
func (s *PostgresStore) AdminManagedAnnouncements() ([]ManagedAnnouncement, error) {
 query := "SELECT " + managedAnnouncementColumns + " FROM managed_announcements ORDER BY archived_at NULLS FIRST, priority DESC, updated_at DESC, id DESC"
 rows, err := s.db.Query(query)
 if err != nil { return nil, err }
 defer rows.Close()
 items := make([]ManagedAnnouncement, 0)
 for rows.Next() { item, err := scanManagedAnnouncement(rows); if err != nil { return nil, err }; items = append(items, item) }
 return items, rows.Err()
}
func (s *PostgresStore) CreateManagedAnnouncement(in ManagedAnnouncementInput, actor AdminIdentity) (ManagedAnnouncement, error) {
 query := "INSERT INTO managed_announcements(title,body,is_enabled,starts_at,ends_at,priority,platforms,action_url,is_mandatory,created_by,updated_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::uuid,$10::uuid) RETURNING " + managedAnnouncementColumns
 row := s.db.QueryRow(query, in.Title, in.Body, in.Enabled, in.StartsAt, in.EndsAt, in.Priority, in.Platforms, in.ActionURL, in.Mandatory, actor.ID)
 item, err := scanManagedAnnouncement(row)
 return item, err
}
func (s *PostgresStore) UpdateManagedAnnouncement(id int64, in ManagedAnnouncementInput, actor AdminIdentity) (ManagedAnnouncement, error) {
 query := "UPDATE managed_announcements SET title=$1,body=$2,is_enabled=$3,starts_at=$4,ends_at=$5,priority=$6,platforms=$7,action_url=$8,is_mandatory=$9,updated_by=$10::uuid,updated_at=now() WHERE id=$11 AND archived_at IS NULL RETURNING " + managedAnnouncementColumns
 row := s.db.QueryRow(query, in.Title, in.Body, in.Enabled, in.StartsAt, in.EndsAt, in.Priority, in.Platforms, in.ActionURL, in.Mandatory, actor.ID, id)
 item, err := scanManagedAnnouncement(row)
 if errors.Is(err, sql.ErrNoRows) { return ManagedAnnouncement{}, ErrManagedAnnouncementNotFound }
 return item, err
}
func (s *PostgresStore) ArchiveManagedAnnouncement(id int64, actor AdminIdentity) error {
 result, err := s.db.Exec("UPDATE managed_announcements SET is_enabled=FALSE,archived_at=COALESCE(archived_at,now()),updated_by=$1::uuid,updated_at=now() WHERE id=$2 AND archived_at IS NULL", actor.ID, id)
 if err != nil { return err }
 n, err := result.RowsAffected()
 if err != nil { return err }
 if n != 1 { return ErrManagedAnnouncementNotFound }
 return nil
}
