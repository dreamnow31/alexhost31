package accountapi

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

func TestPostgresTarvisImportStagingSchema(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("ALEXHOST31_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("set ALEXHOST31_TEST_POSTGRES_DSN to run PostgreSQL integration tests")
	}
	adminDB, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer adminDB.Close()
	if err = adminDB.Ping(); err != nil {
		t.Fatal(err)
	}

	schema := fmt.Sprintf("alexhost31_tarvis_%d", time.Now().UnixNano())
	if _, err = adminDB.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = adminDB.Exec("DROP SCHEMA " + schema + " CASCADE") }()

	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeParams["search_path"] = schema + ",public"
	db := stdlib.OpenDB(*cfg)
	defer db.Close()

	for _, migration := range []string{
		"001_account_core.sql",
		"002_regions_and_account_moves.sql",
		"005_account_region_entitlements.sql",
		"007_tarvis_import_staging.sql",
		"008_tarvis_import_invariants.sql",
		"009_tarvis_import_directional_traffic.sql",
		"010_tarvis_import_metadata_bounds.sql",
		"011_tarvis_import_target_plan.sql",
		"012_tarvis_import_labels_directional_speed.sql",
	} {
		raw, readErr := os.ReadFile(filepath.Join("..", "migrations", "postgres", migration))
		if readErr != nil {
			t.Fatal(readErr)
		}
		var executable []string
		for _, line := range strings.Split(string(raw), "\n") {
			if !strings.HasPrefix(strings.TrimSpace(line), "--") {
				executable = append(executable, line)
			}
		}
		for _, statement := range strings.Split(strings.Join(executable, "\n"), ";") {
			statement = strings.TrimSpace(statement)
			if statement == "" {
				continue
			}
			if _, execErr := db.Exec(statement); execErr != nil {
				t.Fatalf("apply %s: %v", migration, execErr)
			}
		}
	}

	adminID := "10000000-0000-4000-8000-000000000001"
	operationID := "20000000-0000-4000-8000-000000000001"
	if _, err = db.Exec(
		"INSERT INTO accounts(id,username,username_normalized,password_hash) VALUES($1::uuid,'tarvis.admin','tarvis.admin','hash')",
		adminID,
	); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(
		"INSERT INTO regions(id,display_name,country_code,api_base_url) VALUES('test-de','Test region','DE','https://region.invalid')",
	); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO plans(id,name,monthly_price_kopecks,is_active) VALUES('tarvis-basic','TARVIS basic',0,TRUE)"); err != nil {
		t.Fatal(err)
	}

	digest := make([]byte, 32)
	for i := range digest {
		digest[i] = byte(i + 1)
	}
	_, err = db.Exec(`
		INSERT INTO tarvis_import_operations(
			operation_id,admin_actor_id,target_region_id,idempotency_key,request_sha256,
			source_format_version,state,client_count
		) VALUES($1::uuid,$2::uuid,'test-de','tarvis-idem-0001',$3,4,'staged',1)
	`, operationID, adminID, digest)
	if err != nil {
		t.Fatalf("insert durable import operation: %v", err)
	}

	// Database-level guards duplicate the service allowlists.
	_, err = db.Exec(`
		INSERT INTO tarvis_import_operations(
			operation_id,admin_actor_id,target_region_id,idempotency_key,request_sha256,
			source_format_version,state,client_count
		) VALUES($1::uuid,$2::uuid,'test-de','bad key!!',$3,4,'staged',1)
	`, "20000000-0000-4000-8000-000000000003", adminID, digest)
	if err == nil {
		t.Fatal("database accepted an invalid idempotency key")
	}
	_, err = db.Exec(`
		INSERT INTO tarvis_import_operations(
			operation_id,admin_actor_id,target_region_id,idempotency_key,request_sha256,
			source_format_version,state,client_count
		) VALUES($1::uuid,$2::uuid,'test-de','tarvis-zero-digest-01',$3,4,'staged',1)
	`, "20000000-0000-4000-8000-000000000004", adminID, make([]byte, 32))
	if err == nil {
		t.Fatal("database accepted an all-zero request digest")
	}
	_, err = db.Exec(`
		INSERT INTO tarvis_import_operations(
			operation_id,admin_actor_id,target_region_id,idempotency_key,request_sha256,
			source_format_version,state,client_count
		) VALUES($1::uuid,$2::uuid,'test-de','tarvis-zero-count-01',$3,4,'staged',0)
	`, "20000000-0000-4000-8000-000000000005", adminID, digest)
	if err == nil {
		t.Fatal("database accepted an empty import")
	}

	// The same administrator cannot create a second operation with the same key.
	_, err = db.Exec(`
		INSERT INTO tarvis_import_operations(
			operation_id,admin_actor_id,target_region_id,idempotency_key,request_sha256,
			source_format_version,state,client_count
		) VALUES($1::uuid,$2::uuid,'test-de','tarvis-idem-0001',$3,4,'staged',1)
	`, "20000000-0000-4000-8000-000000000002", adminID, digest)
	if err == nil {
		t.Fatal("duplicate administrator-scoped idempotency key was accepted")
	}

	_, err = db.Exec(`
		INSERT INTO tarvis_import_clients(
			operation_id,client_index,source_record_sha256,source_status,
			source_traffic_bytes,source_quota_bytes,source_speed_limit_mbps,state
		) VALUES($1::uuid,0,$2,'active',1234,1000000,25,'staged')
	`, operationID, digest)
	if err != nil {
		t.Fatalf("insert sanitized staged client: %v", err)
	}

	var count int
	if err = db.QueryRow("SELECT count(*) FROM tarvis_import_clients WHERE operation_id=$1::uuid", operationID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("staged client count=%d, want 1", count)
	}

	_, err = db.Exec(`
		INSERT INTO tarvis_import_clients(
			operation_id,client_index,target_plan_id,duration_days,source_label,
			source_record_sha256,source_status,source_download_speed_kbps,source_upload_speed_kbps,state
		) VALUES($1::uuid,1,'tarvis-basic',30,'Main client',$2,'active',100,200,'staged')
	`, operationID, bytesOfLength32(13))
	if err != nil {
		t.Fatalf("valid target plan, label and directional speeds rejected: %v", err)
	}

	// New metadata bounds are also enforced for direct SQL writers.
	_, err = db.Exec(`
		INSERT INTO tarvis_import_clients(operation_id,client_index,target_plan_id,duration_days,source_record_sha256,source_status,state)
		VALUES($1::uuid,9,'tarvis-basic',0,$2,'active','staged')
	`, operationID, bytesOfLength32(14))
	if err == nil { t.Fatal("database accepted an invalid target plan duration") }
	_, err = db.Exec(`
		INSERT INTO tarvis_import_clients(operation_id,client_index,source_label,source_record_sha256,source_status,state)
		VALUES($1::uuid,10,E'bad\\nlabel',$2,'active','staged')
	`, operationID, bytesOfLength32(15))
	if err == nil { t.Fatal("database accepted control characters in a source label") }
	_, err = db.Exec(`
		INSERT INTO tarvis_import_clients(operation_id,client_index,source_download_speed_kbps,source_record_sha256,source_status,state)
		VALUES($1::uuid,11,10000001,$2,'active','staged')
	`, operationID, bytesOfLength32(16))
	if err == nil { t.Fatal("database accepted an out-of-range directional speed") }
	_, err = db.Exec(`
		INSERT INTO tarvis_import_clients(operation_id,client_index,source_traffic_bytes,source_record_sha256,source_status,state)
		VALUES($1::uuid,12,2305843009213693952,$2,'active','staged')
	`, operationID, bytesOfLength32(17))
	if err == nil { t.Fatal("database accepted an out-of-range traffic counter") }
	_, err = db.Exec(`
		INSERT INTO tarvis_import_clients(operation_id,client_index,source_quota_bytes,source_record_sha256,source_status,state)
		VALUES($1::uuid,13,1000000000000001,$2,'active','staged')
	`, operationID, bytesOfLength32(18))
	if err == nil { t.Fatal("database accepted an out-of-range quota") }

    // Directional quota shape and counters are also enforced for direct SQL writers.
    _, err = db.Exec(`
        INSERT INTO tarvis_import_clients(
            operation_id,client_index,source_record_sha256,source_status,
            source_quota_mode,source_quota_bytes,state
        ) VALUES($1::uuid,6,$2,'active','split',1000,'staged')
    `, operationID, bytesOfLength32(10))
    if err == nil {
        t.Fatal("database accepted a total quota alongside split quota mode")
    }
    _, err = db.Exec(`
        INSERT INTO tarvis_import_clients(
            operation_id,client_index,source_record_sha256,source_status,
            source_quota_mode,source_download_quota_bytes,state
        ) VALUES($1::uuid,7,$2,'active','total',1000,'staged')
    `, operationID, bytesOfLength32(11))
    if err == nil {
        t.Fatal("database accepted directional quotas in total quota mode")
    }
    _, err = db.Exec(`
        INSERT INTO tarvis_import_clients(
            operation_id,client_index,source_record_sha256,source_status,
            source_download_traffic_bytes,state
        ) VALUES($1::uuid,8,$2,'active',-1,'staged')
    `, operationID, bytesOfLength32(12))
    if err == nil {
        t.Fatal("database accepted a negative directional traffic counter")
    }

	invalidDigest := []byte{1, 2, 3}
	_, err = db.Exec(`
		INSERT INTO tarvis_import_clients(
			operation_id,client_index,source_record_sha256,source_status,state
		) VALUES($1::uuid,14,$2,'active','staged')
	`, operationID, invalidDigest)
	if err == nil {
		t.Fatal("invalid source-record digest length was accepted")
	}

	_, err = db.Exec(`
		INSERT INTO tarvis_import_clients(
			operation_id,client_index,source_record_sha256,source_status,source_traffic_bytes,state
		) VALUES($1::uuid,2,$2,'active',-1,'staged')
	`, operationID, bytesOfLength32(7))
	if err == nil {
		t.Fatal("negative source traffic counter was accepted")
	}

	_, err = db.Exec(`
		INSERT INTO tarvis_import_clients(
			operation_id,client_index,source_record_sha256,source_status,source_speed_limit_mbps,state
		) VALUES($1::uuid,3,$2,'active',100001,'staged')
	`, operationID, bytesOfLength32(8))
	if err == nil {
		t.Fatal("out-of-range source speed limit was accepted")
	}

	_, err = db.Exec(`
		INSERT INTO tarvis_import_clients(
			operation_id,client_index,source_record_sha256,source_status,state
		) VALUES($1::uuid,4,$2,'active','staged')
	`, operationID, make([]byte, 32))
	if err == nil {
		t.Fatal("all-zero source record digest was accepted")
	}

	_, err = db.Exec(`
		INSERT INTO tarvis_import_operations(
			operation_id,admin_actor_id,target_region_id,idempotency_key,request_sha256,
			source_format_version,state,client_count,failure_code,completed_at
		) VALUES($1::uuid,$2::uuid,'test-de','tarvis-bad-failure-01',$3,4,'failed',1,'UPPER CASE',now())
	`, "20000000-0000-4000-8000-000000000006", adminID, digest)
	if err == nil {
		t.Fatal("database accepted a non-machine-readable failure code")
	}

	_, err = db.Exec(`
		INSERT INTO tarvis_import_operations(
			operation_id,admin_actor_id,target_region_id,idempotency_key,request_sha256,
			source_format_version,state,client_count,failure_code
		) VALUES($1::uuid,$2::uuid,'test-de','tarvis-failure-state-01',$3,4,'staged',1,'region_unavailable')
	`, "20000000-0000-4000-8000-000000000007", adminID, digest)
	if err == nil {
		t.Fatal("database accepted a failure code on a non-failure state")
	}

	_, err = db.Exec(`
		INSERT INTO tarvis_import_clients(
			operation_id,client_index,source_record_sha256,source_status,state,failure_code
		) VALUES($1::uuid,5,$2,'active','staged','region_unavailable')
	`, operationID, bytesOfLength32(9))
	if err == nil {
		t.Fatal("database accepted a client failure code on a non-failure state")
	}

	_, err = db.Exec(`
		INSERT INTO tarvis_import_operations(
			operation_id,admin_actor_id,target_region_id,idempotency_key,request_sha256,
			source_format_version,state,client_count,completed_at
		) VALUES($1::uuid,$2::uuid,'test-de','tarvis-staged-complete-01',$3,4,'staged',1,now())
	`, "20000000-0000-4000-8000-000000000008", adminID, digest)
	if err == nil {
		t.Fatal("database accepted a completion timestamp on a non-terminal state")
	}

	_, err = db.Exec(`
		INSERT INTO tarvis_import_operations(
			operation_id,admin_actor_id,target_region_id,idempotency_key,request_sha256,
			source_format_version,state,client_count
		) VALUES($1::uuid,$2::uuid,'test-de','tarvis-completed-null-01',$3,4,'completed',1)
	`, "20000000-0000-4000-8000-000000000009", adminID, digest)
	if err == nil {
		t.Fatal("database accepted a terminal state without completion timestamp")
	}
}

func bytesOfLength32(seed byte) []byte {
	value := make([]byte, 32)
	for i := range value {
		value[i] = seed
	}
	return value
}
