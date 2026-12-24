package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"wg-turn-client/accountapi"
)

func main() {
	if len(os.Args) != 3 || os.Args[1] != "rotate-token" {
		fmt.Fprintln(os.Stderr, "usage: region-agent-admin rotate-token <region-id>")
		os.Exit(2)
	}
	dsn := os.Getenv("ALEXHOST31_DATABASE_URL")
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "ALEXHOST31_DATABASE_URL is required")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	store, err := accountapi.OpenPostgresStore(ctx, dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open account database: %v\n", err)
		os.Exit(1)
	}
	defer store.Close()

	token, err := store.CreateRegionAgentCredential(os.Args[2])
	if err != nil {
		fmt.Fprintf(os.Stderr, "rotate region agent credential: %v\n", err)
		os.Exit(1)
	}
	// The raw token is emitted once for secure provisioning into the region
	// agent's secret store. It is never written to the central database.
	fmt.Println(token)
}
