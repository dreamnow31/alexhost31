package main

import (
 "context"
 "encoding/base64"
 "errors"
 "log"
 "net"
 "net/http"
 "net/url"
 "strings"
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
 ctx,stop:=signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM);defer stop()
 var sharedLimiter *accountapi.SharedRateLimiter
 if postgres,ok:=store.(*accountapi.PostgresStore);ok {
  encoded:=strings.TrimSpace(os.Getenv("ALEXHOST31_RATE_LIMIT_HMAC_KEY"))
  if encoded=="" { log.Printf("shared authentication rate limiting disabled: ALEXHOST31_RATE_LIMIT_HMAC_KEY is missing; protected routes will fail closed") } else {
   key,err:=base64.StdEncoding.DecodeString(encoded)
   if err!=nil || len(key)<32 { log.Printf("shared authentication rate limiting disabled: invalid HMAC key; protected routes will fail closed") } else {
    limiter,err:=accountapi.NewSharedRateLimiter(postgres,key)
    if err!=nil { log.Printf("shared authentication rate limiting disabled: invalid configuration") } else { sharedLimiter=limiter }
   }
  }
 }
 var registrationCipher *accountapi.RegistrationDeliveryCipher
 var registrationWorker *accountapi.RegistrationEmailWorker
 if postgres,ok:=store.(*accountapi.PostgresStore);ok {
  smtpConfig,smtpEnabled,smtpErr:=accountapi.LoadSMTPConfig(os.Getenv)
  encodedKey:=strings.TrimSpace(os.Getenv("ALEXHOST31_REGISTRATION_DELIVERY_KEY"))
  origin:=strings.TrimSpace(os.Getenv("ALEXHOST31_PUBLIC_HTTPS_ORIGIN"))
  workerID:=strings.TrimSpace(os.Getenv("ALEXHOST31_REGISTRATION_WORKER_ID"))
  if smtpErr!=nil { log.Printf("email registration disabled: invalid SMTP configuration") } else if smtpEnabled && encodedKey!="" && origin!="" && workerID!="" {
   cipher,err:=accountapi.NewRegistrationDeliveryCipher(encodedKey)
   if err!=nil { log.Printf("email registration disabled: invalid delivery encryption key") } else {
    parsedOrigin,originErr:=url.Parse(origin)
    if originErr!=nil || parsedOrigin.Scheme!="https" || parsedOrigin.Host=="" || parsedOrigin.User!=nil || parsedOrigin.RawQuery!="" || parsedOrigin.Fragment!="" || (parsedOrigin.Path!="" && parsedOrigin.Path!="/") { log.Printf("email registration disabled: invalid public HTTPS origin") } else {
     registrationCipher=cipher
     worker:=accountapi.RegistrationEmailWorker{Store:postgres,Cipher:cipher,SMTP:smtpConfig,PublicHTTPSOrigin:origin,WorkerID:workerID}
     registrationWorker=&worker
    }
   }
  } else {
   log.Printf("email registration disabled: SMTP, delivery key, public HTTPS origin, and worker ID must all be configured")
  }
 }
 var regionMoveCoordinator *accountapi.RegionMoveCoordinator
 var regionMoveWorker *accountapi.RegionMoveRecoveryWorker
 var regionalAgentClient *accountapi.RegionalAccountAgentHTTPClient
 if os.Getenv("ALEXHOST31_REGION_MOVE_ENABLED") == "true" {
  postgres, ok := store.(*accountapi.PostgresStore)
  if !ok { log.Fatal("regional account migration requires ALEXHOST31_DATABASE_URL and PostgreSQL storage") }
  moveStore, err := accountapi.NewPostgresRegionMoveStore(postgres)
  if err != nil { log.Fatalf("configure region move journal: %v", err) }
  agentResolver, err := accountapi.NewPostgresRegionalAgentResolver(postgres, accountapi.EnvironmentRegionAgentTokenSource{})
  if err != nil { log.Fatalf("configure regional agent resolver: %v", err) }
  agentClient := &accountapi.RegionalAccountAgentHTTPClient{Resolver: agentResolver}
  regionalAgentClient = agentClient
  agents := accountapi.RegionalAccountHTTPAgentResolver{Client: agentClient}
  regionMoveCoordinator = &accountapi.RegionMoveCoordinator{Store: moveStore, Agents: agents}
  regionMoveWorker = &accountapi.RegionMoveRecoveryWorker{Store: moveStore, Coordinator: regionMoveCoordinator, Interval: 30*time.Second, BatchSize: 100, OnError: func(err error) { log.Printf("regional migration recovery attempt failed: %v", err) }, OnProcessed: func(count int) { log.Printf("regional migration recovery processed %d operation(s)", count) }}
  log.Printf("regional account migration enabled; agent secrets are loaded per region from the process environment")
 }

 handler:=accountapi.NewHTTPHandlerWithAdminAndWDTTImport(store,cfg,adminEnabled,wdttFingerprintKey)
 if _,ok:=store.(*accountapi.PostgresStore);ok {
  if regionMoveCoordinator != nil {
   handler=accountapi.NewHTTPHandlerWithRegionMoveAndSharedRateLimiter(store,cfg,adminEnabled,wdttFingerprintKey,registrationCipher,sharedLimiter,regionMoveCoordinator)
  } else {
   handler=accountapi.NewHTTPHandlerWithSharedRateLimiter(store,cfg,adminEnabled,wdttFingerprintKey,registrationCipher,sharedLimiter)
  }
 } else if registrationCipher!=nil {
  handler=accountapi.NewHTTPHandlerWithRegistration(store,cfg,adminEnabled,wdttFingerprintKey,registrationCipher)
 }
 if postgres,ok:=store.(*accountapi.PostgresStore);ok && sharedLimiter!=nil {
  go runRateLimitCleanup(ctx,postgres)
 }
 if registrationWorker!=nil {
  go runRegistrationEmailWorker(ctx,*registrationWorker)
  log.Printf("email registration enabled")
 }
 if regionMoveWorker != nil {
  go runRegionMoveRecoveryWorker(ctx, regionMoveWorker)
  log.Printf("regional account migration recovery worker started")
 }

 if os.Getenv("ALEXHOST31_TRAFFIC_COLLECTION_ENABLED") == "true" {
  postgres, ok := store.(*accountapi.PostgresStore)
  if !ok {
   log.Fatal("regional traffic collection requires ALEXHOST31_DATABASE_URL and PostgreSQL storage")
  }
  if regionalAgentClient == nil {
   resolver, err := accountapi.NewPostgresRegionalAgentResolver(postgres, accountapi.EnvironmentRegionAgentTokenSource{})
   if err != nil {
    log.Fatalf("configure regional traffic agent resolver: %v", err)
   }
   regionalAgentClient = &accountapi.RegionalAccountAgentHTTPClient{Resolver: resolver}
  }
  interval := 30 * time.Second
  if configured := os.Getenv("ALEXHOST31_TRAFFIC_COLLECTION_INTERVAL"); configured != "" {
   parsed, err := time.ParseDuration(configured)
   if err != nil || parsed < 15*time.Second {
    log.Printf("invalid ALEXHOST31_TRAFFIC_COLLECTION_INTERVAL %q; using 30s", configured)
   } else {
    interval = parsed
   }
  }
  collector := &accountapi.RegionalTrafficCollector{
   Store: postgres, Agent: regionalAgentClient, Interval: interval, Concurrency: 8,
   OnError: func(err error) { log.Printf("regional traffic collection failed: %v", err) },
   OnCollected: func(count int) { log.Printf("regional traffic collection updated %d account binding(s)", count) },
  }
  go func() {
   if err := collector.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
    log.Printf("regional traffic collector stopped: %v", err)
   }
  }()
  log.Printf("regional traffic collection enabled")
 }
 server:=&http.Server{Addr:addr,Handler:handler,ReadHeaderTimeout:5*time.Second,ReadTimeout:10*time.Second,WriteTimeout:15*time.Second,IdleTimeout:60*time.Second,MaxHeaderBytes:16<<10}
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

func runRegistrationEmailWorker(ctx context.Context, worker accountapi.RegistrationEmailWorker) {
 ticker:=time.NewTicker(2*time.Second)
 defer ticker.Stop()
 for {
  select { case <-ctx.Done(): return; default: }
  workerCtx,cancel:=context.WithTimeout(ctx,50*time.Second)
  worked,err:=worker.RunOne(workerCtx)
  cancel()
  if err!=nil { log.Printf("registration email worker iteration failed") }
  if !worked || err!=nil {
   select { case <-ctx.Done(): return; case <-ticker.C: }
  }
 }
}

func runRateLimitCleanup(ctx context.Context, store *accountapi.PostgresStore) {
 ticker:=time.NewTicker(time.Minute)
 defer ticker.Stop()
 for {
  select {
  case <-ctx.Done(): return
  case <-ticker.C:
   cleanupCtx,cancel:=context.WithTimeout(ctx,5*time.Second)
   _,err:=store.CleanupRateLimits(cleanupCtx,1000)
   cancel()
   if err!=nil { log.Printf("shared rate-limit cleanup failed") }
  }
 }
}

func runRegionMoveRecoveryWorker(ctx context.Context, worker *accountapi.RegionMoveRecoveryWorker) {
 if err := worker.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
  log.Printf("regional account migration recovery worker stopped")
 }
}
