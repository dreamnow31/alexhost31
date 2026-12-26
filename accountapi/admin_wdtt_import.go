package accountapi

import (
 "context"
 "net/http"
 "net/url"
 "strings"
 "time"

 "wg-turn-client/wdttimport"
)

type WDTTImportUsernameChecker interface { ExistingAccountUsernames(context.Context,[]string)(map[string]bool,error) }

type wdttImportPreviewResponse struct {
 wdttimport.Preview
 SupportsUserOverrides bool `json:"supports_user_overrides"`
}

func(a *API)registerWDTTImportRoutes(m *http.ServeMux) {
 m.HandleFunc("GET /admin/import/wdtt",a.adminWDTTImportPage)
 m.HandleFunc("GET /admin/import/wdtt/style.css",a.adminWDTTImportCSS)
 m.HandleFunc("GET /admin/import/wdtt/app.js",a.adminWDTTImportJS)
 m.Handle("POST /api/v1/admin/import/wdtt/preview",a.requireAdminPermission("clients.import.preview",http.HandlerFunc(a.adminPreviewWDTTImport)))
 a.registerWDTTImportCommitRoutes(m)
}

func(a *API)adminPreviewWDTTImport(w http.ResponseWriter,r *http.Request) {
 if len(a.wdttImportFingerprintKey)<32 {writeError(w,http.StatusServiceUnavailable,"WDTT import fingerprint key is not configured");return}
 checker,ok:=a.store.(WDTTImportUsernameChecker)
 if !ok {writeError(w,http.StatusServiceUnavailable,"WDTT import requires PostgreSQL account storage");return}
 var in struct {
  PanelURL string `json:"panel_url"`
  Username string `json:"username"`
  Password string `json:"password"`
 }
 if decodeBody(w,r,&in)!=nil||strings.TrimSpace(in.PanelURL)==""||len(in.PanelURL)>2048||strings.TrimSpace(in.Username)==""||len(in.Username)>128||in.Password==""||len(in.Password)>1024 {
  writeError(w,http.StatusBadRequest,"panel_url, username, and password are required");return
 }
 client,err:=wdttimport.NewClient(in.PanelURL,strings.TrimSpace(in.Username),in.Password,nil)
 if err!=nil {writeError(w,http.StatusBadRequest,"invalid WDTT panel connection settings");return}
 parsed,err:=url.Parse(strings.TrimSpace(in.PanelURL))
 if err!=nil {writeError(w,http.StatusBadRequest,"invalid WDTT panel URL");return}
 namespace:=parsed.Scheme+"://"+parsed.Host+strings.TrimRight(parsed.EscapedPath(),"/")
 if len(namespace)>512 {writeError(w,http.StatusBadRequest,"WDTT panel URL path is too long");return}
 ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
 users,err:=client.FetchUsers(ctx)
 if err!=nil {writeError(w,http.StatusBadGateway,"could not authenticate to or read the WDTT panel");return}
 preview,err:=wdttimport.BuildPreview(users,wdttimport.ImportPolicy{
  Now:time.Now().UTC(),SourceNamespace:namespace,FingerprintKey:a.wdttImportFingerprintKey,
 })
 if err!=nil {writeError(w,http.StatusInternalServerError,"could not build WDTT import preview");return}
 usernames:=make([]string,0,len(preview.Users))
 for _,item:=range preview.Users {if item.Username!="" {usernames=append(usernames,item.Username)}}
 existing,checkErr:=checker.ExistingAccountUsernames(ctx,usernames)
 if checkErr!=nil {writeError(w,http.StatusServiceUnavailable,"could not check existing AlexHost31 accounts");return}
 for i:=range preview.Users {
  item:=&preview.Users[i]
  if item.Username!=""&&existing[item.Username] {item.Importable=false;item.Warnings=append(item.Warnings,"generated AlexHost31 username already exists")}
 }
 preview.Importable=0
 for _,item:=range preview.Users {if item.Importable {preview.Importable++}}
 writeJSON(w,http.StatusOK,wdttImportPreviewResponse{Preview:preview,SupportsUserOverrides:true})
}

