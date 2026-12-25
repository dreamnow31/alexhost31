package accountapi

import (
    "crypto/sha256"
    "database/sql"
    "errors"
    "fmt"
    "os"
    "path/filepath"
    "strings"
    "sync"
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
    for _, migration := range []string{"001_account_core.sql", "002_regions_and_account_moves.sql", "005_account_region_entitlements.sql", "006_admin_roles_addons.sql", "007_tarvis_import_staging.sql", "008_tarvis_import_invariants.sql", "009_tarvis_import_directional_traffic.sql", "010_tarvis_import_labels_directional_speed.sql"} {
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
    if _, err = db.Exec("INSERT INTO regions(id,display_name,country_code,api_base_url,status) VALUES('test-offline','Offline region','DE','https://offline.invalid','offline')"); err != nil { t.Fatal(err) }
    if _, err = db.Exec("INSERT INTO regions(id,display_name,country_code,api_base_url,maintenance) VALUES('test-maint','Maintenance region','DE','https://maintenance.invalid',TRUE)"); err != nil { t.Fatal(err) }
    token := "tarvis-admin-store-test-token"
    tokenHash := sha256.Sum256([]byte(token))
    if _, err = db.Exec("INSERT INTO account_sessions(token_hash,account_id,expires_at) VALUES($1,$2::uuid,now()+interval '1 hour')", tokenHash[:], adminID); err != nil { t.Fatal(err) }
    req := TarvisImportStageRequest{TargetRegionID:"test-de", IdempotencyKey:"tarvis-store-test-0001", SourceFormatVersion:4}
    copy(req.RequestSHA256[:], tarvisStoreTestBytes32(3))
    var source [32]byte; copy(source[:], tarvisStoreTestBytes32(5))
    quota := int64(1000000); speed := 25
    req.Clients = []TarvisImportStageClient{{SourceRecordSHA256:source, SourceLabel:"TARVIS test client", SourceStatus:"active", TrafficBytes:1234, QuotaBytes:&quota, SpeedLimitMbps:&speed, DownloadSpeedKbps:512, UploadSpeedKbps:256}}
    store := &PostgresStore{db:db}
    regions, err := store.ListAdminImportRegions(token)
    if err != nil { t.Fatalf("list TARVIS target regions: %v", err) }
    if len(regions) != 1 || regions[0].ID != "test-de" || regions[0].CountryCode != "DE" {
        t.Fatalf("unexpected TARVIS target regions: %+v", regions)
    }
    unavailable := req
    unavailable.TargetRegionID = "test-offline"
    unavailable.IdempotencyKey = "tarvis-offline-0001"
    copy(unavailable.RequestSHA256[:], tarvisStoreTestBytes32(17))
    if _, err = store.StageTarvisImport(token, unavailable); !errors.Is(err, ErrTarvisImportRegionUnavailable) {
        t.Fatalf("offline region staging error=%v, want unavailable", err)
    }
    unavailable.TargetRegionID = "test-maint"
    unavailable.IdempotencyKey = "tarvis-maintenance-01"
    copy(unavailable.RequestSHA256[:], tarvisStoreTestBytes32(18))
    if _, err = store.StageTarvisImport(token, unavailable); !errors.Is(err, ErrTarvisImportRegionUnavailable) {
        t.Fatalf("maintenance region staging error=%v, want unavailable", err)
    }

    // Directional counters and split quotas must survive staging without flattening.
    splitRequest := req
    splitRequest.IdempotencyKey = "tarvis-split-quota-0001"
    copy(splitRequest.RequestSHA256[:], tarvisStoreTestBytes32(11))
    downloadQuota := int64(2_000_000)
    splitClient := req.Clients[0]
    splitClient.SourceLabel = "Directional speed client"
    splitClient.TrafficBytes = 579
    splitClient.DownloadTrafficBytes = 123
    splitClient.UploadTrafficBytes = 456
    splitClient.DownloadSpeedKbps = 2048
    splitClient.UploadSpeedKbps = 1024
    splitClient.QuotaMode = "split"
    splitClient.QuotaBytes = nil
    splitClient.DownloadQuotaBytes = &downloadQuota
    splitClient.UploadQuotaBytes = nil // unlimited upload quota is meaningful in split mode
    splitRequest.Clients = []TarvisImportStageClient{splitClient}
    splitOperation, splitErr := store.StageTarvisImport(token, splitRequest)
    if splitErr != nil { t.Fatalf("stage split quota client: %v", splitErr) }
    var downTraffic, upTraffic int64
    var quotaMode string
    var downQuota sql.NullInt64
    var upQuota sql.NullInt64
    var totalQuota sql.NullInt64
    var sourceLabel string
    var downSpeed, upSpeed int64
    if err = db.QueryRow(`SELECT source_download_traffic_bytes, source_upload_traffic_bytes,
        source_quota_mode, source_quota_bytes, source_download_quota_bytes, source_upload_quota_bytes,
        source_label, source_download_speed_kbps, source_upload_speed_kbps
        FROM tarvis_import_clients WHERE operation_id=$1::uuid AND client_index=0`,
        splitOperation.OperationID).Scan(&downTraffic, &upTraffic, &quotaMode, &totalQuota, &downQuota, &upQuota,
        &sourceLabel, &downSpeed, &upSpeed); err != nil {
        t.Fatal(err)
    }
    if downTraffic != 123 || upTraffic != 456 || quotaMode != "split" ||
        totalQuota.Valid || !downQuota.Valid || downQuota.Int64 != downloadQuota || upQuota.Valid ||
        sourceLabel != "Directional speed client" || downSpeed != 2048 || upSpeed != 1024 {
        t.Fatalf("split quota staging lost directionality: down=%d up=%d mode=%q total=%+v downQuota=%+v upQuota=%+v",
            downTraffic, upTraffic, quotaMode, totalQuota, downQuota, upQuota)
    }

    invalidCases := []struct {
        name string
        client TarvisImportStageClient
    }{
        {"split_with_total_quota", func() TarvisImportStageClient { c := splitClient; c.QuotaBytes = &quota; return c }()},
        {"total_with_directional_quota", func() TarvisImportStageClient { c := req.Clients[0]; c.DownloadQuotaBytes = &downloadQuota; return c }()},
        {"unknown_quota_mode", func() TarvisImportStageClient { c := req.Clients[0]; c.QuotaMode = "combined"; return c }()},
        {"negative_download_traffic", func() TarvisImportStageClient { c := req.Clients[0]; c.DownloadTrafficBytes = -1; return c }()},
        {"negative_download_speed", func() TarvisImportStageClient { c := req.Clients[0]; c.DownloadSpeedKbps = -1; return c }()},
        {"oversized_upload_speed", func() TarvisImportStageClient { c := req.Clients[0]; c.UploadSpeedKbps = 10_000_001; return c }()},
        {"source_label_over_limit", func() TarvisImportStageClient { c := req.Clients[0]; c.SourceLabel = strings.Repeat("x", 81); return c }()},
        {"source_label_control_character", func() TarvisImportStageClient { c := req.Clients[0]; c.SourceLabel = "unsafe" + string(rune(10)) + "label"; return c }()},
        {"negative_upload_quota", func() TarvisImportStageClient { c := splitClient; negative := int64(-1); c.UploadQuotaBytes = &negative; return c }()},
    }
    for i, invalid := range invalidCases {
        invalidRequest := req
        invalidRequest.IdempotencyKey = fmt.Sprintf("tarvis-invalid-shape-%02d", i)
        invalidRequest.Clients = []TarvisImportStageClient{invalid.client}
        if _, stageErr := store.StageTarvisImport(token, invalidRequest); stageErr == nil {
            t.Errorf("accepted invalid TARVIS quota/counter shape %q", invalid.name)
        }
    }
    zeroDigestRequest := req
    zeroDigestRequest.RequestSHA256 = [32]byte{}
    if _, err = store.StageTarvisImport(token, zeroDigestRequest); err == nil {
        t.Fatal("accepted an all-zero TARVIS request digest")
    }
    first, err := store.StageTarvisImport(token, req); if err != nil { t.Fatalf("stage: %v", err) }
    replay, err := store.StageTarvisImport(token, req)
    if err != nil || replay.OperationID != first.OperationID { t.Fatalf("idempotent replay=%+v err=%v", replay, err) }

    stagedStatus, err := store.GetTarvisImportOperation(token, first.OperationID)
    if err != nil { t.Fatalf("read staged TARVIS status: %v", err) }
    if stagedStatus.OperationID != first.OperationID || stagedStatus.State != TarvisImportStaged ||
        len(stagedStatus.Clients) != 1 || stagedStatus.Clients[0].ClientIndex != 0 ||
        stagedStatus.Clients[0].SourceLabel != "TARVIS test client" ||
        stagedStatus.Clients[0].SourceStatus != "active" || stagedStatus.Clients[0].State != "staged" {
        t.Fatalf("unexpected staged TARVIS status: %+v", stagedStatus)
    }
    if _, err = store.GetTarvisImportOperation(token, "not-a-uuid"); err == nil {
        t.Fatal("accepted malformed TARVIS status operation ID")
    }
    if _, err = store.GetTarvisImportOperation(token, "22222222-2222-4222-8222-222222222222"); !errors.Is(err, ErrTarvisImportOperationNotFound) {
        t.Fatalf("missing TARVIS operation error=%v", err)
    }

    // Concurrent first submissions with the same key and digest must all
    // converge on the one durable operation rather than leaking a unique error.
    concurrentReq := req
    concurrentReq.IdempotencyKey = "tarvis-concurrent-0001"
    const workers = 8
    var wg sync.WaitGroup
    results := make(chan TarvisImportOperation, workers)
    failures := make(chan error, workers)
    for i := 0; i < workers; i++ {
        wg.Add(1)
        go func() {
            defer wg.Done()
            operation, stageErr := store.StageTarvisImport(token, concurrentReq)
            if stageErr != nil { failures <- stageErr; return }
            results <- operation
        }()
    }
    wg.Wait()
    close(results)
    close(failures)
    for stageErr := range failures { t.Errorf("concurrent idempotent stage: %v", stageErr) }
    var concurrentID string
    for operation := range results {
        if concurrentID == "" { concurrentID = operation.OperationID }
        if operation.OperationID != concurrentID { t.Errorf("concurrent requests created different operations: %s vs %s", operation.OperationID, concurrentID) }
    }
    if concurrentID == "" { t.Fatal("no concurrent request returned an operation") }

    if validTarvisFailureCode("region_timeout-2") != true ||
        validTarvisFailureCode("Region timeout") || validTarvisFailureCode("secret=abc") ||
        validTarvisFailureCode(strings.Repeat("a", 65)) {
        t.Fatal("TARVIS failure code allowlist accepted unsafe input")
    }
    if validTarvisIdempotencyKey("tarvis-safe_01") != true ||
        validTarvisIdempotencyKey("bad key!!") || validTarvisIdempotencyKey("short") {
        t.Fatal("TARVIS idempotency key validation is incorrect")
    }
    conflict := req; copy(conflict.RequestSHA256[:], tarvisStoreTestBytes32(9))
    if _, err = store.StageTarvisImport(token, conflict); !errors.Is(err, ErrTarvisImportIdempotencyConflict) { t.Fatalf("conflict err=%v", err) }
    moved, err := store.TransitionTarvisImportOperation(token, first.OperationID, TarvisImportProvisioning, "")
    if err != nil || moved.State != TarvisImportProvisioning { t.Fatalf("provision transition=%+v err=%v", moved, err) }
    if _, err = store.TransitionTarvisImportOperation(token, first.OperationID, TarvisImportCompleted, ""); err == nil { t.Fatal("skipped verification and completed operation") }
    if _, err = store.TransitionTarvisImportOperation(token, first.OperationID, TarvisImportVerifying, "region_timeout"); err == nil { t.Fatal("accepted a failure code for a non-failure state") }
    if _, err = store.TransitionTarvisImportOperation(token, first.OperationID, TarvisImportVerifying, ""); err != nil { t.Fatalf("verify transition: %v", err) }
    completed, err := store.TransitionTarvisImportOperation(token, first.OperationID, TarvisImportCompleted, "")
    if err != nil || completed.State != TarvisImportCompleted || completed.CompletedAt == nil { t.Fatalf("complete transition=%+v err=%v", completed, err) }
    completedStatus, err := store.GetTarvisImportOperation(token, first.OperationID)
    if err != nil || completedStatus.State != TarvisImportCompleted || completedStatus.CompletedAt == nil {
        t.Fatalf("completed TARVIS status=%+v err=%v", completedStatus, err)
    }

    // Reject only new TARVIS audit events; existing audit history remains valid.
    if _, err = db.Exec(`CREATE FUNCTION reject_tarvis_audit_test() RETURNS trigger
        LANGUAGE plpgsql AS $$
        BEGIN
            IF NEW.event_type IN ('tarvis_import.staged', 'tarvis_import.state_changed') THEN
                RAISE EXCEPTION 'intentional TARVIS audit failure for transaction test';
            END IF;
            RETURN NEW;
        END;
        $$`); err != nil {
        t.Fatal(err)
    }
    if _, err = db.Exec(`CREATE TRIGGER reject_tarvis_audit_test
        BEFORE INSERT ON account_audit_events
        FOR EACH ROW EXECUTE FUNCTION reject_tarvis_audit_test()`); err != nil {
        t.Fatal(err)
    }

    // An audit failure must roll back the operation and every staged client.
    rollbackReq := req
    rollbackReq.IdempotencyKey = "tarvis-audit-rollback-01"
    if _, err = store.StageTarvisImport(token, rollbackReq); err == nil {
        t.Fatal("staging succeeded despite a rejected audit event")
    }
    var persisted int
    if err = db.QueryRow(`SELECT count(*) FROM tarvis_import_operations
        WHERE admin_actor_id=$1::uuid AND idempotency_key=$2`, adminID, rollbackReq.IdempotencyKey).Scan(&persisted); err != nil {
        t.Fatal(err)
    }
    if persisted != 0 {
        t.Fatalf("failed audit left %d durable TARVIS operations", persisted)
    }

    // A failed state-change audit must leave the previous state intact.
    if _, err = store.TransitionTarvisImportOperation(token, concurrentID, TarvisImportProvisioning, ""); err == nil {
        t.Fatal("state transition succeeded despite a rejected audit event")
    }
    var state string
    if err = db.QueryRow(`SELECT state FROM tarvis_import_operations WHERE operation_id=$1::uuid`, concurrentID).Scan(&state); err != nil {
        t.Fatal(err)
    }
    if state != string(TarvisImportStaged) {
        t.Fatalf("failed state audit left operation in %q, want %q", state, TarvisImportStaged)
    }
}

func tarvisStoreTestBytes32(seed byte) []byte {
    value := make([]byte, 32)
    for i := range value { value[i] = seed }
    return value
}