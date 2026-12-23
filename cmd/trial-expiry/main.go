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
 ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second)
 defer cancel()
 store,err:=accountapi.OpenPostgresStore(ctx,dsn)
 if err!=nil{fmt.Fprintln(os.Stderr,"could not open trial expiry database");os.Exit(1)}
 defer store.Close()
 count,err:=store.ExpireTrials(ctx,time.Now().UTC())
 if err!=nil{fmt.Fprintf(os.Stderr,"trial expiry failed: %v\n",err);os.Exit(1)}
 fmt.Printf("expired_trials=%d\n",count)
}
