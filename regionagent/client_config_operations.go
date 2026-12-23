package regionagent

import (
 "context"
 "encoding/json"
 "errors"
 "net/http"
 "regexp"
 "strings"
)

var configUUIDPattern=regexp.MustCompile("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")
var configProtocolModes=map[string]bool{"legacy":true,"srtp":true,"srtp-wrap":true,"srtp-wrap-a":true,"srtp-wrap-s":true,"csqtt":true}
var configOperationNames=map[string]bool{"prepare":true,"validate":true,"activate":true,"deactivate":true,"revoke":true,"status":true}

type ClientConfigurationOperation struct {
 OperationID string `json:"operation_id"`
 ConfigurationID string `json:"configuration_id"`
 AccountID string `json:"account_id"`
 DeviceID string `json:"device_id"`
 RegionID string `json:"region_id"`
 ProtocolMode string `json:"protocol_mode"`
 ConfigVersion int64 `json:"config_version"`
 Metadata json.RawMessage `json:"metadata"`
}

type ClientConfigurationOperationResult struct {
 Status string
 AdapterVersion string
}

// ClientConfigurationAdapter must durably enforce operation_id idempotency and
// monotonic config_version per configuration. Implementations must never log secrets.
type ClientConfigurationAdapter interface {
 Capabilities() []AdapterCapability
 Execute(context.Context,string,ClientConfigurationOperation)(ClientConfigurationOperationResult,error)
}

func NewHandlerWithConfigAdapter(cfg Config, executor AdminExecutor, adapter ClientConfigurationAdapter)(http.Handler,error){
 handler,err:=NewHandler(cfg,executor);if err!=nil{return nil,err}
 h,ok:=handler.(*Handler);if !ok{return nil,errors.New("unexpected region agent handler")}
 h.configAdapter=adapter
 mux:=http.NewServeMux()
 mux.HandleFunc("GET /healthz",h.health)
 mux.HandleFunc("GET /v1/capabilities",h.capabilities)
 mux.HandleFunc("POST /v1/accounts/provision",h.provision)
 mux.HandleFunc("POST /v1/accounts/deactivate",h.deactivate)
 mux.HandleFunc("POST /v1/accounts/activate",h.activate)
 mux.HandleFunc("GET /v1/accounts/{accountRef}/connection",h.connection)
 mux.HandleFunc("POST /v1/configurations/{configurationID}/{operation}",h.clientConfigurationOperation)
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if r.URL.Path!="/healthz"{
   const prefix="Bearer "
   authorization:=r.Header.Get("Authorization")
   supplied:=strings.TrimSpace(strings.TrimPrefix(authorization,prefix))
   got:=sha256Token(supplied)
   if !strings.HasPrefix(authorization,prefix)||subtleTokenCompare(got[:],h.tokenHash[:])!=1{writeError(w,http.StatusUnauthorized,"region agent authentication required");return}
  }
  mux.ServeHTTP(w,r)
 }),nil
}

func(h *Handler)clientConfigurationOperation(w http.ResponseWriter,r *http.Request){
 if h.configAdapter==nil{writeError(w,http.StatusNotImplemented,"verified per-device configuration adapter is not installed");return}
 operation:=r.PathValue("operation")
 if !configOperationNames[operation]{writeError(w,http.StatusNotFound,"unknown configuration operation");return}
 var in ClientConfigurationOperation
 if decodeJSON(w,r,&in)!=nil||!validClientConfigurationOperation(in,h.cfg.RegionID,r.PathValue("configurationID")){
  writeError(w,http.StatusBadRequest,"invalid client configuration operation");return
 }
 capabilities:=h.configAdapter.Capabilities()
 verified:=false
 for _,capability:=range capabilities{
  if capability.Mode==in.ProtocolMode&&capability.Verified&&strings.TrimSpace(capability.AdapterVersion)!=""{verified=true;break}
 }
 if !verified{writeError(w,http.StatusConflict,"protocol adapter is not verified");return}
 result,err:=h.configAdapter.Execute(r.Context(),operation,in)
 if err!=nil{writeError(w,http.StatusUnprocessableEntity,"regional configuration operation failed");return}
 if strings.TrimSpace(result.Status)==""||strings.TrimSpace(result.AdapterVersion)==""{
  writeError(w,http.StatusBadGateway,"regional adapter returned incomplete operation metadata");return
 }
 writeJSON(w,http.StatusOK,map[string]any{
  "operation_id":in.OperationID,"configuration_id":in.ConfigurationID,
  "config_version":in.ConfigVersion,"status":result.Status,
  "adapter_version":result.AdapterVersion,
 })
}

func validClientConfigurationOperation(in ClientConfigurationOperation,regionID,pathConfigID string)bool{
 if !configUUIDPattern.MatchString(in.OperationID)||!configUUIDPattern.MatchString(in.ConfigurationID)||
  !configUUIDPattern.MatchString(in.AccountID)||!configUUIDPattern.MatchString(in.DeviceID)||
  in.ConfigurationID!=pathConfigID||in.RegionID!=regionID||!configProtocolModes[in.ProtocolMode]||in.ConfigVersion<1{return false}
 if len(in.Metadata)==0{in.Metadata=json.RawMessage("{}")}
 if len(in.Metadata)>16<<10||!json.Valid(in.Metadata){return false}
 var metadata map[string]json.RawMessage
 if json.Unmarshal(in.Metadata,&metadata)!=nil||metadata==nil{return false}
 allowed:=map[string]bool{"requested_by":true,"reason":true,"correlation_id":true}
 for key,raw:=range metadata{
  if !allowed[key]{return false}
  var value string
  if json.Unmarshal(raw,&value)!=nil||len(value)>128{return false}
 }
 return true
}
