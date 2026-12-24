package accountapi

import (
	"net/http"
	"net/http/httptest"
	"encoding/json"
	"testing"
)

type announcementTestStore struct {
	AccountStore
	item ClientAnnouncement
}

func (s *announcementTestStore) CurrentAnnouncement() (ClientAnnouncement, error) { return s.item, nil }
func (s *announcementTestStore) SaveAnnouncement(item ClientAnnouncement, _ AdminIdentity) error { s.item = item; return nil }

func TestPublicAnnouncementHidesDisabledContent(t *testing.T) {
	base, err := OpenStore(privateTempPath(t, "announcement-accounts.json"))
	if err != nil { t.Fatal(err) }
	store := &announcementTestStore{AccountStore: base, item: ClientAnnouncement{Enabled:false, Title:"Internal draft", Body:"This must not be public."}}
	handler := NewHTTPHandler(store)

	request := httptest.NewRequest(http.MethodGet, "/api/v1/announcements/current", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK { t.Fatalf("disabled announcement status=%d body=%s", response.Code, response.Body.String()) }
	var disabled ClientAnnouncement
	if err := json.Unmarshal(response.Body.Bytes(), &disabled); err != nil { t.Fatal(err) }
	if disabled.Enabled || disabled.Title != "" || disabled.Body != "" { t.Fatalf("disabled content leaked: %+v", disabled) }

	store.item = ClientAnnouncement{Enabled:true, Title:"Service notice", Body:"A planned maintenance window is coming."}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK { t.Fatalf("enabled announcement status=%d body=%s", response.Code, response.Body.String()) }
	var enabled ClientAnnouncement
	if err := json.Unmarshal(response.Body.Bytes(), &enabled); err != nil { t.Fatal(err) }
	if !enabled.Enabled || enabled.Title != store.item.Title || enabled.Body != store.item.Body { t.Fatalf("enabled announcement not returned: %+v", enabled) }
}
