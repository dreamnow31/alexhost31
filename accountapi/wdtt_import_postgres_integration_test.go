package accountapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"wg-turn-client/wdttimport"
)

func TestPostgresWDTTImportIntegrationAppliesPerRecordOverridesAtomically(t *testing.T) {
	store := openRegistrationIntegrationStore(t)
	ctx := context.Background()
	adminID, err := newUUID()
	if err != nil {
		t.Fatal(err)
	}
	compact := strings.ReplaceAll(adminID, "-", "")
	adminEmail := "wdtt-admin-" + compact + "@example.test"
	defaultPlanID := "wdtt_default_" + compact[:12]
	overridePlanID := "wdtt_override_" + compact[:12]
	sourceNamespace := "https://wdtt.example/import/" + compact
	sourceFingerprint := strings.Repeat("a", 64)
	sourceUsername := "wdtt_source_" + compact[:12]
	targetUsername := "wdtt_target_" + compact[:12]
	t.Cleanup(func() {
		_, _ = store.db.Exec(`DELETE FROM account_audit_events WHERE account_id IN (SELECT account_id FROM wdtt_import_records WHERE source_namespace=$1)`, sourceNamespace)
		_, _ = store.db.Exec(`DELETE FROM wdtt_import_records WHERE source_namespace=$1`, sourceNamespace)
		_, _ = store.db.Exec(`DELETE FROM wdtt_import_batches WHERE source_namespace=$1`, sourceNamespace)
		_, _ = store.db.Exec(`DELETE FROM subscriptions WHERE account_id IN (SELECT id FROM accounts WHERE username_normalized=$1)`, targetUsername)
		_, _ = store.db.Exec(`DELETE FROM account_password_setup_tokens WHERE account_id IN (SELECT id FROM accounts WHERE username_normalized=$1)`, targetUsername)
		_, _ = store.db.Exec(`DELETE FROM accounts WHERE username_normalized=$1`, targetUsername)
		_, _ = store.db.Exec(`DELETE FROM admin_audit_events WHERE actor_admin_id=$1::uuid`, adminID)
		_, _ = store.db.Exec(`DELETE FROM admin_users WHERE id=$1::uuid`, adminID)
		_, _ = store.db.Exec(`DELETE FROM plans WHERE id=$1 OR id=$2`, defaultPlanID, overridePlanID)
	})
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("test-only-admin-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx,
		`INSERT INTO admin_users(id,email,password_hash,role,is_active) VALUES($1::uuid,$2,$3,'super_admin',TRUE)`,
		adminID, adminEmail, string(passwordHash),
	); err != nil {
		t.Fatal(err)
	}
	for _, planID := range []string{defaultPlanID, overridePlanID} {
		if _, err := store.db.ExecContext(ctx,
			`INSERT INTO plans(id,name,monthly_price_kopecks,included_devices,max_devices,extra_device_monthly_kopecks,is_active) VALUES($1,$2,0,5,50,2000,TRUE)`,
			planID, "WDTT integration "+planID,
		); err != nil {
			t.Fatal(err)
		}
	}
	sourceExpiry := time.Now().UTC().Add(30 * 24 * time.Hour).Truncate(time.Second)
	targetExpiry := time.Now().UTC().Add(90 * 24 * time.Hour).Truncate(time.Second)
	source := wdttimport.PreviewUser{
		SourceKey: sourceFingerprint,
		Username: sourceUsername,
		DisplayName: "WDTT test account",
		Active: true,
		ActiveKnown: true,
		ExpiresAt: &sourceExpiry,
		DeviceIDs: []string{"source-device-1", "source-device-2"},
		BoundDevices: 7,
		BillableDevices: 2,
		ExtraDeviceMonthlyKopecks: 4000,
		SourceDeviceLimit: 10,
		TargetDeviceLimit: 10,
		QuotaBytes: 5_000_000_000,
		TrafficUsedBytes: 123_456,
		TrafficUsedKnown: true,
		MaxDownMbps: 50,
		MaxUpMbps: 25,
		RequiresPasswordReset: true,
		Importable: true,
	}
	target := source
	target.Username = targetUsername
	target.TargetDeviceLimit = 12
	target.QuotaBytes = 0
	target.ExpiresAt = &targetExpiry
	actor := AdminIdentity{ID: adminID, Email: adminEmail, Role: "super_admin"}
	idempotencyKey := "wdtt-import-" + compact[:24]

	// The storage boundary must reject inactive source records even if a caller
	// incorrectly sets Importable=true in the supplied preview object.
	inactiveSource := source
	inactiveSource.SourceKey = strings.Repeat("b", 64)
	inactiveSource.Active = false
	inactiveTarget := inactiveSource
	inactiveTarget.Username = targetUsername
	if _, err := store.ImportWDTTAccounts(
		ctx,
		sourceNamespace,
		defaultPlanID,
		idempotencyKey+"-inactive",
		actor,
		"wdtt-inactive-integration-"+compact[:12],
		[]WDTTImportCommitUser{{Source: inactiveSource, Target: inactiveTarget, PlanID: defaultPlanID}},
	); err != ErrWDTTImportSelectionInvalid {
		t.Fatalf("inactive source account must be rejected at storage boundary, got %v", err)
	}
	var inactiveAccountCount int
	if err := store.db.QueryRowContext(ctx,
		`SELECT count(*) FROM accounts WHERE username_normalized=$1`,
		targetUsername,
	).Scan(&inactiveAccountCount); err != nil {
		t.Fatal(err)
	}
	if inactiveAccountCount != 0 {
		t.Fatalf("inactive source account was partially committed: %d destination accounts exist", inactiveAccountCount)
	}

	result, err := store.ImportWDTTAccounts(
		ctx,
		sourceNamespace,
		defaultPlanID,
		idempotencyKey,
		actor,
		"wdtt-integration-"+compact[:12],
		[]WDTTImportCommitUser{{Source: source, Target: target, PlanID: overridePlanID}},
	)
	if err != nil {
		t.Fatalf("import per-record override: %v", err)
	}
	if result.Imported != 1 || len(result.Accounts) != 1 || result.Accounts[0].Username != targetUsername {
		t.Fatalf("unexpected import result: %+v", result)
	}
	if result.Accounts[0].SetupToken == "" || result.Accounts[0].SourceFingerprint != sourceFingerprint {
		t.Fatalf("setup credential or fingerprint missing: %+v", result.Accounts[0])
	}
	var accountID, actualUsername, actualPlanID string
	var deviceLimit int
	var quota sql.NullInt64
	var endsAt time.Time
	var sourceExpiresAt time.Time
	var metadataRaw []byte
	err = store.db.QueryRowContext(ctx, `
		SELECT a.id::text,a.username,s.plan_id,s.device_limit_snapshot,s.traffic_quota_bytes,s.ends_at,r.source_expires_at,r.metadata
		FROM accounts a
		JOIN subscriptions s ON s.account_id=a.id
		JOIN wdtt_import_records r ON r.account_id=a.id
		WHERE r.source_namespace=$1 AND r.source_fingerprint=$2
	`, sourceNamespace, sourceFingerprint).Scan(
		&accountID, &actualUsername, &actualPlanID, &deviceLimit, &quota, &endsAt, &sourceExpiresAt, &metadataRaw,
	)
	if err != nil {
		t.Fatal(err)
	}
	if actualUsername != targetUsername || actualPlanID != overridePlanID || deviceLimit != 12 {
		t.Fatalf("destination overrides not applied: username=%q plan=%q device_limit=%d", actualUsername, actualPlanID, deviceLimit)
	}
	if quota.Valid {
		t.Fatalf("zero quota should map to unlimited SQL NULL, got %d", quota.Int64)
	}
	if !endsAt.Equal(targetExpiry) || !sourceExpiresAt.Equal(sourceExpiry) {
		t.Fatalf("source/effective expiry mismatch: source=%s target=%s", sourceExpiresAt, endsAt)
	}
	var metadata map[string]any
	if err := json.Unmarshal(metadataRaw, &metadata); err != nil {
		t.Fatal(err)
	}
	if metadata["source_username"] != sourceUsername || metadata["effective_username"] != targetUsername ||
		metadata["effective_plan_id"] != overridePlanID || metadata["source_quota_bytes"] != float64(5_000_000_000) ||
		metadata["traffic_used_bytes"] != float64(123_456) {
		t.Fatalf("source/effective audit metadata missing: %+v", metadata)
	}
	if metadata["requires_device_reenrollment"] != true {
		t.Fatalf("device re-enrollment requirement was not preserved: %+v", metadata)
	}
	var tokenHash []byte
	tokenDigest := sha256.Sum256([]byte(result.Accounts[0].SetupToken))
	if err := store.db.QueryRowContext(ctx,
		`SELECT token_hash FROM account_password_setup_tokens WHERE account_id=$1::uuid AND used_at IS NULL`,
		accountID,
	).Scan(&tokenHash); err != nil {
		t.Fatal(err)
	}
	if string(tokenHash) != string(tokenDigest[:]) {
		t.Fatal("setup token was not stored as a SHA-256 digest")
	}
}
