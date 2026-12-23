package main

import (
	"context"
	"fmt"
	"os"

	"wg-turn-client/accountapi"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: account-user <username>")
		os.Exit(2)
	}
	password := os.Getenv("ALEXHOST31_NEW_USER_PASSWORD")
	if password == "" {
		fmt.Fprintln(os.Stderr, "ALEXHOST31_NEW_USER_PASSWORD is required")
		os.Exit(2)
	}
	var createUser func(string, string) error
	if dsn := os.Getenv("ALEXHOST31_DATABASE_URL"); dsn != "" {
		store, err := accountapi.OpenPostgresStore(context.Background(), dsn)
		if err != nil { fmt.Fprintf(os.Stderr, "open PostgreSQL account store: %v\n", err); os.Exit(1) }
		defer store.Close()
		createUser = store.CreateUser
	} else {
		dbPath := os.Getenv("ALEXHOST31_ACCOUNT_DB")
		if dbPath == "" { fmt.Fprintln(os.Stderr, "set ALEXHOST31_DATABASE_URL or ALEXHOST31_ACCOUNT_DB"); os.Exit(2) }
		store, err := accountapi.OpenStore(dbPath)
		if err != nil { fmt.Fprintf(os.Stderr, "open account store: %v\n", err); os.Exit(1) }
		createUser = store.CreateUser
	}
	if err := createUser(os.Args[1], password); err != nil {
		fmt.Fprintf(os.Stderr, "create account: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Account %q created. Password hash only is stored.\n", os.Args[1])
}
