package accountapi

import (
 "crypto/sha256"
 "database/sql"
 "errors"
 "fmt"
 "regexp"
 "strings"
 "time"
)

var (
 ErrRegionNotFound = errors.New("region not found")
 ErrRegionBindingNotFound = errors.New("active region binding not found")
 ErrRegionSessionInvalid = errors.New("invalid or expired account session")
 ErrRegionAgentUnauthorized = errors.New("invalid region agent credentials")
)

var regionIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,63}$`)

type Region struct {
 ID string `json:"id"`
 DisplayName string `json:"display_name"`
 CountryCode string `json:"country_code"`
 Status string `json:"status"`
 Available bool `json:"available"`
 LoadPercent int `json:"load_percent"`
 ActiveClients int `json:"active_clients"`
 CapacityClients int `json:"capacity_clients"`
 LastHeartbeatAt *time.Time `json:"last_heartbeat_at,omitempty"`
}

type RegionBinding struct {
 RegionID string `json:"region_id"`
 DisplayName string `json:"display_name"`
 CountryCode string `json:"country_code"`
 RemoteAccountRef string `json:"remote_account_ref"`
 Status string `json:"status"`
}

type RegionHeartbeat struct {
 LoadPercent int `json:"load_percent"`
 ActiveClients int `json:"active_clients"`
 CapacityClients int `json:"capacity_clients"`
 AgentVersion string `json:"agent_version,omitempty"`
}

type RegionStore interface {
 ListRegions() ([]Region,error)
 RegionForToken(token string) (RegionBinding,error)
 RecordRegionHeartbeat(regionID,token string, heartbeat RegionHeartbeat) error
}

func validateRegionHeartbeat(h RegionHeartbeat)error{
 if h.LoadPercent<0||h.LoadPercent>100{return errors.New("load_percent must be between 0 and 100")}
 if h.ActiveClients<0||h.CapacityClients<0{return errors.New("client counts must be non-negative")}
 if h.CapacityClients>0&&h.ActiveClients>h.CapacityClients{return errors.New("active_clients cannot exceed capacity_clients")}
 if len(h.AgentVersion)>64{return errors.New("agent_version must be at most 64 characters")}
 return nil
}

func regionHealth(last sql.NullTime, enabled bool, now time.Time)(string,bool){
 if !enabled||!last.Valid||now.Sub(last.Time)>2*time.Minute||last.Time.After(now.Add(30*time.Second)){return "offline",false}
 return "online",true
}

func(s *PostgresStore)ListRegions()([]Region,error){
 rows,e:=s.db.Query(`SELECT id,display_name,country_code,is_enabled,load_percent,active_clients,capacity_clients,last_heartbeat_at
 FROM regions WHERE is_enabled=TRUE ORDER BY display_name,id`)
 if e!=nil{return nil,fmt.Errorf("list VPN regions: %w",e)}
 defer rows.Close()
 result:=make([]Region,0)
 now:=time.Now().UTC()
 for rows.Next(){
  var r Region;var enabled bool;var last sql.NullTime
  if e:=rows.Scan(&r.ID,&r.DisplayName,&r.CountryCode,&enabled,&r.LoadPercent,&r.ActiveClients,&r.CapacityClients,&last);e!=nil{return nil,fmt.Errorf("read VPN region: %w",e)}
  r.Status,_=regionHealth(last,enabled,now)
  r.Available=r.Status=="online"&&(r.CapacityClients==0||r.ActiveClients<r.CapacityClients)
  if last.Valid{r.LastHeartbeatAt=&last.Time}
  result=append(result,r)
 }
 if e:=rows.Err();e!=nil{return nil,fmt.Errorf("iterate VPN regions: %w",e)}
 return result,nil
}

func(s *PostgresStore)RegionForToken(token string)(RegionBinding,error){
 hash:=sha256.Sum256([]byte(token))
 var accountID string
 e:=s.db.QueryRow(`SELECT a.id::text FROM account_sessions x JOIN accounts a ON a.id=x.account_id
 WHERE x.token_hash=$1 AND x.revoked_at IS NULL AND x.expires_at>now() AND a.is_active=TRUE`,hash[:]).Scan(&accountID)
 if errors.Is(e,sql.ErrNoRows){return RegionBinding{},ErrRegionSessionInvalid}
 if e!=nil{return RegionBinding{},fmt.Errorf("validate account session: %w",e)}
 var b RegionBinding
 e=s.db.QueryRow(`SELECT r.id,r.display_name,r.country_code,v.remote_account_ref,v.status
 FROM vpn_account_bindings v JOIN regions r ON r.id=v.region_id
 WHERE v.account_id=$1::uuid AND v.status='active' AND r.is_enabled=TRUE
 ORDER BY v.updated_at DESC LIMIT 1`,accountID).Scan(&b.RegionID,&b.DisplayName,&b.CountryCode,&b.RemoteAccountRef,&b.Status)
 if errors.Is(e,sql.ErrNoRows){return RegionBinding{},ErrRegionBindingNotFound}
 if e!=nil{return RegionBinding{},fmt.Errorf("load account region: %w",e)}
 return b,nil
}

func(s *PostgresStore)RecordRegionHeartbeat(regionID,token string,h RegionHeartbeat)error{
 if !regionIDPattern.MatchString(regionID){return ErrRegionNotFound}
 if e:=validateRegionHeartbeat(h);e!=nil{return e}
 token=strings.TrimSpace(token)
 if len(token)<32||len(token)>256{return errors.New("invalid region agent token")}
 hash:=sha256.Sum256([]byte(token))
 var expected []byte
 e:=s.db.QueryRow(`SELECT agent_token_hash FROM regions WHERE id=$1 AND is_enabled=TRUE`,regionID).Scan(&expected)
 if errors.Is(e,sql.ErrNoRows){return ErrRegionNotFound}
 if e!=nil{return fmt.Errorf("load region agent credentials: %w",e)}
 if len(expected)!=sha256.Size||!equalHash(expected,hash[:]){return ErrRegionAgentUnauthorized}
 result,e:=s.db.Exec(`UPDATE regions SET load_percent=$1,active_clients=$2,capacity_clients=$3,agent_version=$4,last_heartbeat_at=now(),updated_at=now()
 WHERE id=$5 AND is_enabled=TRUE`,h.LoadPercent,h.ActiveClients,h.CapacityClients,strings.TrimSpace(h.AgentVersion),regionID)
 if e!=nil{return fmt.Errorf("record region heartbeat: %w",e)}
 n,e:=result.RowsAffected();if e!=nil{return e};if n!=1{return ErrRegionNotFound}
 return nil
}

func equalHash(a,b []byte)bool{
 if len(a)!=len(b){return false}
 var diff byte
 for i:=range a{diff|=a[i]^b[i]}
 return diff==0
}
