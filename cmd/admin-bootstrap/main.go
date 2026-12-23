package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"wg-turn-client/accountapi"
)

func main() {
	if os.Getenv("ALEXHOST31_ADMIN_BOOTSTRAP_CONFIRM") != "CREATE_FIRST_SUPER_ADMIN" {
		fmt.Fprintln(os.Stderr, "refusing bootstrap: set ALEXHOST31_ADMIN_BOOTSTRAP_CONFIRM=CREATE_FIRST_SUPER_ADMIN explicitly")
		os.Exit(2)
	}
	dsn := strings.TrimSpace(os.Getenv("ALEXHOST31_DATABASE_URL"))
	email := strings.TrimSpace(os.Getenv("ALEXHOST31_ADMIN_BOOTSTRAP_EMAIL"))
	password := os.Getenv("ALEXHOST31_ADMIN_BOOTSTRAP_PASSWORD")
	if dsn == "" || email == "" || password == "" {
		fmt.Fprintln(os.Stderr, "ALEXHOST31_DATABASE_URL, ALEXHOST31_ADMIN_BOOTSTRAP_EMAIL and ALEXHOST31_ADMIN_BOOTSTRAP_PASSWORD are required")
		os.Exit(2)
	}
	store, err := accountapi.OpenPostgresStore(context.Background(), dsn)
	if err != nil {
		fmt.Fprintln(os.Stderr, "could not open PostgreSQL administrator store")
		os.Exit(1)
	}
	defer store.Close()
	if err := store.BootstrapSuperAdmin(email, password); err != nil {
		fmt.Fprintf(os.Stderr, "administrator bootstrap failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Initial super administrator created. Remove bootstrap environment variables now.")
}
