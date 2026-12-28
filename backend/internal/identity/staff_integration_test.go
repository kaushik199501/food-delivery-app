package identity

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

func TestStaffRolesAndAudit(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()

	boss, err := svc.CreateStaff(ctx, NewStaff{Email: "Boss@Example.in", FullName: "Mitali Bose", Roles: []string{auth.RoleAdmin}})
	if err != nil || boss.TemporaryPassword == "" || boss.Email != "boss@example.in" {
		t.Fatalf("boss: %+v %v", boss, err)
	}
	_, err = svc.CreateStaff(ctx, NewStaff{Email: "x@example.in", FullName: "X Y", Roles: []string{"chef"}})
	wantCode(t, err, "invalid_request")
	_, err = svc.CreateStaff(ctx, NewStaff{Email: "x@example.in", FullName: "X Y"})
	wantCode(t, err, "invalid_request")
	agent, err := svc.CreateStaff(ctx, NewStaff{Email: "agent@example.in", FullName: "Rupa Dey", Roles: []string{auth.RoleStaffSupport, auth.RoleStaffSupport}})
	if err != nil || len(agent.Roles) != 1 {
		t.Fatalf("agent: %+v %v", agent, err)
	}
	_, err = svc.CreateStaff(ctx, NewStaff{Email: "agent@example.in", FullName: "Rupa Again", Roles: []string{auth.RoleStaffOps}})
	wantCode(t, err, "email_taken")

	// A support agent can sign in to the admin panel, not the restaurant one.
	if _, err := svc.StaffLogin(ctx, "agent@example.in", agent.TemporaryPassword, AppAdmin); err != nil {
		t.Fatalf("agent login: %v", err)
	}
	_, err = svc.StaffLogin(ctx, "agent@example.in", agent.TemporaryPassword, AppRestaurant)
	if err == nil {
		t.Fatal("agent got into the restaurant app")
	}

	// Roles change; nobody edits their own; the last admin stays.
	if err := svc.SetStaffRoles(ctx, boss.ID, agent.ID, []string{auth.RoleStaffOps, auth.RoleStaffFinance}); err != nil {
		t.Fatal(err)
	}
	wantCode(t, svc.SetStaffRoles(ctx, boss.ID, boss.ID, []string{auth.RoleStaffOps}), "own_account")
	wantCode(t, svc.SetStaffRoles(ctx, agent.ID, boss.ID, []string{auth.RoleStaffOps}), "last_admin")
	wantCode(t, svc.SetStaffRoles(ctx, boss.ID, uuid.New(), []string{auth.RoleStaffOps}), "not_found")
	staff, err := svc.ListStaff(ctx)
	if err != nil || len(staff) != 2 {
		t.Fatalf("staff: %+v %v", staff, err)
	}
	for _, m := range staff {
		if m.ID == agent.ID && (len(m.Roles) != 2 || m.Roles[0] != auth.RoleStaffFinance) {
			t.Fatalf("agent roles %+v", m.Roles)
		}
	}
	// No roles: no admin panel.
	if err := svc.SetStaffRoles(ctx, boss.ID, agent.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StaffLogin(ctx, "agent@example.in", agent.TemporaryPassword, AppAdmin); err == nil {
		t.Fatal("removed agent still signs in")
	}

	// The audit log, written by any service, read here newest first.
	if _, err := svc.pool.Exec(ctx, `SET session_replication_role = replica; DELETE FROM audit.events; SET session_replication_role = DEFAULT`); err != nil {
		t.Fatal(err)
	}
	for i, path := range []string{"/v1/admin/orders/a/cancel", "/v1/admin/zones/z/incident"} {
		if _, err := svc.pool.Exec(ctx, `INSERT INTO audit.events (at, actor_id, roles, service, method, path, status, body) VALUES ($1, $2, $3, 'orders', 'POST', $4, 200, $5::jsonb)`,
			time.Now().Add(time.Duration(i)*time.Second), boss.ID, []string{"admin"}, path, `{"reason":"customer asked"}`); err != nil {
			t.Fatal(err)
		}
	}
	events, err := svc.AuditLog(ctx, nil, 0, 50)
	if err != nil || len(events) != 2 || events[0].Path != "/v1/admin/zones/z/incident" || events[0].ActorName != "Mitali Bose" {
		t.Fatalf("audit: %+v %v", events, err)
	}
	var body map[string]string
	if json.Unmarshal(events[0].Body, &body) != nil || body["reason"] != "customer asked" {
		t.Fatalf("body %s", events[0].Body)
	}
	older, _ := svc.AuditLog(ctx, nil, events[0].ID, 50)
	mine, _ := svc.AuditLog(ctx, &agent.ID, 0, 50)
	if len(older) != 1 || len(mine) != 0 {
		t.Fatalf("paging %d, filter %d", len(older), len(mine))
	}
	// Append-only.
	if _, err := svc.pool.Exec(ctx, `UPDATE audit.events SET status = 500`); err == nil {
		t.Fatal("audit log was changed")
	}
}
