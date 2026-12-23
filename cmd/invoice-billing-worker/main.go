package main

import (
 "context"
 "fmt"
 "os"
 "strings"
 "time"

 "wg-turn-client/accountapi"
)

func main(){
 dsn:=strings.TrimSpace(os.Getenv("ALEXHOST31_DATABASE_URL"))
 if dsn==""{fmt.Fprintln(os.Stderr,"ALEXHOST31_DATABASE_URL is required");os.Exit(2)}
 ctx,cancel:=context.WithTimeout(context.Background(),60*time.Second)
 defer cancel()
 store,err:=accountapi.OpenPostgresStore(ctx,dsn)
 if err!=nil{fmt.Fprintln(os.Stderr,"could not open invoice billing database");os.Exit(1)}
 defer store.Close()
 report,err:=store.ProcessDueInvoiceBilling(ctx,time.Now().UTC())
 if err!=nil{fmt.Fprintf(os.Stderr,"invoice billing failed: %v\n",err);os.Exit(1)}
 fmt.Printf("accounts=%d subscription_periods_paid=%d subscription_periods_past_due=%d device_periods_paid=%d device_periods_past_due=%d trials_expired=%d subscriptions_expired=%d\n",
  report.AccountsProcessed,report.SubscriptionPeriodsCharged,report.SubscriptionPeriodsPastDue,report.DevicePeriodsCharged,report.DevicesPastDue,report.TrialsExpired,report.SubscriptionsExpired)
}
