package main

import (
	"context"
	"fmt"
	"os"

	"wg-turn-client/accountapi"
)

func main() {
	if len(os.Args) != 3 || (os.Args[2] != "grant" && os.Args[2] != "revoke") {
		fmt.Fprintln(os.Stderr, "usage: account-admin <username> grant|revoke")
		os.Exit(2)
	}
	dsn := os.Getenv("ALEXHOST31_DATABASE_URL")
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "ALEXHOST31_DATABASE_URL is required")
		os.Exit(2)
	}
	store, err := accountapi.OpenPostgresStore(context.Background(), dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open PostgreSQL account store: %v\n", err)
		os.Exit(1)
	}
	defer store.Close()
	enabled := os.Args[2] == "grant"
	if err := store.SetAccountAdmin(os.Args[1], enabled); err != nil {
		fmt.Fprintf(os.Stderr, "update administrator role: %v\n", err)
		os.Exit(1)
	}
	if enabled {
		fmt.Printf("Administrator role granted to %q.\n", os.Args[1])
	} else {
		fmt.Printf("Administrator role revoked from %q.\n", os.Args[1])
	}
}
