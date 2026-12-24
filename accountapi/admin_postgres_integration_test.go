package accountapi

import (
	"crypto/sha256"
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

func TestPostgresAdminAccountTariffAndAddonIntegration(t *testing.T) {
	dsn:=strings.TrimSpace(os.Getenv("ALEXHOST31_TEST_POSTGRES_DSN"))
	if dsn==""{t.Skip("set ALEXHOST31_TEST_POSTGRES_DSN to run PostgreSQL integration tests")}
	adminDB,err:=sql.Open("pgx",dsn);if err!=nil{t.Fatal(err)};defer adminDB.Close()
	if err=adminDB.Ping();err!=nil{t.Fatal(err)}
	schema:=fmt.Sprintf("alexhost31_admin_%d",time.Now().UnixNano())
	if _,err=adminDB.Exec("CREATE SCHEMA "+schema);err!=nil{t.Fatal(err)}
	defer func(){_,_=adminDB.Exec("DROP SCHEMA "+schema+" CASCADE")}()
	cfg,err:=pgx.ParseConfig(dsn);if err!=nil{t.Fatal(err)}
	cfg.RuntimeParams["search_path"]=schema+",public"
	db:=stdlib.OpenDB(*cfg);defer db.Close()
	for _,migration:=range []string{"001_account_core.sql","002_regions_and_account_moves.sql","003_recurring_billing.sql","004_multiple_tariff_subscriptions.sql","005_account_region_entitlements.sql","006_admin_roles_addons.sql","007_fractional_speed_limits.sql","008_region_agent_speed_policy_outbox.sql"}{
		raw,e:=os.ReadFile(filepath.Join("..","migrations","postgres",migration));if e!=nil{t.Fatal(e)}
		var executable []string
		for _,line:=range strings.Split(string(raw),"\n"){if !strings.HasPrefix(strings.TrimSpace(line),"--"){executable=append(executable,line)}}
		for _,statement:=range strings.Split(strings.Join(executable,"\n"),";"){
			statement=strings.TrimSpace(statement);if statement==""{continue}
			if _,e=db.Exec(statement);e!=nil{t.Fatalf("apply %s: %v",migration,e)}
		}
	}
	adminID,clientID:=mustUUID(t),mustUUID(t)
	if _,err=db.Exec("INSERT INTO accounts(id,username,username_normalized,password_hash,role) VALUES($1::uuid,'root.admin','root.admin','unused','admin'),($2::uuid,'client.one','client.one','unused','client')",adminID,clientID);err!=nil{t.Fatal(err)}
	adminToken:="integration-admin-token"
	adminHash:=sha256.Sum256([]byte(adminToken))
	if _,err=db.Exec("INSERT INTO account_sessions(token_hash,account_id,expires_at) VALUES($1,$2::uuid,now()+interval '1 hour')",adminHash[:],adminID);err!=nil{t.Fatal(err)}
	if _,err=db.Exec("INSERT INTO account_ledger(id,account_id,entry_type,amount_kopecks,reference_type,reference_id,description) VALUES($1::uuid,$2::uuid,'top_up',10000,'admin_test_topup','seed','test balance')",mustUUID(t),clientID);err!=nil{t.Fatal(err)}

	store:=&PostgresStore{db:db}
	if allowed,e:=store.IsAdminSession(adminToken);e!=nil||!allowed{t.Fatalf("admin session allowed=%v err=%v",allowed,e)}
	if allowed,e:=store.IsAdminSession("not-an-admin-token");e!=nil||allowed{t.Fatalf("client/invalid session allowed=%v err=%v",allowed,e)}
	if e:=store.DeactivateAdminAccount(adminToken,adminID);e!=ErrLastAdministrator{t.Fatalf("deactivate last admin error=%v, want ErrLastAdministrator",e)}

	created,err:=store.CreateAdminAccount(adminToken,"client.two","correct-horse-battery-42")
	if err!=nil{t.Fatalf("create account: %v",err)}
	if created.Role!="client"||!created.Active{t.Fatalf("created account role/state: %+v",created)}
	updated,err:=store.UpdateAdminAccount(adminToken,created.ID,AdminAccountUpdate{
		Username:adminPtrString("client.two.renamed"),TrafficQuotaBytes:adminPtrInt64(2_000_000_000),
		MaxClientMbps:adminPtrFloat64(0.1),MaxActiveDevices:adminPtrInt(12),
	})
	if err!=nil{t.Fatalf("update account: %v",err)}
	if updated.Username!="client.two.renamed"||updated.MaxActiveDevices!=12||updated.MaxClientMbps==nil||*updated.MaxClientMbps!=0.1{
		t.Fatalf("updated account snapshot: %+v",updated)
	}
	if err=store.ResetAdminAccountPassword(adminToken,created.ID,"new-long-password-123",true);err!=nil{t.Fatalf("reset account password: %v",err)}
	if err=store.DeactivateAdminAccount(adminToken,created.ID);err!=nil{t.Fatalf("deactivate account: %v",err)}

	plan,err:=store.CreateAdminPlan(adminToken,AdminPlan{ID:"pro-admin",Name:"Pro Admin",MonthlyPriceKopecks:25000,TrafficQuotaBytes:adminPtrInt64(50_000_000_000),MaxClientMbps:adminPtrFloat64(100.5),IsActive:true})
	if err!=nil{t.Fatalf("create tariff: %v",err)}
	if plan.IncludedDevices!=5||plan.MaxDevices!=50||plan.ExtraDeviceMonthlyKopecks!=2000{t.Fatalf("commercial device defaults changed: %+v",plan)}
	sub,err:=store.AssignAdminSubscription(adminToken,clientID,AdminSubscriptionRequest{PlanID:plan.ID,DurationDays:30,AutoRenew:true})
	if err!=nil{t.Fatalf("assign tariff: %v",err)}
	clientToken := "client-summary-token"
	clientHash := sha256.Sum256([]byte(clientToken))
	if _, err = db.Exec("INSERT INTO account_sessions(token_hash,account_id,expires_at) VALUES($1,$2::uuid,now()+interval '1 hour')", clientHash[:], clientID); err != nil { t.Fatal(err) }
	summary, err := store.SummaryForToken(clientToken)
	if err != nil { t.Fatalf("load account summary with tariff speed: %v", err) }
	if summary.MaxClientMbps == nil || *summary.MaxClientMbps != 100.5 { t.Fatalf("effective plan speed = %v, want 100.5 Mbps", summary.MaxClientMbps) }
	if _, err = store.UpdateAdminAccount(adminToken, clientID, AdminAccountUpdate{MaxClientMbps: adminPtrFloat64(0.1)}); err != nil { t.Fatalf("set account speed override: %v", err) }
	summary, err = store.SummaryForToken(clientToken)
	if err != nil { t.Fatalf("reload account summary with speed override: %v", err) }
	if summary.MaxClientMbps == nil || *summary.MaxClientMbps != 0.1 { t.Fatalf("effective account speed = %v, want 0.1 Mbps", summary.MaxClientMbps) }
	if sub.PlanID!=plan.ID||sub.Status!="active"||!sub.AutoRenew{t.Fatalf("assigned subscription: %+v",sub)}
	end:=time.Now().UTC().Add(45*24*time.Hour)
	changed,err:=store.UpdateAdminSubscription(adminToken,sub.ID,AdminSubscriptionUpdate{Status:"active",EndsAt:&end,TrafficQuotaBytes:adminPtrInt64(75_000_000_000),AutoRenew:false})
	if err!=nil{t.Fatalf("edit assigned tariff: %v",err)}
	if changed.AutoRenew||changed.EndsAt==nil||changed.PriceKopecks!=25000{t.Fatalf("updated subscription: %+v",changed)}
	plans,err:=store.ListAdminPlans(adminToken);if err!=nil||len(plans)!=1{t.Fatalf("list tariffs: count=%d err=%v",len(plans),err)}

	addon,err:=store.CreateAdminAddon(adminToken,AdminAddon{ID:"static-ip",Name:"Static IP",Description:"Dedicated address",PriceKopecks:500,BillingPeriodDays:30,Config:[]byte(`{"region":"de"}`),IsActive:true})
	if err!=nil{t.Fatalf("create add-on: %v",err)}
	assigned,err:=store.AssignAdminAddon(adminToken,clientID,addon.ID,"addon-idempotency-0001",true)
	if err!=nil{t.Fatalf("assign paid add-on: %v",err)}
	replayed,err:=store.AssignAdminAddon(adminToken,clientID,addon.ID,"addon-idempotency-0001",true)
	if err!=nil||replayed.ID!=assigned.ID{t.Fatalf("idempotent add-on replay: %+v err=%v",replayed,err)}
	if _,err=store.AssignAdminAddon(adminToken,clientID,addon.ID,"addon-idempotency-0002",false);err==nil{t.Fatal("second active instance of same add-on was accepted")}
	accountAddons,err:=store.ListAccountAddons(adminToken,clientID)
	if err!=nil||len(accountAddons)!=1{t.Fatalf("list assigned add-ons: count=%d err=%v",len(accountAddons),err)}
	if err=store.RevokeAdminAddon(adminToken,clientID,assigned.ID);err!=nil{t.Fatalf("revoke assigned add-on: %v",err)}
	if err=store.DeactivateAdminAddon(adminToken,addon.ID);err!=nil{t.Fatalf("archive add-on: %v",err)}
	if err=store.DeactivateAdminPlan(adminToken,plan.ID);err!=nil{t.Fatalf("archive tariff: %v",err)}

	var auditCount int
	if err=db.QueryRow("SELECT COUNT(*) FROM account_audit_events WHERE actor_type='admin' AND actor_id=$1",adminID).Scan(&auditCount);err!=nil{t.Fatal(err)}
	if auditCount<8{t.Fatalf("admin audit event count=%d, want at least 8",auditCount)}
}

func adminPtrString(value string) *string { return &value }
func adminPtrInt64(value int64) *int64 { return &value }
func adminPtrInt(value int) *int { return &value }
func adminPtrFloat64(value float64) *float64 { return &value }
