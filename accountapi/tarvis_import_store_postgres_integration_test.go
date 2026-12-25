package accountapi

import (
    "crypto/sha256"
    "database/sql"
    "errors"
    "fmt"
    "os"
    "path/filepath"
    "strings"
    "testing"
    "time"

    "github.com/jackc/pgx/v5"
    "github.com/jackc/pgx/v5/stdlib"
)

func TestPostgresTarvisImportStoreIdempotencyAndTransitions(t *testing.T) {
    dsn := strings.TrimSpace(os.Getenv("ALEXHOST31_TEST_POSTGRES_DSN"))
    if dsn == "" { t.Skip("set ALEXHOST31_TEST_POSTGRES_DSN to run PostgreSQL integration tests") }
    adminDB, err := sql.Open("pgx", dsn); if err != nil { t.Fatal(err) }; defer adminDB.Close()
    if err = adminDB.Ping(); err != nil { t.Fatal(err) }
    schema := fmt.Sprintf("alexhost31_tarvis_store_%d", time.Now().UnixNano())
    if _, err = adminDB.Exec("CREATE SCHEMA " + schema); err != nil { t.Fatal(err) }
    defer func() { _, _ = adminDB.Exec("DROP SCHEMA " + schema + " CASCADE") }()
    cfg, err := pgx.ParseConfig(dsn); if err != nil { t.Fatal(err) }
    cfg.RuntimeParams["search_path"] = schema + ",public"
    db := stdlib.OpenDB(*cfg); defer db.Close()
    for _, migration := range []string{"001_account_core.sql", "002_regions_and_account_moves.sql", "005_account_region_entitlements.sql", "007_tarvis_import_staging.sql"} {
        raw, e := os.ReadFile(filepath.Join("..", "migrations", "postgres", migration)); if e != nil { t.Fatal(e) }
        var lines []string
        for _, line := range strings.Split(string(raw), "\n") { if !strings.HasPrefix(strings.TrimSpace(line), "--") { lines = append(lines, line) } }
        for _, statement := range strings.Split(strings.Join(lines, "\n"), ";") {
            statement = strings.TrimSpace(statement); if statement == "" { continue }
            if _, e = db.Exec(statement); e != nil { t.Fatalf("apply %s: %v", migration, e) }
        }
    }
    adminID := "10000000-0000-4000-8000-000000000001"
    if _, err = db.Exec("INSERT INTO accounts(id,username,username_normalized,password_hash,role) VALUES($1::uuid,'tarvis.admin','tarvis.admin','hash','admin')", adminID); err != nil { t.Fatal(err) }
    if _, err = db.Exec("INSERT INTO regions(id,display_name,country_code,api_base_url) VALUES('test-de','Test region','DE','https://region.invalid')"); err != nil { t.Fatal(err) }
    token := "tarvis-admin-store-test-token"
    tokenHash := sha256.Sum256([]byte(token))
    if _, err = db.Exec("INSERT INTO account_sessions(token_hash,account_id,expires_at) VALUES($1,$2::uuid,now()+interval '1 hour')", tokenHash[:], adminID); err != nil { t.Fatal(err) }
    req := TarvisImportStageRequest{TargetRegionID:"test-de", IdempotencyKey:"tarvis-store-test-0001", SourceFormatVersion:4}
    copy(req.RequestSHA256[:], tarvisStoreTestBytes32(3))
    var source [32]byte; copy(source[:], tarvisStoreTestBytes32(5))
    quota := int64(1000000); speed := 25
    req.Clients = []TarvisImportStageClient{{SourceRecordSHA256:source, SourceStatus:"active", TrafficBytes:1234, QuotaBytes:&quota, SpeedLimitMbps:&speed}}
    store := &PostgresStore{db:db}
    first, err := store.StageTarvisImport(token, req); if err != nil { t.Fatalf("stage: %v", err) }
    replay, err := store.StageTarvisImport(token, req)
    if err != nil || replay.OperationID != first.OperationID { t.Fatalf("idempotent replay=%+v err=%v", replay, err) }
    conflict := req; copy(conflict.RequestSHA256[:], tarvisStoreTestBytes32(9))
    if _, err = store.StageTarvisImport(token, conflict); !errors.Is(err, ErrTarvisImportIdempotencyConflict) { t.Fatalf("conflict err=%v", err) }
    moved, err := store.TransitionTarvisImportOperation(token, first.OperationID, TarvisImportProvisioning, "")
    if err != nil || moved.State != TarvisImportProvisioning { t.Fatalf("provision transition=%+v err=%v", moved, err) }
    if _, err = store.TransitionTarvisImportOperation(token, first.OperationID, TarvisImportCompleted, ""); err == nil { t.Fatal("skipped verification and completed operation") }
    if _, err = store.TransitionTarvisImportOperation(token, first.OperationID, TarvisImportVerifying, ""); err != nil { t.Fatalf("verify transition: %v", err) }
    completed, err := store.TransitionTarvisImportOperation(token, first.OperationID, TarvisImportCompleted, "")
    if err != nil || completed.State != TarvisImportCompleted || completed.CompletedAt == nil { t.Fatalf("complete transition=%+v err=%v", completed, err) }
}

func tarvisStoreTestBytes32(seed byte) []byte {
    value := make([]byte, 32)
    for i := range value { value[i] = seed }
    return value
}