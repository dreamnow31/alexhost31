package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	dsn := os.Getenv("ALEXHOST31_DATABASE_URL")
	if dsn == "" { log.Fatal("ALEXHOST31_DATABASE_URL is required") }
	dir := os.Getenv("ALEXHOST31_MIGRATIONS_DIR")
	if dir == "" { dir = "migrations/postgres" }
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db, err := sql.Open("pgx", dsn)
	if err != nil { log.Fatalf("open PostgreSQL: %v", err) }
	defer db.Close()
	if err := db.PingContext(ctx); err != nil { log.Fatalf("connect PostgreSQL: %v", err) }
	if _, err := db.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations (version TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())"); err != nil {
		log.Fatalf("create migration ledger: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil { log.Fatalf("read migrations directory: %v", err) }
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") { names = append(names, entry.Name()) }
	}
	sort.Strings(names)
	for _, name := range names {
		var applied bool
		if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)", name).Scan(&applied); err != nil {
			log.Fatalf("check migration %s: %v", name, err)
		}
		if applied { log.Printf("already applied: %s", name); continue }
		content, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil { log.Fatalf("read migration %s: %v", name, err) }
		statements, err := splitMigration(string(content))
		if err != nil { log.Fatalf("parse migration %s: %v", name, err) }
		tx, err := db.BeginTx(ctx, nil)
		if err != nil { log.Fatalf("begin migration %s: %v", name, err) }
		for i, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				_ = tx.Rollback()
				log.Fatalf("migration %s statement %d failed: %v", name, i+1, err)
			}
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations(version) VALUES ($1)", name); err != nil {
			_ = tx.Rollback()
			log.Fatalf("record migration %s: %v", name, err)
		}
		if err := tx.Commit(); err != nil { log.Fatalf("commit migration %s: %v", name, err) }
		log.Printf("applied: %s", name)
	}
}

func splitMigration(source string) ([]string, error) {
	var clean []string
	for _, line := range strings.Split(source, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "--") { continue }
		clean = append(clean, line)
	}
	var statements []string
	for _, part := range strings.Split(strings.Join(clean, "\n"), ";") {
		statement := strings.TrimSpace(part)
		if statement != "" { statements = append(statements, statement) }
	}
	if len(statements) == 0 { return nil, errors.New("migration contains no SQL statements") }
	return statements, nil
}
