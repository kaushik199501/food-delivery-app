package identity

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

func TestRestaurantTeam(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	const pw = "a long kitchen password"
	owner := func(email string, rids ...uuid.UUID) *auth.Claims {
		if err := svc.SignupPartner(ctx, PartnerSignup{Email: email, FullName: "Mita Das", Password: pw, DateOfBirth: "1990-04-02"}, "1.1.1.1"); err != nil {
			t.Fatal(err)
		}
		var id uuid.UUID
		if err := svc.pool.QueryRow(ctx, `SELECT id FROM identity.users WHERE email = $1`, email).Scan(&id); err != nil {
			t.Fatal(err)
		}
		c := &auth.Claims{}
		c.Subject = id.String()
		for _, r := range rids {
			if err := svc.GrantOwner(ctx, id, r); err != nil {
				t.Fatal(err)
			}
			c.Roles = append(c.Roles, auth.Role{Name: auth.RoleRestaurantOwner, Scope: &r})
		}
		return c
	}
	a, b, elsewhere := uuid.New(), uuid.New(), uuid.New()
	mita, other := owner("mita@example.com", a, b), owner("other@example.com", elsewhere)

	// Only for outlets you own, and never to make another owner.
	_, err := svc.Invite(ctx, mita, NewInvite{Email: "cook@example.com", Role: auth.RoleRestaurantStaff, RestaurantIDs: []uuid.UUID{a, elsewhere}})
	wantCode(t, err, "forbidden")
	_, err = svc.Invite(ctx, mita, NewInvite{Email: "cook@example.com", Role: auth.RoleRestaurantOwner, RestaurantIDs: []uuid.UUID{a}})
	wantCode(t, err, "invalid_request")
	_, err = svc.Invite(ctx, mita, NewInvite{Email: "cook@example.com", Role: auth.RoleRestaurantStaff})
	wantCode(t, err, "invalid_request")

	send := func(c *auth.Claims, email, role string, rids ...uuid.UUID) *SentInvite {
		t.Helper()
		s, err := svc.Invite(ctx, c, NewInvite{Email: email, Role: role, RestaurantIDs: rids})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	old := send(mita, "Cook@Example.com", auth.RoleRestaurantStaff, a)
	inv := send(mita, "cook@example.com", auth.RoleRestaurantStaff, a, b)
	_, err = svc.LookInvite(ctx, old.Token, "2.2.2.2")
	wantCode(t, err, "invite_gone") // replaced by the newer one
	look, err := svc.LookInvite(ctx, inv.Token, "2.2.2.2")
	if err != nil || look.Email != "cook@example.com" || look.HasAccount || look.Inviter != "Mita Das" || len(look.RestaurantIDs) != 2 {
		t.Fatalf("look: %+v %v", look, err)
	}
	wantCode(t, svc.CancelInvite(ctx, other, inv.Invite.ID), "invite_gone")

	form := InviteAccept{Token: inv.Token, FullName: "Raju Shaw", Password: pw, DateOfBirth: "2020-01-01"}
	wantCode(t, svc.AcceptInvite(ctx, form, "2.2.2.2"), "underage")
	form.DateOfBirth = "2000-01-01"
	if err := svc.AcceptInvite(ctx, form, "2.2.2.2"); err != nil {
		t.Fatal(err)
	}
	wantCode(t, svc.AcceptInvite(ctx, form, "2.2.2.2"), "invite_gone") // once only
	if _, err := svc.StaffLogin(ctx, "cook@example.com", pw, AppRestaurant); err != nil {
		t.Fatal(err)
	}

	find := func(c *auth.Claims, email string) *TeamMember {
		t.Helper()
		team, err := svc.Team(ctx, c)
		if err != nil || len(team.Invites) != 0 {
			t.Fatalf("team: %+v %v", team, err)
		}
		for i := range team.Members {
			if team.Members[i].Email == email {
				return &team.Members[i]
			}
		}
		return nil
	}
	cook := find(mita, "cook@example.com")
	if cook == nil || len(cook.Roles) != 2 || cook.Roles[0].Role != auth.RoleRestaurantStaff || find(other, "cook@example.com") != nil {
		t.Fatalf("cook: %+v", cook)
	}

	// An existing login joins another owner's outlet with its password only.
	inv = send(other, "cook@example.com", auth.RoleRestaurantManager, elsewhere)
	wantCode(t, svc.AcceptInvite(ctx, InviteAccept{Token: inv.Token, Password: "wrong"}, "2.2.2.2"), "invite_password")
	if err := svc.AcceptInvite(ctx, InviteAccept{Token: inv.Token, Password: pw}, "2.2.2.2"); err != nil {
		t.Fatal(err)
	}

	// Changing and removing stays inside the owner's own outlets.
	wantCode(t, svc.SetTeamRoles(ctx, mita, cook.ID, []TeamRole{{elsewhere, auth.RoleRestaurantStaff}}), "forbidden")
	wantCode(t, svc.SetTeamRoles(ctx, mita, cook.ID, []TeamRole{{a, auth.RoleRestaurantOwner}}), "invalid_request")
	if err := svc.SetTeamRoles(ctx, mita, cook.ID, []TeamRole{{b, auth.RoleRestaurantManager}}); err != nil {
		t.Fatal(err)
	}
	if m := find(mita, "cook@example.com"); len(m.Roles) != 1 || m.Roles[0] != (TeamRole{b, auth.RoleRestaurantManager}) {
		t.Fatalf("changed: %+v", m)
	}
	if err := svc.SetTeamRoles(ctx, mita, cook.ID, nil); err != nil {
		t.Fatal(err)
	}
	if find(mita, "cook@example.com") != nil || find(other, "cook@example.com") == nil {
		t.Fatal("removed from the wrong outlets")
	}
	wantCode(t, svc.SetTeamRoles(ctx, mita, cook.ID, nil), "not_found")
	me, _ := mita.UserID()
	wantCode(t, svc.SetTeamRoles(ctx, mita, me, nil), "owner_role")

	// An invite dies with its sender's ownership, and can be taken back.
	inv = send(mita, "late@example.com", auth.RoleRestaurantStaff, a)
	if err := svc.CancelInvite(ctx, mita, inv.Invite.ID); err != nil {
		t.Fatal(err)
	}
	_, err = svc.LookInvite(ctx, inv.Token, "3.3.3.3")
	wantCode(t, err, "invite_gone")
	inv = send(mita, "late@example.com", auth.RoleRestaurantStaff, a)
	if _, err := svc.pool.Exec(ctx, `DELETE FROM identity.user_roles WHERE user_id = $1 AND scope_id = $2`, me, a); err != nil {
		t.Fatal(err)
	}
	form.Token = inv.Token
	wantCode(t, svc.AcceptInvite(ctx, form, "3.3.3.3"), "invite_gone")
}
