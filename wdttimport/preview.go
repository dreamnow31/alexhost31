package wdttimport

import (
 "crypto/hmac"
 "crypto/sha256"
 "encoding/hex"
 "errors"
 "fmt"
 "math"
 "strings"
 "time"
)

const (
 IncludedDevices=5
 MaxDevices=50
 WDTTMaxDevices=20
 QWDTTMaxDevices=MaxDevices
 ExtraDeviceMonthlyKopecks=int64(2000)
 decimalGB=float64(1_000_000_000)
)

type ImportPolicy struct {
 Now time.Time
 SourceNamespace string
 SourceSystem string
 SourceVersion string
 FingerprintKey []byte
 ExistingSourceKeys map[string]bool
 ExistingUsernames map[string]bool
}
type Preview struct {
 SourceVersion string `json:"source_version"`
 SourceNamespace string `json:"source_namespace"`
 SnapshotToken string `json:"snapshot_token,omitempty"`
 Total int `json:"total"`
 Importable int `json:"importable"`
 Duplicates int `json:"duplicates"`
 Invalid int `json:"invalid"`
 SkippedMain int `json:"skipped_main"`
 Users []PreviewUser `json:"users"`
}
type PreviewUser struct {
 SourceKey string `json:"source_key"`
 SourceSystem string `json:"-"`
 SourceVersion string `json:"-"`
 SourceVkHash string `json:"-"`
 SourcePorts string `json:"-"`
 SourceActiveDevices int `json:"-"`
 Username string `json:"username"`
 DisplayName string `json:"display_name"`
 Active bool `json:"active"`
 ActiveKnown bool `json:"active_known"`
 ExpiresAt *time.Time `json:"expires_at,omitempty"`
 ExpiryNeedsReview bool `json:"expiry_needs_review"`
 DeviceIDs []string `json:"device_ids,omitempty"`
 BoundDevices int `json:"bound_devices"`
 BillableDevices int `json:"billable_devices"`
 ExtraDeviceMonthlyKopecks int64 `json:"extra_device_monthly_kopecks"`
 SourceDeviceLimit int `json:"source_device_limit"`
 TargetDeviceLimit int `json:"target_device_limit"`
 QuotaBytes int64 `json:"quota_bytes"`
 TrafficUsedBytes int64 `json:"traffic_used_bytes"`
 TrafficUsedKnown bool `json:"traffic_used_known"`
 TrafficUsedLabel string `json:"traffic_used_label,omitempty"`
 MaxDownMbps float64 `json:"max_down_mbps"`
 MaxUpMbps float64 `json:"max_up_mbps"`
 RequiresPasswordReset bool `json:"requires_password_reset"`
 Duplicate bool `json:"duplicate"`
 Importable bool `json:"importable"`
 Warnings []string `json:"warnings,omitempty"`
}

func BuildPreview(users []User,policy ImportPolicy)(Preview,error) {
 if len(policy.FingerprintKey)<32 {return Preview{},errors.New("WDTT import fingerprint key must contain at least 32 bytes")}
 if strings.TrimSpace(policy.SourceNamespace)=="" {return Preview{},errors.New("WDTT source namespace is required")}
 if policy.Now.IsZero(){policy.Now=time.Now().UTC()}else{policy.Now=policy.Now.UTC()}
 sourceSystem:=strings.TrimSpace(policy.SourceSystem)
 sourceVersion:=strings.TrimSpace(policy.SourceVersion)
 for _,user:=range users {
  if sourceSystem==""&&strings.TrimSpace(user.SourceSystem)!="" {sourceSystem=strings.TrimSpace(user.SourceSystem)}
  if sourceVersion==""&&strings.TrimSpace(user.SourceVersion)!="" {sourceVersion=strings.TrimSpace(user.SourceVersion)}
 }
 if sourceSystem=="" {sourceSystem="wdtt"}
 if sourceVersion=="" {sourceVersion="1.5.76"}
 out:=Preview{SourceVersion:sourceVersion,SourceNamespace:policy.SourceNamespace,Total:len(users),Users:make([]PreviewUser,0,len(users))}
 seen:=make(map[string]bool,len(users))
 for i,u:=range users {
  if u.IsMain {out.SkippedMain++;continue}
  if strings.TrimSpace(u.SourceSystem)=="" {u.SourceSystem=sourceSystem}
  if strings.TrimSpace(u.SourceVersion)=="" {u.SourceVersion=sourceVersion}
  item,err:=mapUser(u,policy)
  if err!=nil {out.Invalid++;out.Users=append(out.Users,PreviewUser{DisplayName:safeName(u.Comment),Warnings:[]string{fmt.Sprintf("record %d: %s",i+1,err.Error())}});continue}
  if seen[item.SourceKey]||policy.ExistingSourceKeys[item.SourceKey] {item.Duplicate=true;item.Warnings=append(item.Warnings,"WDTT account already exists in this import or was imported earlier");out.Duplicates++} else {seen[item.SourceKey]=true}
  if policy.ExistingUsernames[item.Username] {item.Warnings=append(item.Warnings,"generated AlexHost31 username conflicts with an existing account");item.Importable=false}
  if item.Duplicate {item.Importable=false}
  if item.Importable {out.Importable++}
  out.Users=append(out.Users,item)
 }
 return out,nil
}

func sourceSystemForUser(u User,p ImportPolicy)string {
 sourceSystem:=strings.TrimSpace(u.SourceSystem)
 if sourceSystem=="" {sourceSystem=strings.TrimSpace(p.SourceSystem)}
 if sourceSystem=="" {sourceSystem="wdtt"}
 return sourceSystem
}
func mapUser(u User,p ImportPolicy)(PreviewUser,error) {
 if strings.TrimSpace(u.PasswordKey)==""||len(u.PasswordKey)>256||strings.IndexFunc(u.PasswordKey,func(r rune)bool{return r<0x20||r==0x7f})>=0 {return PreviewUser{},errors.New("missing or oversized source client identifier")}
 if len(u.SourceVkHash)>4096||len(u.SourcePorts)>256||u.SourceActiveDevices<0||
  strings.IndexFunc(u.SourceVkHash,func(r rune)bool{return r<0x20||r==0x7f})>=0||
  strings.IndexFunc(u.SourcePorts,func(r rune)bool{return r<0x20||r==0x7f})>=0 {return PreviewUser{},errors.New("invalid source client metadata")}
 maxSourceDevices:=WDTTMaxDevices
 if sourceSystemForUser(u,p)=="qwdtt" {maxSourceDevices=QWDTTMaxDevices}
 if u.MaxDevices<1||u.MaxDevices>maxSourceDevices {return PreviewUser{},errors.New("device limit is outside AlexHost31 supported range")}
 if u.ExpiresAt<0||u.TotalBytes<0||u.TrafficUsedBytes<0||u.TrafficUsed<0||u.DownBytes<0||u.UpBytes<0||u.DevicesBound<0||u.TotalGB<0||math.IsNaN(u.TotalGB)||math.IsInf(u.TotalGB,0)||u.MaxDownMbps<0||u.MaxUpMbps<0||math.IsNaN(u.MaxDownMbps)||math.IsNaN(u.MaxUpMbps)||math.IsInf(u.MaxDownMbps,0)||math.IsInf(u.MaxUpMbps,0) {return PreviewUser{},errors.New("invalid expiry, quota, or traffic value")}
 used:=u.DownBytes+u.UpBytes;if used<u.DownBytes{return PreviewUser{},errors.New("traffic counters overflow")}
 fingerprint:=sourceKey(u.PasswordKey,p)
 sourceSystem:=strings.TrimSpace(u.SourceSystem)
 if sourceSystem=="" {sourceSystem=strings.TrimSpace(p.SourceSystem)}
 if sourceSystem=="" {sourceSystem="wdtt"}
 sourceVersion:=strings.TrimSpace(u.SourceVersion)
 if sourceVersion=="" {sourceVersion=strings.TrimSpace(p.SourceVersion)}
 if sourceVersion=="" {sourceVersion="1.5.76"}
 item:=PreviewUser{SourceKey:fingerprint,SourceSystem:sourceSystem,SourceVersion:sourceVersion,SourceVkHash:u.SourceVkHash,SourcePorts:u.SourcePorts,SourceActiveDevices:u.SourceActiveDevices,Username:sourceSystem+"_"+fingerprint[:20],DisplayName:safeName(u.Comment),Active:u.Active!=nil&&*u.Active,ActiveKnown:u.Active!=nil,SourceDeviceLimit:u.MaxDevices,TargetDeviceLimit:min(u.MaxDevices,MaxDevices),RequiresPasswordReset:true,MaxDownMbps:u.MaxDownMbps,MaxUpMbps:u.MaxUpMbps,Importable:true,TrafficUsedLabel:truncate(strings.TrimSpace(u.TrafficUsedFmt),64)}
 if u.Active==nil {item.Warnings=append(item.Warnings,"WDTT active status is missing; account requires review");item.Importable=false}
 if u.ExpiresAt>0 {expiry:=time.Unix(u.ExpiresAt,0).UTC();item.ExpiresAt=&expiry;if !expiry.After(p.Now){item.Active=false;item.Warnings=append(item.Warnings,"WDTT subscription has expired")}} else if label:=strings.TrimSpace(u.ExpiresLabel);label=="" {item.ExpiryNeedsReview=true;item.Importable=false;item.Warnings=append(item.Warnings,"WDTT expiry is missing; operator review is required")} else if !strings.EqualFold(label,"бессрочно")&&!strings.EqualFold(label,"never") {item.ExpiryNeedsReview=true;item.Importable=false;item.Warnings=append(item.Warnings,"human-readable expiry requires operator review")}
 item.DeviceIDs=uniqueIDs(u.DeviceIDs);item.BoundDevices=len(item.DeviceIDs)
 for _,deviceID:=range item.DeviceIDs {
  if len(deviceID)>128||strings.IndexFunc(deviceID,func(r rune)bool{return r<0x20||r==0x7f})>=0 {
   return PreviewUser{},errors.New("WDTT device identifier is invalid or exceeds 128 bytes")
  }
 }
 if u.DevicesBound>item.BoundDevices {item.Warnings=append(item.Warnings,"WDTT device count exceeds listed device IDs");item.BoundDevices=u.DevicesBound}
 if item.BoundDevices>item.SourceDeviceLimit {item.Warnings=append(item.Warnings,"bound devices exceed the WDTT device limit");item.Importable=false}
 if item.BoundDevices>IncludedDevices {item.BillableDevices=item.BoundDevices-IncludedDevices;item.ExtraDeviceMonthlyKopecks=int64(item.BillableDevices)*ExtraDeviceMonthlyKopecks}
 if u.TotalBytes>0 {item.QuotaBytes=u.TotalBytes} else if u.TotalGB>0 {b:=u.TotalGB*decimalGB;if b>math.MaxInt64{return PreviewUser{},errors.New("traffic quota overflows byte counter")};item.QuotaBytes=int64(math.Round(b))}
 if u.TrafficUsedBytes>0 {item.TrafficUsedBytes=u.TrafficUsedBytes;item.TrafficUsedKnown=true} else if u.TrafficUsed>0 {item.TrafficUsedBytes=u.TrafficUsed;item.TrafficUsedKnown=true} else if used>0 {item.TrafficUsedBytes=used;item.TrafficUsedKnown=true}
 return item,nil
}
func sourceKey(v string,p ImportPolicy)string{m:=hmac.New(sha256.New,p.FingerprintKey);_,_=m.Write([]byte(p.SourceNamespace));_,_=m.Write([]byte{0});_,_=m.Write([]byte(v));return hex.EncodeToString(m.Sum(nil))}
func safeName(v string)string{
 v=strings.Map(func(r rune)rune{if r<0x20||r==0x7f{return ' '};return r},v)
 return truncate(strings.TrimSpace(v),100)
}
func truncate(v string,n int)string{if len(v)<=n{return v};for n>0&&!isUTF8Boundary(v,n){n--};return v[:n]}
func isUTF8Boundary(v string,n int)bool{return n>=len(v)||v[n]&0xc0!=0x80}
func uniqueIDs(values []string)[]string{seen:=map[string]bool{};out:=make([]string,0,len(values));for _,v:=range values{v=strings.TrimSpace(v);if v!=""&&!seen[v]{seen[v]=true;out=append(out,v)}};return out}
