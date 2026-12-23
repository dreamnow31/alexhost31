package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"wg-turn-client/accountapi"
)

func main() {
	dbPath := os.Getenv("ALEXHOST31_ACCOUNT_DB")
	if dbPath == "" {
		log.Fatal("ALEXHOST31_ACCOUNT_DB must point to a private persistent account database file")
	}
	store, err := accountapi.OpenStore(dbPath)
	if err != nil {
		log.Fatalf("open account store: %v", err)
	}
	addr := os.Getenv("ALEXHOST31_ACCOUNT_API_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8090"
	}
	server := &http.Server{
		Addr: addr,
		Handler: accountapi.NewHTTPHandler(store),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout: 60 * time.Second,
		MaxHeaderBytes: 16 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()
	log.Printf("AlexHost31 account API listening on %s", addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("account API stopped: %v", err)
	}
}
