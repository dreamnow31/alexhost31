package accountapi

import (
	"strings"
	"testing"
)

func TestPostgresAdminTrafficBillingIntegrationPolicyVersionAndAudit(t *testing.T) {
	store:=openRegistrationIntegrationStore(t)
	adminID,err:=newUUID()
	if err!=nil{t.Fatal(err)}
	email:="traffic-policy-"+strings.ReplaceAll(adminID,"-","")+"@example.test"
	if _,err:=store.db.Exec(`INSERT INTO admin_users(id,email,password_hash,role,is_active)
		VALUES($1::uuid,$2,$3,'billing_admin',TRUE)`,adminID,email,strings.Repeat("x",32));err!=nil{t.Fatal(err)}
	t.Cleanup(func(){_,_ = store.db.Exec("DELETE FROM admin_users WHERE id=$1::uuid",adminID)})
	actor:=AdminIdentity{ID:adminID,Email:email,Role:"billing_admin"}

	initial,err:=store.AdminTrafficPaygPolicy()
	if err!=nil{t.Fatal(err)}
	if initial.Enabled||initial.PriceKopecksPerGB!=0{
		t.Fatalf("new traffic payg policy should be disabled with zero price: %+v",initial)
	}
	t.Cleanup(func(){
		current,e:=store.AdminTrafficPaygPolicy()
		if e!=nil{t.Errorf("reload policy for cleanup: %v",e);return}
		if e=store.UpdateAdminTrafficPaygPolicy(current.Version,initial.TrafficPaygPolicy,actor,"traffic-policy-test-restore");e!=nil{
			t.Errorf("restore traffic payg policy: %v",e)
		}
	})

	next:=TrafficPaygPolicy{Enabled:true,PriceKopecksPerGB:725}
	if err:=store.UpdateAdminTrafficPaygPolicy(initial.Version,next,actor,"traffic-policy-test-update");err!=nil{t.Fatal(err)}
	got,err:=store.AdminTrafficPaygPolicy()
	if err!=nil{t.Fatal(err)}
	if !got.Enabled||got.PriceKopecksPerGB!=725||got.Version!=initial.Version+1{
		t.Fatalf("updated policy=%+v",got)
	}
	if err:=store.UpdateAdminTrafficPaygPolicy(initial.Version,next,actor,"traffic-policy-test-stale");err!=ErrTrafficPaygPolicyVersionConflict{
		t.Fatalf("stale update error=%v, want version conflict",err)
	}
	var auditCount int
	if err:=store.db.QueryRow(`SELECT count(*) FROM admin_audit_events
		WHERE actor_admin_id=$1::uuid AND action='traffic_payg_policy.updated'`,adminID).Scan(&auditCount);err!=nil{t.Fatal(err)}
	if auditCount!=1{t.Fatalf("traffic policy audit events=%d, want 1 before cleanup",auditCount)}
}
