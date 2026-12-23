package main

import (
	"fmt"
	"os"

	"wg-turn-client/accountapi"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: account-user <username>")
		os.Exit(2)
	}
	dbPath := os.Getenv("ALEXHOST31_ACCOUNT_DB")
	password := os.Getenv("ALEXHOST31_NEW_USER_PASSWORD")
	if dbPath == "" || password == "" {
		fmt.Fprintln(os.Stderr, "ALEXHOST31_ACCOUNT_DB and ALEXHOST31_NEW_USER_PASSWORD are required")
		os.Exit(2)
	}
	store, err := accountapi.OpenStore(dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open account store: %v\n", err)
		os.Exit(1)
	}
	if err := store.CreateUser(os.Args[1], password); err != nil {
		fmt.Fprintf(os.Stderr, "create account: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Account %q created. Password hash only is stored.\n", os.Args[1])
}
