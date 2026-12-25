package regionagent

import (
 "bytes"
 "context"
 "crypto/hmac"
 "crypto/sha256"
 "crypto/subtle"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net/http"
 "os"
 "os/exec"
 "path/filepath"
 "regexp"
 "strconv"
 "strings"
 "sync"
 "time"
)

const passwordAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789"
var accountRefPattern = regexp.MustCompile("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")
var trafficSessionIDPattern = regexp.MustCompile("^[A-Za-z0-9_-]{20,64}$")

type Config struct {
 RegionID string
 AuthToken string
 AccountKey []byte
 ConfigDir string
 AdminBinary string
 ClientConfigAdapter ClientConfigurationAdapter
}

type AdminPassword struct {
 Password string `json:"password"`
 Ports string `json:"ports"`
 Status string `json:"status"`
 ExpiresAt int64 `json:"expires_at"`
 DownBytes int64 `json:"down_bytes"`
 UpBytes int64 `json:"up_bytes"`
 TrafficGeneration int64 `json:"traffic_generation"`
 TrafficSessionID string `json:"traffic_session_id"`
 TrafficHistory []AdminTrafficGenerationSnapshot `json:"traffic_history"`
}
type AdminDeletedTrafficCredential struct {
 TrafficSessionID string `json:"traffic_session_id"`
 TrafficHistory []AdminTrafficGenerationSnapshot `json:"traffic_history"`
}

type AdminTrafficGenerationSnapshot struct {
 Generation int64 `json:"generation"`
 DownBytes int64 `json:"down_bytes"`
 UpBytes int64 `json:"up_bytes"`
 ObservedAt int64 `json:"observed_at"`
}

type AdminServer struct {
 PublicIP string `json:"public_ip"`
 EffectivePublicIP string `json:"effective_public_ip"`
 DefaultPorts string `json:"default_ports"`
 ActivePasswordCount int `json:"active_password_count"`
 ActiveConnections int `json:"active_connections"`
 MaxPasswords int `json:"max_passwords"`
 CPUPercent float64 `json:"cpu_percent"`
 MemoryPercent float64 `json:"memory_percent"`
 WDTTPlusVersion string `json:"wdtt_plus_version"`
}
type AdminResponse struct {
 OK bool `json:"ok"`
 Code string `json:"code"`
 Message string `json:"message"`
 Password *AdminPassword `json:"password"`
 Passwords []AdminPassword `json:"passwords"`
 DeletedTraffic map[string]AdminDeletedTrafficCredential `json:"deleted_traffic"`
 Server *AdminServer `json:"server"`
}
type AdminExecutor interface { Execute(context.Context,[]string)(AdminResponse,error) }

type ProvisionRequest struct {
 AccountRef string `json:"account_ref"`
 ExpiresAt int64 `json:"expires_at"`
}
type AccountTrafficSnapshot struct {
 AccountRef string `json:"account_ref"`
 TrafficSessionID string `json:"traffic_session_id"`
 CounterGeneration int64 `json:"counter_generation"`
 UploadedBytes int64 `json:"uploaded_bytes"`
 DownloadedBytes int64 `json:"downloaded_bytes"`
 ObservedAt time.Time `json:"observed_at"`
}

type AccountResponse struct {
 AccountRef string `json:"account_ref"`
 ClientPassword string `json:"client_password"`
 Ports string `json:"ports"`
 PublicIP string `json:"public_ip,omitempty"`
 ExpiresAt int64 `json:"expires_at"`
 Status string `json:"status"`
}
type accountActionRequest struct { AccountRef string `json:"account_ref"` }

const AgentVersion = "1.3.0"
const ContractVersion = "2"

type CapabilityResponse struct {
 RegionID string `json:"region_id"`
 AgentVersion string `json:"agent_version"`
 ContractVersion string `json:"contract_version"`
 Protocols []AdapterCapability `json:"protocols"`
}
type AdapterCapability struct {
 Mode string `json:"mode"`
 AdapterVersion string `json:"adapter_version"`
 Verified bool `json:"verified"`
}

type Handler struct {
 cfg Config
 tokenHash [32]byte
 executor AdminExecutor
 configAdapter ClientConfigurationAdapter
 mu sync.Mutex
}

func NewHandler(cfg Config, executor AdminExecutor)(http.Handler,error){
 cfg.AuthToken=strings.TrimSpace(cfg.AuthToken)
 if len(cfg.AuthToken)<32||len(cfg.AuthToken)>256{return nil,errors.New("region agent auth token must contain 32-256 characters")}
 if len(cfg.AccountKey)<32{return nil,errors.New("region account derivation key must contain at least 32 bytes")}
 if strings.TrimSpace(cfg.ConfigDir)==""||strings.TrimSpace(cfg.AdminBinary)==""{return nil,errors.New("WDTT config directory and admin binary are required")}
 if executor==nil{executor=&LocalAdminExecutor{ConfigDir:cfg.ConfigDir,AdminBinary:cfg.AdminBinary}}
 h:=&Handler{cfg:cfg,executor:executor,configAdapter:cfg.ClientConfigAdapter,tokenHash:sha256.Sum256([]byte(cfg.AuthToken))}
 mux:=http.NewServeMux()
 mux.HandleFunc("GET /healthz",h.health)
 mux.HandleFunc("GET /v1/capabilities",h.capabilities)
 mux.HandleFunc("POST /v1/accounts/provision",h.provision)
 mux.HandleFunc("POST /v1/accounts/deactivate",h.deactivate)
 mux.HandleFunc("POST /v1/accounts/activate",h.activate)
 mux.HandleFunc("GET /v1/accounts/{accountRef}/connection",h.connection)
 mux.HandleFunc("GET /v1/accounts/{accountRef}/traffic",h.traffic)
 mux.HandleFunc("POST /v1/configurations/{configurationID}/{operation}",h.clientConfigurationOperation)
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if r.URL.Path!="/healthz"{
   const prefix="Bearer "
   authorization:=r.Header.Get("Authorization")
   supplied:=strings.TrimSpace(strings.TrimPrefix(authorization,prefix))
   got:=sha256.Sum256([]byte(supplied))
   if !strings.HasPrefix(authorization,prefix)||subtle.ConstantTimeCompare(got[:],h.tokenHash[:])!=1{writeError(w,http.StatusUnauthorized,"region agent authentication required");return}
  }
  mux.ServeHTTP(w,r)
 }),nil
}

func(h *Handler)health(w http.ResponseWriter,_ *http.Request){writeJSON(w,http.StatusOK,map[string]string{"status":"ok"})}
func(h *Handler)capabilities(w http.ResponseWriter,_ *http.Request){
 // Advertise only adapters explicitly supplied and verified by the operator.
 protocols:=[]AdapterCapability{}
 if h.configAdapter!=nil { protocols=h.configAdapter.Capabilities() }
 writeJSON(w,http.StatusOK,CapabilityResponse{RegionID:h.cfg.RegionID,AgentVersion:AgentVersion,ContractVersion:ContractVersion,Protocols:protocols})
}
func(h *Handler)provision(w http.ResponseWriter,r *http.Request){
 var in ProvisionRequest
 if decodeJSON(w,r,&in)!=nil||!validAccountRef(in.AccountRef)||in.ExpiresAt<0||(in.ExpiresAt>0&&in.ExpiresAt<=time.Now().Unix()){writeError(w,http.StatusBadRequest,"invalid account provisioning request");return}
 result,e:=h.ensureAccount(r.Context(),in.AccountRef,in.ExpiresAt)
 if e!=nil{writeError(w,http.StatusUnprocessableEntity,"regional account provisioning failed");return}
 writeJSON(w,http.StatusOK,result)
}
func(h *Handler)deactivate(w http.ResponseWriter,r *http.Request){h.accountAction(w,r,"deactivate")}
func(h *Handler)activate(w http.ResponseWriter,r *http.Request){h.accountAction(w,r,"activate")}
func(h *Handler)accountAction(w http.ResponseWriter,r *http.Request,action string){
 var in accountActionRequest
 if decodeJSON(w,r,&in)!=nil||!validAccountRef(in.AccountRef){writeError(w,http.StatusBadRequest,"invalid account reference");return}
 password:=deriveClientPassword(h.cfg.AccountKey,in.AccountRef)
 h.mu.Lock();defer h.mu.Unlock()
 _,e:=h.executor.Execute(r.Context(),[]string{action,password})
 if e!=nil{writeError(w,http.StatusUnprocessableEntity,"regional account action failed");return}
 status:="disabled";if action=="activate"{status="active"}
 writeJSON(w,http.StatusOK,map[string]string{"account_ref":in.AccountRef,"status":status})
}
func(h *Handler)connection(w http.ResponseWriter,r *http.Request){
 accountRef:=r.PathValue("accountRef")
 if !validAccountRef(accountRef){writeError(w,http.StatusBadRequest,"invalid account reference");return}
 result,e:=h.accountDetails(r.Context(),accountRef)
 if e!=nil{writeError(w,http.StatusNotFound,"regional account not found");return}
 writeJSON(w,http.StatusOK,result)
}
func(h *Handler)traffic(w http.ResponseWriter,r *http.Request){
 accountRef:=r.PathValue("accountRef")
 if !validAccountRef(accountRef){writeError(w,http.StatusBadRequest,"invalid account reference");return}
 result,e:=h.accountTraffic(r.Context(),accountRef)
 if e!=nil{writeError(w,http.StatusNotFound,"regional traffic snapshot unavailable");return}
 writeJSON(w,http.StatusOK,result)
}
func(h *Handler)accountTraffic(ctx context.Context,accountRef string)(AccountTrafficSnapshot,error){
 password:=deriveClientPassword(h.cfg.AccountKey,accountRef)
 h.mu.Lock();defer h.mu.Unlock()
 result,e:=h.executor.Execute(ctx,[]string{"details",password})
 if e!=nil{return AccountTrafficSnapshot{},e}
 if result.Password==nil{return AccountTrafficSnapshot{},errors.New("regional admin response omitted client")}
 entry:=result.Password
 if !trafficSessionIDPattern.MatchString(entry.TrafficSessionID)||entry.TrafficGeneration<0||entry.DownBytes<0||entry.UpBytes<0{
  return AccountTrafficSnapshot{},errors.New("regional admin response has invalid traffic counters")
 }
 return AccountTrafficSnapshot{
  AccountRef:accountRef,
  TrafficSessionID:entry.TrafficSessionID,
  CounterGeneration:entry.TrafficGeneration,
  UploadedBytes:entry.UpBytes,
  DownloadedBytes:entry.DownBytes,
  ObservedAt:time.Now().UTC(),
 },nil
}
// ReadAccountTrafficSnapshots takes one authenticated local admin list snapshot
// and selects only credentials derived from the central region binding list.
func trafficCredentialHistoryKey(password string) string {
 sum:=sha256.Sum256([]byte(password))
 return fmt.Sprintf("%x",sum[:])
}

func ReadAccountTrafficSnapshots(ctx context.Context, executor AdminExecutor, accountKey []byte, accountRefs []string) ([]TrafficObservation,error) {
 if executor==nil||len(accountKey)<32{return nil,errors.New("invalid regional traffic read request")}
 for _,accountRef:=range accountRefs{if !validAccountRef(accountRef){return nil,errors.New("central region binding returned an invalid account reference")}}
 response,err:=executor.Execute(ctx,[]string{"list"})
 if err!=nil{return nil,err}
 byPassword:=make(map[string]AdminPassword,len(response.Passwords))
 for _,entry:=range response.Passwords{if entry.Password!=""{byPassword[entry.Password]=entry}}
 observations:=make([]TrafficObservation,0,len(accountRefs))
 observedAt:=time.Now().UTC()
 for _,accountRef:=range accountRefs{
  if !validAccountRef(accountRef){return nil,errors.New("central region binding returned an invalid account reference")}
  password:=deriveClientPassword(accountKey,accountRef)
  entry,active:=byPassword[password]
  if active {
   if !trafficSessionIDPattern.MatchString(entry.TrafficSessionID)||entry.TrafficGeneration<0||entry.DownBytes<0||entry.UpBytes<0{
    return nil,fmt.Errorf("regional admin list has invalid traffic counters for account %s",accountRef)
   }
   for _,history:=range entry.TrafficHistory {
    if history.Generation<0||history.Generation>=entry.TrafficGeneration||history.DownBytes<0||history.UpBytes<0||history.ObservedAt<=0 {
     return nil,fmt.Errorf("regional admin list has invalid reset history for account %s",accountRef)
    }
    observations=append(observations,TrafficObservation{
     RemoteAccountRef:accountRef,TrafficSessionID:entry.TrafficSessionID,
     CounterGeneration:history.Generation,UploadedBytes:history.UpBytes,
     DownloadedBytes:history.DownBytes,ObservedAt:time.Unix(history.ObservedAt,0).UTC(),Finalized:true,
    })
   }
   observations=append(observations,TrafficObservation{
    RemoteAccountRef:accountRef,TrafficSessionID:entry.TrafficSessionID,
    CounterGeneration:entry.TrafficGeneration,UploadedBytes:entry.UpBytes,
    DownloadedBytes:entry.DownBytes,ObservedAt:observedAt,
   })
  }
  if deleted,ok:=response.DeletedTraffic[trafficCredentialHistoryKey(password)];ok {
   if !trafficSessionIDPattern.MatchString(deleted.TrafficSessionID){return nil,fmt.Errorf("regional admin list has invalid deleted session for account %s",accountRef)}
   for _,history:=range deleted.TrafficHistory {
    if history.Generation<0||history.DownBytes<0||history.UpBytes<0||history.ObservedAt<=0{
     return nil,fmt.Errorf("regional admin list has invalid deleted traffic history for account %s",accountRef)
    }
    observations=append(observations,TrafficObservation{
     RemoteAccountRef:accountRef,TrafficSessionID:deleted.TrafficSessionID,
     CounterGeneration:history.Generation,UploadedBytes:history.UpBytes,
     DownloadedBytes:history.DownBytes,ObservedAt:time.Unix(history.ObservedAt,0).UTC(),Finalized:true,
    })
   }
  }
 }
 return observations,nil
}

// AcknowledgeTrafficGeneration removes a finalized local reset snapshot only
// after the central API has acknowledged its cumulative report.
func AcknowledgeTrafficGeneration(ctx context.Context,executor AdminExecutor,accountKey []byte,snapshot TrafficSnapshot)error{
 if executor==nil||len(accountKey)<32||!validAccountRef(snapshot.RemoteAccountRef)||
  !trafficSessionIDPattern.MatchString(snapshot.TrafficSessionID)||snapshot.CounterGeneration<0||
  snapshot.UploadedBytes<0||snapshot.DownloadedBytes<0{
  return errors.New("invalid traffic generation acknowledgement")
 }
 password:=deriveClientPassword(accountKey,snapshot.RemoteAccountRef)
 _,err:=executor.Execute(ctx,[]string{
  "ack-traffic-generation",
  "--password="+password,
  "--session-id="+snapshot.TrafficSessionID,
  "--generation="+strconv.FormatInt(snapshot.CounterGeneration,10),
  "--uploaded-bytes="+strconv.FormatInt(snapshot.UploadedBytes,10),
  "--downloaded-bytes="+strconv.FormatInt(snapshot.DownloadedBytes,10),
 })
 return err
}

// ReadAccountTrafficSnapshot reads trusted counters from the local WDTT admin
// interface. The derived client password is used only for the local details
// command and is never included in the returned observation.
func ReadAccountTrafficSnapshot(ctx context.Context, executor AdminExecutor, accountKey []byte, accountRef string) (TrafficObservation,error) {
 if executor==nil||len(accountKey)<32||!validAccountRef(accountRef){return TrafficObservation{},errors.New("invalid regional traffic read request")}
 password:=deriveClientPassword(accountKey,accountRef)
 result,err:=executor.Execute(ctx,[]string{"details",password})
 if err!=nil{return TrafficObservation{},err}
 if result.Password==nil{return TrafficObservation{},errors.New("regional admin response omitted client")}
 entry:=result.Password
 if !trafficSessionIDPattern.MatchString(entry.TrafficSessionID)||entry.TrafficGeneration<0||entry.DownBytes<0||entry.UpBytes<0{
  return TrafficObservation{},errors.New("regional admin response has invalid traffic counters")
 }
 return TrafficObservation{
  RemoteAccountRef:accountRef,
  TrafficSessionID:entry.TrafficSessionID,
  CounterGeneration:entry.TrafficGeneration,
  UploadedBytes:entry.UpBytes,
  DownloadedBytes:entry.DownBytes,
  ObservedAt:time.Now().UTC(),
 },nil
}

func(h *Handler)ensureAccount(ctx context.Context,accountRef string,expiresAt int64)(AccountResponse,error){
 password:=deriveClientPassword(h.cfg.AccountKey,accountRef)
 h.mu.Lock();defer h.mu.Unlock()
 list,e:=h.executor.Execute(ctx,[]string{"list"});if e!=nil{return AccountResponse{},e}
 exists:=false
 for _,item:=range list.Passwords{if item.Password==password{exists=true;break}}
 if exists{
  if _,e=h.executor.Execute(ctx,[]string{"set-expiry","--password="+password,"--expires-at="+strconv.FormatInt(expiresAt,10)});e!=nil{return AccountResponse{},e}
  if _,e=h.executor.Execute(ctx,[]string{"activate",password});e!=nil{return AccountResponse{},e}
 }else{
  args:=[]string{"create","--client-password="+password,"--expires-at="+strconv.FormatInt(expiresAt,10),"--label=AlexHost31"}
  if _,e=h.executor.Execute(ctx,args);e!=nil{return AccountResponse{},e}
 }
 return h.accountDetailsLocked(ctx,accountRef,password)
}
func(h *Handler)accountDetails(ctx context.Context,accountRef string)(AccountResponse,error){
 password:=deriveClientPassword(h.cfg.AccountKey,accountRef)
 h.mu.Lock();defer h.mu.Unlock()
 return h.accountDetailsLocked(ctx,accountRef,password)
}
func(h *Handler)accountDetailsLocked(ctx context.Context,accountRef,password string)(AccountResponse,error){
 result,e:=h.executor.Execute(ctx,[]string{"details",password});if e!=nil{return AccountResponse{},e}
 if result.Password==nil{return AccountResponse{},errors.New("regional admin response omitted client")}
 response:=AccountResponse{AccountRef:accountRef,ClientPassword:password,Ports:result.Password.Ports,ExpiresAt:result.Password.ExpiresAt,Status:result.Password.Status}
 if result.Server!=nil{response.PublicIP=result.Server.EffectivePublicIP;if response.PublicIP==""{response.PublicIP=result.Server.PublicIP}}
 return response,nil
}
func validAccountRef(v string)bool{return accountRefPattern.MatchString(strings.TrimSpace(v))}
func deriveClientPassword(key []byte,accountRef string)string{
 mac:=hmac.New(sha256.New,key);_,_=mac.Write([]byte("alexhost31-region-account:"+strings.ToLower(accountRef)))
 sum:=mac.Sum(nil);out:=make([]byte,16)
 for i:=range out{out[i]=passwordAlphabet[int(sum[i])%len(passwordAlphabet)]}
 return string(out)
}

type LocalAdminExecutor struct {ConfigDir string;AdminBinary string}
type adminRequest struct {MainPassword string `json:"main_password"`;Args []string `json:"args"`}
func(e *LocalAdminExecutor)Execute(ctx context.Context,args []string)(AdminResponse,error){
 if len(args)==0{return AdminResponse{},errors.New("admin command is required")}
 password,err:=readMainPassword(e.ConfigDir);if err!=nil{return AdminResponse{},err}
 request,err:=json.Marshal(adminRequest{MainPassword:password,Args:args});if err!=nil{return AdminResponse{},err}
 runCtx,cancel:=context.WithTimeout(ctx,90*time.Second);defer cancel()
 cmd:=exec.CommandContext(runCtx,e.AdminBinary,"admin","--config-dir",e.ConfigDir,"--request-stdin")
 cmd.Stdin=bytes.NewReader(request)
 var stdout bytes.Buffer
 cmd.Stdout=&stdout
 cmd.Stderr=io.Discard
 runErr:=cmd.Run()
 if stdout.Len()>2<<20{return AdminResponse{},errors.New("WDTT admin response exceeds size limit")}
 var response AdminResponse
 if err:=json.Unmarshal(stdout.Bytes(),&response);err!=nil{
  if runErr!=nil{return AdminResponse{},fmt.Errorf("WDTT admin command failed: %w",runErr)}
  return AdminResponse{},fmt.Errorf("decode WDTT admin response: %w",err)
 }
 if runErr!=nil||!response.OK{
  message:=strings.TrimSpace(response.Message);if message==""{message="WDTT admin command failed"}
  return response,errors.New(message)
 }
 return response,nil
}
func readMainPassword(configDir string)(string,error){
 dirInfo,err:=os.Lstat(configDir)
 if err!=nil{return "",fmt.Errorf("inspect WDTT config directory: %w",err)}
 if !dirInfo.IsDir()||dirInfo.Mode()&os.ModeSymlink!=0||dirInfo.Mode().Perm()&0077!=0{return "",errors.New("WDTT config directory must be a private non-symlink directory")}
 path:=filepath.Join(configDir,"passwords.json")
 info,err:=os.Lstat(path);if err!=nil{return "",fmt.Errorf("inspect WDTT credentials: %w",err)}
 if !info.Mode().IsRegular()||info.Mode()&os.ModeSymlink!=0||info.Mode().Perm()&0077!=0||info.Size()<=0||info.Size()>1<<20{return "",errors.New("WDTT credentials file must be a private regular file (mode 0600 or stricter)")}
 file,err:=os.Open(path);if err!=nil{return "",err};defer file.Close()
 var data struct{MainPassword string `json:"main_password"`}
 decoder:=json.NewDecoder(io.LimitReader(file,1<<20));if err:=decoder.Decode(&data);err!=nil{return "",fmt.Errorf("decode WDTT credentials: %w",err)}
 if strings.TrimSpace(data.MainPassword)==""{return "",errors.New("WDTT main password is empty")}
 return data.MainPassword,nil
}
func decodeJSON(w http.ResponseWriter,r *http.Request,target any)error{
 r.Body=http.MaxBytesReader(w,r.Body,16<<10);defer r.Body.Close()
 decoder:=json.NewDecoder(r.Body);decoder.DisallowUnknownFields()
 if err:=decoder.Decode(target);err!=nil{return err}
 var extra any;if err:=decoder.Decode(&extra);err!=io.EOF{return errors.New("request must contain one JSON object")}
 return nil
}
func writeJSON(w http.ResponseWriter,status int,value any){w.Header().Set("Content-Type","application/json; charset=utf-8");w.Header().Set("Cache-Control","no-store");w.WriteHeader(status);_=json.NewEncoder(w).Encode(value)}
func writeError(w http.ResponseWriter,status int,message string){writeJSON(w,status,map[string]string{"message":message})}
