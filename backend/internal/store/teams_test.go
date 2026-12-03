package store

import (
	"context"
	"errors"
	"testing"
)

/**
 * Teams, and the role resolution that decides what people can do.
 *
 * The CRUD here is ordinary. What is not ordinary, and what these tests are
 * mostly about, is `EffectiveRole`: it answers "what may this person do in
 * this team", and getting it wrong either locks people out of their own work
 * or hands an operator write access to a project they were meant to read.
 */

func TestSlugify(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"Platform", "platform", true},
		{"Platform Team", "platform-team", true},
		{"  Data   Science  ", "data-science", true},
		{"IDG-Backend", "idg-backend", true},
		{"Team 42", "team-42", true},
		// Collapsed, not repeated: "a---b" as a directory name is legal but
		// nobody types it twice the same way.
		{"a  ///  b", "a-b", true},

		/**
		 * These must fail rather than produce something.
		 *
		 * In phase 2 a slug names a directory and a unix group. A name of "..."
		 * that quietly became "" would be joined onto a workspace root, and the
		 * result is a path that means the root itself.
		 */
		{"...", "", false},
		{"///", "", false},
		{"", "", false},
		{"   ", "", false},
		// One character: too short to be a useful identifier, and the pattern
		// requires a start and an end character.
		{"x", "", false},
	}

	for _, tc := range cases {
		got, err := Slugify(tc.in)
		if tc.ok {
			if err != nil {
				t.Errorf("Slugify(%q) failed: %v", tc.in, err)
				continue
			}
			if got != tc.want {
				t.Errorf("Slugify(%q) = %q, want %q", tc.in, got, tc.want)
			}
			continue
		}
		if err == nil {
			t.Errorf("Slugify(%q) = %q, expected it to be refused", tc.in, got)
		}
	}
}

func TestCreateTeam(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	team, err := s.CreateTeam(ctx, "Platform Team", "owns the runtime")
	if err != nil {
		t.Fatal(err)
	}
	if team.Slug != "platform-team" {
		t.Errorf("slug = %q", team.Slug)
	}

	// Two teams cannot share a slug: it names a directory and a unix group
	// later, so this is a real constraint rather than tidiness.
	if _, err := s.CreateTeam(ctx, "platform team", ""); !errors.Is(err, ErrTeamExists) {
		t.Errorf("a duplicate slug should be refused, got %v", err)
	}

	teams, err := s.Teams(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(teams) != 1 || teams[0].MemberCount != 0 {
		t.Fatalf("teams = %+v", teams)
	}
}

/**
 * The point of the whole design: one person, two teams, two roles.
 *
 * A role column on the account cannot express this, which is why the role
 * lives on the membership.
 */
func TestEffectiveRoleIsPerTeam(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	user, _, err := s.UpsertSSOUser(ctx, "google_1", "dev@equal.in", "A Dev", RoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	platform, err := s.CreateTeam(ctx, "Platform", "")
	if err != nil {
		t.Fatal(err)
	}
	payments, err := s.CreateTeam(ctx, "Payments", "")
	if err != nil {
		t.Fatal(err)
	}

	if err := s.AddTeamMember(ctx, platform.ID, user.ID, RoleDeveloper); err != nil {
		t.Fatal(err)
	}
	if err := s.AddTeamMember(ctx, payments.ID, user.ID, RoleOperator); err != nil {
		t.Fatal(err)
	}

	role, err := s.EffectiveRole(ctx, user.ID, platform.ID)
	if err != nil || role != RoleDeveloper {
		t.Fatalf("on Platform: role = %q (%v), want developer", role, err)
	}
	role, err = s.EffectiveRole(ctx, user.ID, payments.ID)
	if err != nil || role != RoleOperator {
		t.Fatalf("on Payments: role = %q (%v), want operator", role, err)
	}

	// And the permission that separates them: sending a message is how files
	// get written, so an operator must not have it while a developer must.
	can, err := s.CanInTeam(ctx, user.ID, platform.ID, PermSendMessage)
	if err != nil || !can {
		t.Errorf("a developer should send messages on their own team (%v)", err)
	}
	can, err = s.CanInTeam(ctx, user.ID, payments.ID, PermSendMessage)
	if err != nil {
		t.Fatal(err)
	}
	if can {
		t.Error("an operator must not send messages, even being a developer elsewhere")
	}
}

/**
 * An admin is an admin everywhere.
 *
 * Instance administration is not something a team membership can take away.
 * The alternative is an administrator who cannot repair a team they are not a
 * member of, which is how an install becomes unadministrable.
 */
func TestAdminOutranksTeamMembership(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	admin, _, err := s.UpsertSSOUser(ctx, "google_admin", "admin@equal.in", "An Admin", RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	team, err := s.CreateTeam(ctx, "Payments", "")
	if err != nil {
		t.Fatal(err)
	}
	// Deliberately demoted on this team.
	if err := s.AddTeamMember(ctx, team.ID, admin.ID, RoleOperator); err != nil {
		t.Fatal(err)
	}

	role, err := s.EffectiveRole(ctx, admin.ID, team.ID)
	if err != nil || role != RoleAdmin {
		t.Fatalf("role = %q (%v), want admin regardless of the membership", role, err)
	}
	can, err := s.CanInTeam(ctx, admin.ID, team.ID, PermManageUsers)
	if err != nil || !can {
		t.Error("an admin keeps instance permissions inside a team")
	}
}

/**
 * Someone with no membership falls back to their account role.
 *
 * Not to nothing: a developer with no teams still has their own sessions, and
 * resolving to an unknown role would leave them unable to use the product at
 * all.
 */
func TestEffectiveRoleFallsBackToTheAccount(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	user, _, err := s.UpsertSSOUser(ctx, "google_2", "outsider@equal.in", "Outsider", RoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	team, err := s.CreateTeam(ctx, "Platform", "")
	if err != nil {
		t.Fatal(err)
	}

	role, err := s.EffectiveRole(ctx, user.ID, team.ID)
	if err != nil || role != RoleDeveloper {
		t.Fatalf("role = %q (%v), want the account role", role, err)
	}
	// And with no team named at all.
	role, err = s.EffectiveRole(ctx, user.ID, "")
	if err != nil || role != RoleDeveloper {
		t.Fatalf("role with no team = %q (%v)", role, err)
	}
}

func TestTeamMembership(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	user, _, err := s.UpsertSSOUser(ctx, "google_3", "person@equal.in", "A Person", RoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	team, err := s.CreateTeam(ctx, "Platform", "")
	if err != nil {
		t.Fatal(err)
	}

	if err := s.AddTeamMember(ctx, team.ID, user.ID, RoleDeveloper); err != nil {
		t.Fatal(err)
	}
	// Upsert, not a second row: changing a role is one call, so it cannot fail
	// halfway and leave someone in neither state.
	if err := s.AddTeamMember(ctx, team.ID, user.ID, RoleOperator); err != nil {
		t.Fatal(err)
	}

	members, err := s.TeamMembers(ctx, team.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 1 {
		t.Fatalf("members = %d, want 1 after a role change", len(members))
	}
	if members[0].Role != RoleOperator {
		t.Errorf("role = %q, want the updated one", members[0].Role)
	}
	// The listing carries the person's name and address, so the UI does not
	// have to fetch every account to draw a member list.
	if members[0].Email != "person@equal.in" || members[0].Name != "A Person" {
		t.Errorf("member = %+v, want the profile joined in", members[0])
	}

	memberships, err := s.TeamsForUser(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(memberships) != 1 || memberships[0].Role != RoleOperator {
		t.Fatalf("memberships = %+v", memberships)
	}

	if err := s.RemoveTeamMember(ctx, team.ID, user.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveTeamMember(ctx, team.ID, user.ID); !errors.Is(err, ErrNotAMember) {
		t.Errorf("removing twice should say so, got %v", err)
	}
}

func TestAddTeamMemberRejectsNonsense(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	user, _, err := s.UpsertSSOUser(ctx, "google_4", "person@equal.in", "A Person", RoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	team, err := s.CreateTeam(ctx, "Platform", "")
	if err != nil {
		t.Fatal(err)
	}

	if err := s.AddTeamMember(ctx, team.ID, user.ID, "wizard"); err == nil {
		t.Error("an unknown role must be refused, not stored")
	}
	// Named errors rather than a foreign-key violation mentioning a column.
	if err := s.AddTeamMember(ctx, "team_nope", user.ID, RoleDeveloper); !errors.Is(err, ErrTeamNotFound) {
		t.Errorf("unknown team = %v, want ErrTeamNotFound", err)
	}
	if err := s.AddTeamMember(ctx, team.ID, "usr_nope", RoleDeveloper); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("unknown user = %v, want ErrUserNotFound", err)
	}
}

/**
 * Deleting a team takes its memberships with it.
 *
 * Left behind, they would be rows pointing at nothing that a later "which
 * teams am I in" query would happily return.
 */
func TestDeleteTeamCascades(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	user, _, err := s.UpsertSSOUser(ctx, "google_5", "person@equal.in", "A Person", RoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	team, err := s.CreateTeam(ctx, "Platform", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddTeamMember(ctx, team.ID, user.ID, RoleDeveloper); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteTeam(ctx, team.ID); err != nil {
		t.Fatal(err)
	}
	memberships, err := s.TeamsForUser(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(memberships) != 0 {
		t.Fatalf("memberships survived the team: %+v", memberships)
	}
	if err := s.DeleteTeam(ctx, team.ID); !errors.Is(err, ErrTeamNotFound) {
		t.Errorf("deleting twice = %v, want ErrTeamNotFound", err)
	}
}

/**
 * Session ownership is recorded, and never silently reassigned.
 *
 * The second part matters: metadata is written on many paths, and an update
 * that overwrote `created_by` would hand a session to whoever renamed it last.
 */
func TestSessionOwnership(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	alice, _, err := s.UpsertSSOUser(ctx, "google_a", "alice@equal.in", "Alice", RoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	bob, _, err := s.UpsertSSOUser(ctx, "google_b", "bob@equal.in", "Bob", RoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.SetSessionOwner(ctx, "local", "session_1", alice.ID, ""); err != nil {
		t.Fatal(err)
	}
	// Bob touches the same session. He must not become its owner.
	if err := s.SetSessionOwner(ctx, "local", "session_1", bob.ID, ""); err != nil {
		t.Fatal(err)
	}

	owners, err := s.SessionOwners(ctx, "local")
	if err != nil {
		t.Fatal(err)
	}
	if owners["session_1"] != alice.ID {
		t.Fatalf("owner = %q, want it to stay with the creator", owners["session_1"])
	}

	/**
	 * A session nobody claimed is absent, not present with an empty owner.
	 *
	 * "Nobody recorded this" and "owned by nobody" are different facts, and a
	 * caller deciding what to show has to tell them apart.
	 */
	if _, found := owners["session_unknown"]; found {
		t.Error("an unowned session should not appear in the owner map")
	}
}
