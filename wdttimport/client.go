package wdttimport

import (
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net/http"
 "net/http/cookiejar"
 "net/url"
 "strings"
 "time"
)

const maxResponseBytes = 4 << 20

type Client struct { baseURL *url.URL; username, password string; http *http.Client }
type envelope struct { Success bool `json:"success"`; Object json.RawMessage `json:"obj"` }
type usersResponse struct { Users []User `json:"users"` }

// User models the documented WDTT panel API. Password is a legacy source
// identifier only; it is never returned in a preview or used as an AlexHost31
// authentication credential.
type User struct {
 Password string `json:"password"` // WDTT masks this field in the API; never use it as an account key.
 PasswordKey string `json:"password_key"`
 SourceSystem string `json:"-"`
 SourceVersion string `json:"-"`
 SourceVkHash string `json:"-"`
 SourcePorts string `json:"-"`
 SourceActiveDevices int `json:"-"`
 IsMain bool `json:"is_main"`
 Comment string `json:"comment"`
 DeviceIDs []string `json:"device_ids"`
 DevicesBound int `json:"devices_bound"`
 MaxDevices int `json:"max_devices"`
 Active *bool `json:"active"`
 ExpiresAt int64 `json:"expires_at"`
 ExpiresLabel string `json:"expires"`
 TotalGB float64 `json:"total_gb"`
 TotalBytes int64 `json:"total_bytes"`
 TrafficUsedBytes int64 `json:"traffic_used_bytes"`
 TrafficUsed int64 `json:"traffic_used"`
 DownBytes int64 `json:"down_bytes"`
 UpBytes int64 `json:"up_bytes"`
 MaxDownMbps float64 `json:"max_down_mbps"`
 MaxUpMbps float64 `json:"max_up_mbps"`
 TrafficUsedFmt string `json:"traffic_used_fmt"`
}

func NewClient(baseURL, username, password string, supplied *http.Client) (*Client,error) {
 if strings.TrimSpace(username)=="" || password=="" { return nil,errors.New("WDTT panel credentials are required") }
 u,err:=url.Parse(strings.TrimSpace(baseURL))
 if err!=nil || u.Scheme!="https" || u.Host=="" || u.User!=nil || u.RawQuery!="" || u.Fragment!="" {
  return nil,errors.New("WDTT panel URL must be HTTPS without credentials, query, or fragment")
 }
 u.Path=strings.TrimRight(u.Path,"/")
 var hc *http.Client
 if supplied==nil {
  jar,_:=cookiejar.New(nil)
  hc=&http.Client{Jar:jar,Timeout:12*time.Second}
 } else {
  copyClient:=*supplied
  if copyClient.Timeout==0 { copyClient.Timeout=12*time.Second }
  hc=&copyClient
  if hc.Jar==nil { jar,_:=cookiejar.New(nil); hc.Jar=jar }
 }
 previous:=hc.CheckRedirect
 hc.CheckRedirect=func(req *http.Request,via []*http.Request)error {
  if len(via)>=3 || req.URL.Scheme!="https" || req.URL.User!=nil || !strings.EqualFold(req.URL.Host,u.Host) { return errors.New("unsafe WDTT redirect") }
  if previous!=nil { return previous(req,via) }
  return nil
 }
 return &Client{baseURL:u,username:username,password:password,http:hc},nil
}

// FetchUsers performs read-only login and reads GET /panel/api/users.
func (c *Client) FetchUsers(ctx context.Context)([]User,error) {
 form:=url.Values{"username":{c.username},"password":{c.password}}
 req,err:=http.NewRequestWithContext(ctx,http.MethodPost,c.endpoint("login"),strings.NewReader(form.Encode()))
 if err!=nil { return nil,errors.New("could not create WDTT login request") }
 req.Header.Set("Content-Type","application/x-www-form-urlencoded")
 if _,err=c.doEnvelope(req); err!=nil { return nil,fmt.Errorf("WDTT authentication failed: %w",err) }
 target,_:=url.Parse(c.endpoint("login"))
 session:=false
 for _,cookie:=range c.http.Jar.Cookies(target) { if cookie.Name=="wdtt-panel" && cookie.Value!="" { session=true;break } }
 if !session { return nil,errors.New("WDTT login did not establish a panel session") }
 req,err=http.NewRequestWithContext(ctx,http.MethodGet,c.endpoint("panel/api/users"),nil)
 if err!=nil { return nil,errors.New("could not create WDTT users request") }
 raw,err:=c.doEnvelope(req)
 if err!=nil { return nil,fmt.Errorf("could not read WDTT users: %w",err) }
 var result usersResponse
 if json.Unmarshal(raw,&result)!=nil { return nil,errors.New("WDTT users response has an invalid format") }
 if result.Users==nil { result.Users=[]User{} }
 return result.Users,nil
}

func(c *Client)endpoint(path string)string { u:=*c.baseURL;u.Path=strings.TrimRight(u.Path,"/")+"/"+strings.TrimLeft(path,"/");return u.String() }
func(c *Client)doEnvelope(req *http.Request)(json.RawMessage,error) {
 req.Header.Set("Accept","application/json")
 resp,err:=c.http.Do(req);if err!=nil{return nil,errors.New("WDTT panel request failed")}
 defer resp.Body.Close()
 if resp.StatusCode<200||resp.StatusCode>=300{return nil,fmt.Errorf("WDTT panel returned HTTP %d",resp.StatusCode)}
 body,err:=io.ReadAll(io.LimitReader(resp.Body,maxResponseBytes+1))
 if err!=nil||len(body)>maxResponseBytes{return nil,errors.New("WDTT panel response is unreadable or too large")}
 var e envelope
 if json.Unmarshal(body,&e)!=nil{return nil,errors.New("WDTT panel returned invalid JSON")}
 if !e.Success{return nil,errors.New("WDTT panel rejected the request")}
 if len(e.Object)==0||!json.Valid(e.Object){return nil,errors.New("WDTT panel response is missing its object")}
 return e.Object,nil
}
