package store

import (
	"context"
	"testing"
)

/**
 * Turning a verified Google identity into an account.
 *
 * The property that matters most here is that the *subject* is the identity,
 * not the address. An email can be reassigned after someone leaves, and an
 * account matched on address alone would hand the newcomer the previous
 * holder's sessions, groups and history.
 */

func TestUpsertSSOUserCreatesAnAccount(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	user, token, err := s.UpsertSSOUser(ctx, "google_1", "Person@Equal.in", "A Person", RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	// Normalised on the way in, so two spellings cannot become two accounts.
	if user.Email != "person@equal.in" {
		t.Errorf("email = %q, want it lower-cased", user.Email)
	}
	if user.Role != RoleAdmin {
		t.Errorf("role = %q", user.Role)
	}
	if token == "" {
		t.Fatal("signing in must return a usable token")
	}
	found, err := s.UserByToken(ctx, token)
	if err != nil || found.ID != user.ID {
		t.Fatalf("the returned token must authenticate: %v", err)
	}
}

/**
 * Signing in twice is the same person, not two accounts.
 *
 * And the second sign-in issues a fresh token while the account, its id and
 * its role stay put.
 */
func TestUpsertSSOUserIsIdempotent(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	first, firstToken, err := s.UpsertSSOUser(ctx, "google_1", "person@equal.in", "A Person", RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	second, secondToken, err := s.UpsertSSOUser(ctx, "google_1", "person@equal.in", "A Person", RoleOperator)
	if err != nil {
		t.Fatal(err)
	}

	if first.ID != second.ID {
		t.Fatalf("signing in twice created two accounts: %s and %s", first.ID, second.ID)
	}
	// The role on the account wins. Otherwise an administrator would be
	// silently demoted to the default role every time they signed in.
	if second.Role != RoleAdmin {
		t.Errorf("role = %q, want the existing %q to be kept", second.Role, RoleAdmin)
	}
	if firstToken == secondToken {
		t.Error("each sign-in should issue a fresh token")
	}
	// And the old one stops working, so a token left in a browser somewhere is
	// not a second live session.
	if _, err := s.UserByToken(ctx, firstToken); err == nil {
		t.Error("the previous token should stop working once a new one is issued")
	}

	count, err := s.UserCount(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("user count = %d, want 1", count)
	}
}

/**
 * A changed display name follows the provider.
 *
 * The pool is the source of truth for who someone is now. A name that stuck at
 * whatever it was on first sign-in would drift and then be wrong.
 */
func TestUpsertSSOUserRefreshesTheProfile(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	if _, _, err := s.UpsertSSOUser(ctx, "google_1", "person@equal.in", "Old Name", RoleAdmin); err != nil {
		t.Fatal(err)
	}
	updated, _, err := s.UpsertSSOUser(ctx, "google_1", "new.address@equal.in", "New Name", RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "New Name" {
		t.Errorf("name = %q, want it refreshed from the provider", updated.Name)
	}
	if updated.Email != "new.address@equal.in" {
		t.Errorf("email = %q, want it refreshed from the provider", updated.Email)
	}
}

/**
 * A different person at a recycled address is a different account.
 *
 * This is the case the subject exists for. Someone leaves, their address is
 * reassigned to a new hire, and that new hire signs in: they must not inherit
 * the sessions, groups or role of the person who left.
 */
func TestUpsertSSOUserSeparatesSubjectsAtTheSameAddress(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	// An administrator exists first, so the leaver is not the last one and can
	// actually be removed. DeleteUser refuses to remove the final admin, which
	// is a guard worth respecting rather than working around.
	if _, _, err := s.UpsertSSOUser(ctx, "google_owner", "owner@equal.in", "The Owner", RoleAdmin); err != nil {
		t.Fatal(err)
	}
	leaver, _, err := s.UpsertSSOUser(ctx, "google_leaver", "shared@equal.in", "The Leaver", RoleOperator)
	if err != nil {
		t.Fatal(err)
	}
	// The address is freed before the newcomer arrives, which is what actually
	// happens: the account is removed or the address is changed.
	if err := s.DeleteUser(ctx, leaver.ID); err != nil {
		t.Fatal(err)
	}

	joiner, _, err := s.UpsertSSOUser(ctx, "google_joiner", "shared@equal.in", "The Joiner", RoleOperator)
	if err != nil {
		t.Fatal(err)
	}
	if joiner.ID == leaver.ID {
		t.Fatal("a different identity at the same address must not reuse the account")
	}
	if joiner.Role != RoleOperator {
		t.Errorf("role = %q, want the newcomer's own %q", joiner.Role, RoleOperator)
	}
}

/**
 * An account seeded before SSO is claimed rather than duplicated.
 *
 * An administrator can create an account with an address so that someone
 * arrives with the right role already set. When that person signs in, they
 * should land in it instead of getting a second, empty one.
 */
func TestUpsertSSOUserClaimsAnExistingAddress(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	seeded, _, err := s.CreateUser(ctx, "Seeded", RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetUserEmail(ctx, seeded.ID, "person@equal.in"); err != nil {
		t.Fatal(err)
	}

	signedIn, _, err := s.UpsertSSOUser(ctx, "google_1", "person@equal.in", "A Person", RoleOperator)
	if err != nil {
		t.Fatal(err)
	}
	if signedIn.ID != seeded.ID {
		t.Fatal("signing in should claim the seeded account, not create a second one")
	}
	// The seeded role is the whole point of seeding it.
	if signedIn.Role != RoleAdmin {
		t.Errorf("role = %q, want the seeded %q", signedIn.Role, RoleAdmin)
	}

	count, err := s.UserCount(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("user count = %d, want the one seeded account", count)
	}
}

func TestUpsertSSOUserRejectsIncompleteIdentities(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	cases := []struct {
		name    string
		subject string
		email   string
		role    string
	}{
		{"no subject", "", "person@equal.in", RoleAdmin},
		{"no email", "google_1", "", RoleAdmin},
		{"blank email", "google_1", "   ", RoleAdmin},
		{"unknown role", "google_1", "person@equal.in", "wizard"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := s.UpsertSSOUser(ctx, tc.subject, tc.email, "A Person", tc.role); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

/**
 * A missing display name falls back to the local part.
 *
 * Cosmetic, but an account labelled with an empty string looks broken in every
 * list it appears in.
 */
func TestUpsertSSOUserFallsBackToTheLocalPart(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	user, _, err := s.UpsertSSOUser(ctx, "google_1", "person@equal.in", "", RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	if user.Name != "person" {
		t.Errorf("name = %q, want the local part", user.Name)
	}
}
