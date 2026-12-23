package main

import (
 "context"
 "encoding/base64"
 "errors"
 "log"
 "net"
 "net/http"
 "os"
 "os/signal"
 "syscall"
 "time"

 "wg-turn-client/accountapi"
)

func main(){
 var store accountapi.AccountStore
 var closeStore func()error
 if dsn:=os.Getenv("ALEXHOST31_DATABASE_URL");dsn!=""{
  postgres,e:=accountapi.OpenPostgresStore(context.Background(),dsn);if e!=nil{log.Fatalf("open PostgreSQL account store: %v",e)}
  store=postgres;closeStore=postgres.Close
 }else{
  path:=os.Getenv("ALEXHOST31_ACCOUNT_DB");if path==""{log.Fatal("set ALEXHOST31_DATABASE_URL or ALEXHOST31_ACCOUNT_DB")}
  file,e:=accountapi.OpenStore(path);if e!=nil{log.Fatalf("open file account store: %v",e)};store=file
 }
 if closeStore!=nil{defer closeStore()}
 cfg:=accountapi.YooMoneyConfig{NotificationSecret:os.Getenv("ALEXHOST31_YOOMONEY_NOTIFICATION_SECRET"),Receiver:os.Getenv("ALEXHOST31_YOOMONEY_RECEIVER")}
 addr:=os.Getenv("ALEXHOST31_ACCOUNT_API_ADDR");if addr==""{addr="127.0.0.1:8090"}
 adminEnabled:=os.Getenv("ALEXHOST31_ADMIN_API_ENABLED")=="true"
 if adminEnabled {
  host,_,err:=net.SplitHostPort(addr)
  ip:=net.ParseIP(host)
  if err!=nil || ip==nil || !ip.IsLoopback() { log.Fatal("administrator API can only be enabled when ALEXHOST31_ACCOUNT_API_ADDR is a loopback address") }
 }
 var wdttFingerprintKey []byte
 if encoded:=os.Getenv("ALEXHOST31_WDTT_IMPORT_FINGERPRINT_KEY");encoded!=""{
  decoded,err:=base64.StdEncoding.DecodeString(encoded);if err!=nil||len(decoded)<32{log.Fatal("ALEXHOST31_WDTT_IMPORT_FINGERPRINT_KEY must be base64-encoded random data of at least 32 bytes")};wdttFingerprintKey=decoded
 }
 server:=&http.Server{Addr:addr,Handler:accountapi.NewHTTPHandlerWithAdminAndWDTTImport(store,cfg,adminEnabled,wdttFingerprintKey),ReadHeaderTimeout:5*time.Second,ReadTimeout:10*time.Second,WriteTimeout:15*time.Second,IdleTimeout:60*time.Second,MaxHeaderBytes:16<<10}
 ctx,stop:=signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM);defer stop()
 go func(){<-ctx.Done();shutdown,cancel:=context.WithTimeout(context.Background(),10*time.Second);defer cancel();_=server.Shutdown(shutdown)}()
 if billing,ok:=store.(accountapi.BillingProcessor);ok{
  go func(){
   interval:=time.Minute
   if configured:=os.Getenv("ALEXHOST31_BILLING_INTERVAL");configured!=""{
    parsed,e:=time.ParseDuration(configured);if e!=nil||parsed<15*time.Second{log.Printf("invalid ALEXHOST31_BILLING_INTERVAL %q; using 1m",configured)}else{interval=parsed}
   }
   run:=func(){
    billingCtx,cancel:=context.WithTimeout(ctx,45*time.Second);defer cancel()
    report,e:=billing.ProcessDueBilling(billingCtx,time.Now().UTC())
    if e!=nil{log.Printf("billing cycle failed: %v",e);return}
    if report.AccountsProcessed>0{log.Printf("billing cycle: %+v",report)}
   }
   run()
   ticker:=time.NewTicker(interval);defer ticker.Stop()
   for{select{case <-ctx.Done():return;case <-ticker.C:run()}}
  }()
 }
 log.Printf("AlexHost31 account API listening on %s",addr)
 if e:=server.ListenAndServe();e!=nil&&!errors.Is(e,http.ErrServerClosed){log.Fatalf("account API stopped: %v",e)}
}
