package accountapi

import (
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
)

func TestValidateManagedAnnouncement(t *testing.T) {
 now := time.Now().UTC()
 valid := ManagedAnnouncementInput{Title:"Maintenance",Body:"A service window is planned.",Platforms:[]string{"android","windows"},StartsAt:&now,Priority:10,ActionURL:"https://example.com/status"}
 if _, err := validateManagedAnnouncement(valid); err != nil { t.Fatalf("valid announcement rejected: %v", err) }
 cases := []struct{name string; mutate func(*ManagedAnnouncementInput)}{
  {"empty title",func(v *ManagedAnnouncementInput){v.Title=" "}},
  {"long title",func(v *ManagedAnnouncementInput){v.Title=strings.Repeat("x",121)}},
  {"empty body",func(v *ManagedAnnouncementInput){v.Body=""}},
  {"invalid platform",func(v *ManagedAnnouncementInput){v.Platforms=[]string{"ios"}}},
  {"both with platform",func(v *ManagedAnnouncementInput){v.Platforms=[]string{"both","android"}}},
  {"unsafe action URL",func(v *ManagedAnnouncementInput){v.ActionURL="javascript:alert(1)"}},
  {"invalid time window",func(v *ManagedAnnouncementInput){end:=now.Add(-time.Second);v.EndsAt=&end}},
  {"negative priority",func(v *ManagedAnnouncementInput){v.Priority=-1}},
 }
 for _, tc := range cases { t.Run(tc.name,func(t *testing.T){in:=valid;in.Platforms=append([]string(nil),valid.Platforms...);tc.mutate(&in);if _,err:=validateManagedAnnouncement(in);err==nil{t.Fatal("expected validation error")}}) }
}

type managedAnnouncementTestStore struct { AccountStore; items []ManagedAnnouncement }
func (s *managedAnnouncementTestStore) PublicManagedAnnouncements(platform string, now time.Time) ([]ManagedAnnouncement,error) {
 out:=make([]ManagedAnnouncement,0)
 for _,item:=range s.items {
  if !item.Enabled||item.ArchivedAt!=nil{continue}
  if item.StartsAt!=nil&&item.StartsAt.After(now){continue}
  if item.EndsAt!=nil&&!item.EndsAt.After(now){continue}
  for _,p:=range item.Platforms{if p==platform||p=="both"{out=append(out,item);break}}
 }
 return out,nil
}
func (s *managedAnnouncementTestStore) AdminManagedAnnouncements() ([]ManagedAnnouncement,error) { return s.items,nil }
func (s *managedAnnouncementTestStore) ManagedAnnouncementAudit(id int64) ([]ManagedAnnouncementAuditEvent,error) { return []ManagedAnnouncementAuditEvent{},nil }
func (s *managedAnnouncementTestStore) CreateManagedAnnouncement(in ManagedAnnouncementInput, actor AdminIdentity)(ManagedAnnouncement,error){return ManagedAnnouncement{},nil}
func (s *managedAnnouncementTestStore) UpdateManagedAnnouncement(id int64,in ManagedAnnouncementInput,actor AdminIdentity)(ManagedAnnouncement,error){return ManagedAnnouncement{},ErrManagedAnnouncementNotFound}
func (s *managedAnnouncementTestStore) ArchiveManagedAnnouncement(id int64,actor AdminIdentity)error{return ErrManagedAnnouncementNotFound}

func TestPublicManagedAnnouncementsRequiresPlatformAndFilters(t *testing.T) {
 now:=time.Now().UTC()
 store:=&managedAnnouncementTestStore{items:[]ManagedAnnouncement{
  {ID:1,Title:"Android",Enabled:true,Platforms:[]string{"android"}},
  {ID:2,Title:"Both",Enabled:true,Platforms:[]string{"both"}},
  {ID:3,Title:"Windows",Enabled:true,Platforms:[]string{"windows"}},
  {ID:4,Title:"Disabled",Enabled:false,Platforms:[]string{"both"}},
  {ID:5,Title:"Future",Enabled:true,Platforms:[]string{"both"},StartsAt:managedAnnouncementTimePtr(now.Add(time.Hour))},
  {ID:6,Title:"Expired",Enabled:true,Platforms:[]string{"both"},EndsAt:managedAnnouncementTimePtr(now.Add(-time.Hour))},
 }}
 h:=NewHTTPHandler(store)
 req:=httptest.NewRequest(http.MethodGet,"/api/v1/announcements?platform=android",nil)
 res:=httptest.NewRecorder();h.ServeHTTP(res,req)
 if res.Code!=http.StatusOK{t.Fatalf("status=%d body=%s",res.Code,res.Body.String())}
 body:=res.Body.String()
 if !strings.Contains(body,"\"Android\"")||!strings.Contains(body,"\"Both\"")||strings.Contains(body,"\"Windows\"")||strings.Contains(body,"\"Disabled\"")||strings.Contains(body,"\"Future\"")||strings.Contains(body,"\"Expired\""){t.Fatalf("unexpected filtered feed: %s",body)}
 req=httptest.NewRequest(http.MethodGet,"/api/v1/announcements",nil);res=httptest.NewRecorder();h.ServeHTTP(res,req)
 if res.Code!=http.StatusBadRequest{t.Fatalf("missing platform status=%d",res.Code)}
}

func managedAnnouncementTimePtr(v time.Time) *time.Time { return &v }
