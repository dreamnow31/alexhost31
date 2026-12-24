package regionagent

import (
 "context"
 "encoding/json"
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

func(h *Handler)clientConfigurationOperation(w http.ResponseWriter,r *http.Request){
 if h.configAdapter==nil{writeError(w,http.StatusNotImplemented,"verified per-device configuration adapter is not installed");return}
 operation:=r.PathValue("operation")
 if !configOperationNames[operation]{writeError(w,http.StatusNotFound,"unknown configuration operation");return}
 var in ClientConfigurationOperation
 if decodeJSON(w,r,&in)!=nil||!validClientConfigurationOperation(in,h.cfg.RegionID,r.PathValue("configurationID")){
  writeError(w,http.StatusBadRequest,"invalid client configuration operation");return
 }
 capabilities:=h.configAdapter.Capabilities()
 verifiedAdapterVersion:=""
 for _,capability:=range capabilities{
  if capability.Mode==in.ProtocolMode&&capability.Verified&&strings.TrimSpace(capability.AdapterVersion)!=""{verifiedAdapterVersion=capability.AdapterVersion;break}
 }
 if verifiedAdapterVersion==""{writeError(w,http.StatusConflict,"protocol adapter is not verified");return}
 result,err:=h.configAdapter.Execute(r.Context(),operation,in)
 if err!=nil{writeError(w,http.StatusUnprocessableEntity,"regional configuration operation failed");return}
 if strings.TrimSpace(result.Status)==""||strings.TrimSpace(result.AdapterVersion)==""{
  writeError(w,http.StatusBadGateway,"regional adapter returned incomplete operation metadata");return
 }
 if !validClientConfigurationOperationStatus(operation,result.Status){
  writeError(w,http.StatusBadGateway,"regional adapter returned a status that is invalid for this operation");return
 }
 if result.AdapterVersion!=verifiedAdapterVersion{
  writeError(w,http.StatusBadGateway,"regional adapter version does not match verified capability");return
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

func validClientConfigurationOperationStatus(operation,status string)bool{
 switch operation{
 case "prepare": return status=="prepared"||status=="already_prepared"||status=="pending"
 case "validate": return status=="validated"||status=="already_validated"||status=="pending"
 case "activate": return status=="active"||status=="already_active"||status=="pending"
 case "deactivate": return status=="deactivated"||status=="already_deactivated"||status=="pending"
 case "revoke": return status=="revoked"||status=="already_revoked"||status=="pending"
 case "status":
  switch status{
  case "pending","prepared","validated","active","deactivated","revoked","failed","expired": return true
  default: return false
  }
 default: return false
 }
}
