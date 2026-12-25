package accountapi

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestPostgresTrafficBillingIntegrationSettingsAuditAndVersioning(t *testing.T) {
	store := openRegistrationIntegrationStore(t)
	adminID, err := newUUID()
	if err != nil {
		t.Fatal(err)
	}
	email := "billing-" + strings.ReplaceAll(adminID, "-", "") + "@example.test"
	if _, err := store.db.Exec(`INSERT INTO admin_users(id,email,password_hash,role,is_active)
		VALUES($1::uuid,$2,$3,'billing_admin',TRUE)`, adminID, email, strings.Repeat("p", 32)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = store.db.ExecContext(context.Background(),
			"UPDATE traffic_billing_settings SET enabled=FALSE, price_per_gb_kopecks=0, version=version+1, updated_at=now() WHERE id=1")
		_, _ = store.db.ExecContext(context.Background(), "DELETE FROM admin_users WHERE id=$1::uuid", adminID)
	})

	initial, err := store.GetAdminTrafficBillingSettings()
	if err != nil {
		t.Fatal(err)
	}
	if initial.Enabled || initial.PricePerGBKopecks != 0 || initial.Version != 1 {
		t.Fatalf("unexpected default traffic billing settings: %+v", initial)
	}

	actor := AdminIdentity{ID: adminID, Email: email, Role: "billing_admin"}
	if err := store.UpdateAdminTrafficBillingSettings(1, true, 7500, actor, "traffic-settings-test"); err != nil {
		t.Fatal(err)
	}
	updated, err := store.GetAdminTrafficBillingSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !updated.Enabled || updated.PricePerGBKopecks != 7500 || updated.Version != 2 {
		t.Fatalf("unexpected updated traffic billing settings: %+v", updated)
	}

	var auditCount int
	if err := store.db.QueryRow(`SELECT count(*) FROM admin_audit_events
		WHERE actor_admin_id=$1::uuid AND action='traffic_billing_settings.updated'
		  AND resource_type='billing' AND resource_id='traffic'`, adminID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("traffic billing audit rows=%d, want 1", auditCount)
	}

	if err := store.UpdateAdminTrafficBillingSettings(1, false, 0, actor, "stale-traffic-settings-test"); !errors.Is(err, ErrAdminTrafficBillingVersionConflict) {
		t.Fatalf("stale settings update error=%v, want version conflict", err)
	}
	if err := store.UpdateAdminTrafficBillingSettings(2, true, maxTrafficBillingPricePerGBKopecks+1, actor, "invalid-traffic-settings-test"); err == nil {
		t.Fatal("price above the supported maximum was accepted")
	}

	if err := store.UpdateAdminTrafficBillingSettings(2, false, 7500, actor, "disable-traffic-settings-test"); err != nil {
		t.Fatal(err)
	}
	final, err := store.GetAdminTrafficBillingSettings()
	if err != nil {
		t.Fatal(err)
	}
	if final.Enabled || final.PricePerGBKopecks != 7500 || final.Version != 3 {
		t.Fatalf("unexpected disabled traffic billing settings: %+v", final)
	}
	if final.UpdatedAt.IsZero() {
		t.Fatal(fmt.Sprintf("updated_at was not set: %+v", final))
	}
}
