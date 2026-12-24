package accountapi

import (
 "errors"
 "encoding/json"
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

type managedAnnouncementTestStore struct {
 AccountStore
 items []ManagedAnnouncement
 audit []ManagedAnnouncementAuditEvent
 nextID int64
}
func (s *managedAnnouncementTestStore) AuthenticateAdmin(email,password string)(string,error) {
 if email!="admin@example.com"||password!="secret" { return "",errors.New("invalid credentials") }
 return "test-admin-token",nil
}
func (s *managedAnnouncementTestStore) AdminForToken(token string)(AdminIdentity,error) {
 if token!="test-admin-token" { return AdminIdentity{},errors.New("invalid token") }
 return AdminIdentity{ID:"00000000-0000-4000-8000-000000000001",Email:"admin@example.com",Role:"super_admin"},nil
}
func (s *managedAnnouncementTestStore) RevokeAdminToken(token string)error{return nil}
func (s *managedAnnouncementTestStore) BootstrapSuperAdmin(email,password string)error{return nil}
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
func (s *managedAnnouncementTestStore) ManagedAnnouncementAudit(id int64) ([]ManagedAnnouncementAuditEvent,error) {
 out:=make([]ManagedAnnouncementAuditEvent,0)
 for _,event:=range s.audit { if event.AnnouncementID==id { out=append(out,event) } }
 return out,nil
}
func (s *managedAnnouncementTestStore) CreateManagedAnnouncement(in ManagedAnnouncementInput, actor AdminIdentity)(ManagedAnnouncement,error) {
 s.nextID++
 now:=time.Now().UTC()
 item:=ManagedAnnouncement{ID:s.nextID,Title:in.Title,Body:in.Body,Enabled:in.Enabled,StartsAt:in.StartsAt,EndsAt:in.EndsAt,Priority:in.Priority,Platforms:in.Platforms,ActionURL:in.ActionURL,Mandatory:in.Mandatory,CreatedAt:now,UpdatedAt:now}
 s.items=append(s.items,item)
 action:="created";if item.Enabled{action="published"}
 s.audit=append(s.audit,ManagedAnnouncementAuditEvent{ID:int64(len(s.audit)+1),AnnouncementID:item.ID,ActorID:actor.ID,Action:action,CreatedAt:now})
 return item,nil
}
func (s *managedAnnouncementTestStore) UpdateManagedAnnouncement(id int64,in ManagedAnnouncementInput,actor AdminIdentity)(ManagedAnnouncement,error) {
 for i:=range s.items { if s.items[i].ID==id&&s.items[i].ArchivedAt==nil {
  before:=s.items[i];item:=&s.items[i];item.Title=in.Title;item.Body=in.Body;item.Enabled=in.Enabled;item.StartsAt=in.StartsAt;item.EndsAt=in.EndsAt;item.Priority=in.Priority;item.Platforms=in.Platforms;item.ActionURL=in.ActionURL;item.Mandatory=in.Mandatory;item.UpdatedAt=time.Now().UTC()
  action:="updated";if !before.Enabled&&item.Enabled{action="published"}else if before.Enabled&&!item.Enabled{action="unpublished"}
  s.audit=append(s.audit,ManagedAnnouncementAuditEvent{ID:int64(len(s.audit)+1),AnnouncementID:id,ActorID:actor.ID,Action:action,CreatedAt:item.UpdatedAt})
  return *item,nil
 } }
 return ManagedAnnouncement{},ErrManagedAnnouncementNotFound
}
func (s *managedAnnouncementTestStore) ArchiveManagedAnnouncement(id int64,actor AdminIdentity)error {
 for i:=range s.items { if s.items[i].ID==id&&s.items[i].ArchivedAt==nil {
  now:=time.Now().UTC();s.items[i].Enabled=false;s.items[i].ArchivedAt=&now;s.items[i].UpdatedAt=now
  s.audit=append(s.audit,ManagedAnnouncementAuditEvent{ID:int64(len(s.audit)+1),AnnouncementID:id,ActorID:actor.ID,Action:"archived",CreatedAt:now})
  return nil
 } }
 return ErrManagedAnnouncementNotFound
}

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

func TestAdminManagedAnnouncementCRUDAndAudit(t *testing.T) {
 store:=&managedAnnouncementTestStore{}
 handler:=NewHTTPHandlerWithAdmin(store,YooMoneyConfig{},true)
 login:=httptest.NewRequest(http.MethodPost,"/api/v1/admin/auth/login",strings.NewReader(`{"email":"admin@example.com","password":"secret"}`))
 login.Header.Set("Content-Type","application/json")
 loginRes:=httptest.NewRecorder();handler.ServeHTTP(loginRes,login)
 if loginRes.Code!=http.StatusOK { t.Fatalf("login status=%d body=%s",loginRes.Code,loginRes.Body.String()) }
 var session struct { AccessToken string `json:"access_token"` }
 if err:=json.Unmarshal(loginRes.Body.Bytes(),&session);err!=nil||session.AccessToken=="" { t.Fatalf("invalid login response: %v %s",err,loginRes.Body.String()) }
 request:=func(method,path,body string)*httptest.ResponseRecorder {
  req:=httptest.NewRequest(method,path,strings.NewReader(body));req.Header.Set("Authorization","Bearer "+session.AccessToken)
  if body!="" { req.Header.Set("Content-Type","application/json") }
  res:=httptest.NewRecorder();handler.ServeHTTP(res,req);return res
 }
 created:=request(http.MethodPost,"/api/v1/admin/announcements",`{"title":"Maintenance","body":"Service window","enabled":true,"priority":5,"platforms":["android"],"mandatory":false}`)
 if created.Code!=http.StatusCreated { t.Fatalf("create status=%d body=%s",created.Code,created.Body.String()) }
 var item ManagedAnnouncement
 if err:=json.Unmarshal(created.Body.Bytes(),&item);err!=nil||item.ID==0 { t.Fatalf("invalid created announcement: %v %s",err,created.Body.String()) }
 updated:=request(http.MethodPut,"/api/v1/admin/announcements/1",`{"title":"Maintenance updated","body":"Updated notice","enabled":false,"priority":8,"platforms":["both"],"mandatory":true}`)
 if updated.Code!=http.StatusOK { t.Fatalf("update status=%d body=%s",updated.Code,updated.Body.String()) }
 archived:=request(http.MethodPost,"/api/v1/admin/announcements/1/archive",`{}`)
 if archived.Code!=http.StatusNoContent { t.Fatalf("archive status=%d body=%s",archived.Code,archived.Body.String()) }
 history:=request(http.MethodGet,"/api/v1/admin/announcements/1/audit","")
 if history.Code!=http.StatusOK { t.Fatalf("audit status=%d body=%s",history.Code,history.Body.String()) }
 var historyResponse struct { Events []ManagedAnnouncementAuditEvent `json:"events"` }
 if err:=json.Unmarshal(history.Body.Bytes(),&historyResponse);err!=nil { t.Fatalf("invalid audit response: %v %s",err,history.Body.String()) }
 actions:=map[string]bool{}
 for _,event:=range historyResponse.Events { actions[event.Action]=true }
 if !actions["published"]||!actions["unpublished"]||!actions["archived"] { t.Fatalf("missing audit actions: %+v",historyResponse.Events) }
 if len(historyResponse.Events)!=3||historyResponse.Events[0].ActorID!=store.audit[0].ActorID { t.Fatalf("audit actor/history mismatch: %+v",historyResponse.Events) }
}

func TestAdminManagedAnnouncementAuditRequiresPermission(t *testing.T) {
 store:=&managedAnnouncementTestStore{}
 handler:=NewHTTPHandlerWithAdmin(store,YooMoneyConfig{},true)
 req:=httptest.NewRequest(http.MethodGet,"/api/v1/admin/announcements/1/audit",nil)
 res:=httptest.NewRecorder();handler.ServeHTTP(res,req)
 if res.Code!=http.StatusUnauthorized { t.Fatalf("unauthenticated audit status=%d",res.Code) }
}
