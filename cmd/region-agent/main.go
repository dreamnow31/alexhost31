package main

import (
 "bytes"
 "context"
 "encoding/base64"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "log"
 "net"
 "net/http"
 "net/url"
 "os"
 "os/signal"
 "path/filepath"
 "strings"
 "syscall"
 "time"

 "wg-turn-client/regionagent"
)

func main(){
 token:=strings.TrimSpace(os.Getenv("ALEXHOST31_REGION_AGENT_TOKEN"))
 accountKeyRaw:=strings.TrimSpace(os.Getenv("ALEXHOST31_REGION_ACCOUNT_KEY_BASE64"))
 if token==""||accountKeyRaw==""{log.Fatal("ALEXHOST31_REGION_AGENT_TOKEN and ALEXHOST31_REGION_ACCOUNT_KEY_BASE64 are required")}
 accountKey,err:=base64.StdEncoding.DecodeString(accountKeyRaw);if err!=nil||len(accountKey)<32{log.Fatal("region account key must be base64-encoded and contain at least 32 bytes")}
 configDir:=env("ALEXHOST31_WDTT_CONFIG_DIR","/etc/wdtt")
 adminBinary:=env("ALEXHOST31_WDTT_ADMIN_BINARY","/usr/local/bin/wdtt-server")
 listen:=env("ALEXHOST31_REGION_AGENT_LISTEN","127.0.0.1:8787")
 if err:=requireLoopback(listen);err!=nil{log.Fatal(err)}
 executor:=&regionagent.LocalAdminExecutor{ConfigDir:configDir,AdminBinary:adminBinary}
 regionID:=strings.TrimSpace(os.Getenv("ALEXHOST31_REGION_ID"))
 var outbox *regionagent.TrafficOutbox
 if strings.TrimSpace(os.Getenv("ALEXHOST31_CENTRAL_API_URL"))!=""&&regionID!=""{
  stateDir:=env("ALEXHOST31_REGION_AGENT_STATE_DIR","/var/lib/alexhost31-region-agent")
  outbox,err=regionagent.OpenTrafficOutbox(filepath.Join(stateDir,"traffic-outbox.json"))
  if err!=nil{log.Fatalf("regional traffic outbox unavailable: %v",err)}
 }
 handler,err:=regionagent.NewHandler(regionagent.Config{RegionID:regionID,AuthToken:token,AccountKey:accountKey,ConfigDir:configDir,AdminBinary:adminBinary},executor)
 if err!=nil{log.Fatal(err)}
 server:=&http.Server{Addr:listen,Handler:handler,ReadHeaderTimeout:5*time.Second,ReadTimeout:15*time.Second,WriteTimeout:100*time.Second,IdleTimeout:60*time.Second,MaxHeaderBytes:16<<10}
 ctx,stop:=signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM);defer stop()
 go func(){<-ctx.Done();shutdown,cancel:=context.WithTimeout(context.Background(),10*time.Second);defer cancel();_=server.Shutdown(shutdown)}()
 go runHeartbeat(ctx,executor,token)
 go runTrafficReporting(ctx,executor,accountKey,token,regionID,outbox)
 log.Printf("AlexHost31 region agent listening on loopback %s",listen)
 if err:=server.ListenAndServe();err!=nil&&!errors.Is(err,http.ErrServerClosed){log.Fatal(err)}
}

func runHeartbeat(ctx context.Context,executor regionagent.AdminExecutor,token string){
 central:=strings.TrimRight(strings.TrimSpace(os.Getenv("ALEXHOST31_CENTRAL_API_URL")),"/")
 regionID:=strings.TrimSpace(os.Getenv("ALEXHOST31_REGION_ID"))
 if central==""||regionID==""{log.Printf("central heartbeat disabled: ALEXHOST31_CENTRAL_API_URL or ALEXHOST31_REGION_ID is missing");return}
 parsed,err:=url.Parse(central)
 if err!=nil||parsed.Scheme!="https"||parsed.Host==""||parsed.User!=nil||parsed.RawQuery!=""||parsed.Fragment!=""{log.Printf("central heartbeat disabled: central API URL must be a plain HTTPS origin/path");return}
 client:=&http.Client{Timeout:10*time.Second,CheckRedirect:func(req *http.Request,via []*http.Request)error{if len(via)>=3||req.URL.Scheme!="https"||req.URL.Host!=parsed.Host{return errors.New("unsafe central API redirect")};return nil}}
 endpoint:=central+"/internal/v1/regions/"+url.PathEscape(regionID)+"/heartbeat"
 send:=func(){
  callCtx,cancel:=context.WithTimeout(ctx,10*time.Second);defer cancel()
  snapshot,err:=executor.Execute(callCtx,[]string{"list"});if err!=nil{log.Printf("region heartbeat snapshot failed: %v",err);return}
  active,capacity:=0,0;load:=0.0
  if snapshot.Server!=nil{active=snapshot.Server.ActiveConnections;capacity=snapshot.Server.MaxPasswords;load=max(snapshot.Server.CPUPercent,snapshot.Server.MemoryPercent)}
  if load<0{load=0};if load>100{load=100}
  payload:=struct{LoadPercent int `json:"load_percent"`;ActiveClients int `json:"active_clients"`;CapacityClients int `json:"capacity_clients"`;AgentVersion string `json:"agent_version"`}{int(load+0.5),active,capacity,"1.0.0"}
  body,err:=json.Marshal(payload);if err!=nil{return}
  req,err:=http.NewRequestWithContext(callCtx,http.MethodPost,endpoint,bytes.NewReader(body));if err!=nil{return}
  req.Header.Set("Authorization","Bearer "+token);req.Header.Set("Content-Type","application/json")
  response,err:=client.Do(req);if err!=nil{log.Printf("region heartbeat request failed: %v",err);return};defer response.Body.Close()
  if response.StatusCode<200||response.StatusCode>=300{log.Printf("region heartbeat rejected: HTTP %d",response.StatusCode)}
 }
 send()
 ticker:=time.NewTicker(30*time.Second);defer ticker.Stop()
 for{select{case<-ctx.Done():return;case<-ticker.C:send()}}
}

type trafficSnapshotAcknowledgement struct {
 Accepted bool `json:"accepted"`
 Duplicate bool `json:"duplicate"`
 Stale bool `json:"stale"`
 Sequence int64 `json:"sequence"`
}

func validTrafficSnapshotAcknowledgement(ack trafficSnapshotAcknowledgement, snapshot regionagent.TrafficSnapshot) bool {
 if !ack.Accepted || (ack.Duplicate && ack.Stale) {
  return false
 }
 if ack.Duplicate {
  return ack.Sequence == snapshot.Sequence
 }
 if ack.Stale {
  // A stale acknowledgement is safe only when the server proves that a
  // strictly newer cumulative sequence is already committed.
  return ack.Sequence > snapshot.Sequence
 }
 return ack.Sequence == snapshot.Sequence
}

func runTrafficReporting(ctx context.Context,executor regionagent.AdminExecutor,accountKey []byte,token,regionID string,outbox *regionagent.TrafficOutbox){
 central:=strings.TrimRight(strings.TrimSpace(os.Getenv("ALEXHOST31_CENTRAL_API_URL")),"/")
 if central==""||strings.TrimSpace(regionID)==""{log.Printf("regional traffic reporting disabled: central API URL or region ID is missing");return}
 parsed,err:=url.Parse(central)
 if err!=nil||parsed.Scheme!="https"||parsed.Host==""||parsed.User!=nil||parsed.RawQuery!=""||parsed.Fragment!=""{log.Printf("regional traffic reporting disabled: central API URL must be a plain HTTPS origin/path");return}
 client:=&http.Client{Timeout:12*time.Second,CheckRedirect:func(req *http.Request,via []*http.Request)error{if len(via)>=3||req.URL.Scheme!="https"||req.URL.Host!=parsed.Host{return errors.New("unsafe central API redirect")};return nil}}
 base:=central+"/internal/v1/regions/"+url.PathEscape(regionID)
 send:=func(){
  callCtx,cancel:=context.WithTimeout(ctx,2*time.Minute)
  defer cancel()

  var bindings struct{RemoteAccountRefs []string `json:"remote_account_refs"`}
  request,err:=http.NewRequestWithContext(callCtx,http.MethodGet,base+"/traffic-bindings",nil)
  if err==nil{
   request.Header.Set("Authorization","Bearer "+token)
   response,requestErr:=client.Do(request)
   if requestErr!=nil{log.Printf("regional traffic binding refresh failed: %v",requestErr)}else{
    if response.StatusCode>=200&&response.StatusCode<300{
     decoder:=json.NewDecoder(io.LimitReader(response.Body,1<<20))
     decoder.DisallowUnknownFields()
     if decodeErr:=decoder.Decode(&bindings);decodeErr!=nil{log.Printf("regional traffic binding response invalid: %v",decodeErr)}
    }else{log.Printf("regional traffic binding refresh rejected: HTTP %d",response.StatusCode)}
    _=response.Body.Close()
   }
  }else{log.Printf("regional traffic binding request invalid: %v",err)}

  if bindings.RemoteAccountRefs!=nil{
   observations,readErr:=regionagent.ReadAccountTrafficSnapshots(callCtx,executor,accountKey,bindings.RemoteAccountRefs)
   if readErr!=nil{log.Printf("local regional traffic read failed: %v",readErr)}else{
    for _,observation:=range observations{
     if _,observeErr:=outbox.Observe(observation);observeErr!=nil{
      log.Printf("could not persist regional traffic snapshot: %v",observeErr)
     }
    }
   }
  }

  for _,observation:=range outbox.AcknowledgedFinalized(){
   acknowledged:=regionagent.TrafficSnapshot{RemoteAccountRef:observation.RemoteAccountRef,TrafficSessionID:observation.TrafficSessionID,CounterGeneration:observation.CounterGeneration,UploadedBytes:observation.UploadedBytes,DownloadedBytes:observation.DownloadedBytes}
   if localAckErr:=regionagent.AcknowledgeTrafficGeneration(callCtx,executor,accountKey,acknowledged);localAckErr!=nil{
    log.Printf("local traffic reset journal cleanup deferred: %v",localAckErr)
    continue
   }
   if _,forgetErr:=outbox.ForgetFinalized(observation);forgetErr!=nil{
    log.Printf("acknowledged finalized traffic stream cleanup deferred: %v",forgetErr)
   }
  }

  for _,snapshot:=range outbox.Pending(){
   body,marshalErr:=json.Marshal(snapshot)
   if marshalErr!=nil{log.Printf("could not encode pending regional traffic snapshot: %v",marshalErr);continue}
   req,requestErr:=http.NewRequestWithContext(callCtx,http.MethodPost,base+"/traffic-snapshots",bytes.NewReader(body))
   if requestErr!=nil{log.Printf("regional traffic snapshot request invalid: %v",requestErr);continue}
   req.Header.Set("Authorization","Bearer "+token)
   req.Header.Set("Content-Type","application/json")
   response,sendErr:=client.Do(req)
   if sendErr!=nil{log.Printf("regional traffic snapshot delivery deferred: %v",sendErr);continue}
   if response.StatusCode<200||response.StatusCode>=300{
    log.Printf("regional traffic snapshot delivery deferred: HTTP %d",response.StatusCode)
    _=response.Body.Close()
    continue
   }
   var acknowledgement trafficSnapshotAcknowledgement
   decodeErr:=json.NewDecoder(io.LimitReader(response.Body,16<<10)).Decode(&acknowledgement)
   _=response.Body.Close()
   if decodeErr!=nil||!validTrafficSnapshotAcknowledgement(acknowledgement,snapshot){
    log.Printf("regional traffic snapshot acknowledgement invalid; snapshot retained")
    continue
   }
   if snapshot.Finalized { if localAckErr:=regionagent.AcknowledgeTrafficGeneration(callCtx,executor,accountKey,snapshot);localAckErr!=nil{log.Printf("local traffic reset journal acknowledgement deferred: %v",localAckErr);continue} }
   if acked,ackErr:=outbox.Ack(snapshot);ackErr!=nil{
    log.Printf("regional traffic acknowledgement could not be persisted: %v",ackErr)
   }else if acked&&snapshot.Finalized{
    finalized:=regionagent.TrafficObservation{
     RemoteAccountRef:snapshot.RemoteAccountRef,TrafficSessionID:snapshot.TrafficSessionID,
     CounterGeneration:snapshot.CounterGeneration,UploadedBytes:snapshot.UploadedBytes,
     DownloadedBytes:snapshot.DownloadedBytes,ObservedAt:snapshot.ObservedAt,Finalized:true,
    }
    if _,forgetErr:=outbox.ForgetFinalized(finalized);forgetErr!=nil{
     log.Printf("acknowledged finalized traffic stream cleanup deferred: %v",forgetErr)
    }
   }
  }
 }
 send()
 ticker:=time.NewTicker(30*time.Second)
 defer ticker.Stop()
 for{select{case<-ctx.Done():return;case<-ticker.C:send()}}
}

func requireLoopback(address string)error{
 host,_,err:=net.SplitHostPort(address);if err!=nil{return fmt.Errorf("invalid region agent listen address: %w",err)}
 ip:=net.ParseIP(host);if ip==nil||!ip.IsLoopback(){return errors.New("region agent must listen on a loopback IP; expose it only through a TLS reverse proxy")}
 return nil
}
func env(key,fallback string)string{if value:=strings.TrimSpace(os.Getenv(key));value!=""{return value};return fallback}
