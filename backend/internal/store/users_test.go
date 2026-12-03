package store

import (
	"context"
	"testing"
)

// A token is stored only as a hash, so a lost one cannot be recovered. Before
// rotation existed, the only remedy was deleting the database, which throws
// away every group, display name, and tag with it.
func TestRotateTokenReplacesAccessWithoutLosingTheAccount(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	user, original, err := s.CreateUser(ctx, "Bhargava", RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}

	rotated, err := s.RotateToken(ctx, "Bhargava")
	if err != nil {
		t.Fatal(err)
	}
	if rotated == original {
		t.Fatal("rotation must issue a different token")
	}

	// The new one works and identifies the same account, so groups and names
	// survive.
	found, err := s.UserByToken(ctx, rotated)
	if err != nil {
		t.Fatalf("new token rejected: %v", err)
	}
	if found.ID != user.ID {
		t.Fatalf("new token points at %s, want %s", found.ID, user.ID)
	}

	// The old one does not. That is the point: rotating is a revocation.
	if _, err := s.UserByToken(ctx, original); err == nil {
		t.Fatal("the previous token must stop working")
	}
}

func TestRotateTokenRejectsAnUnknownAccount(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	if _, err := s.RotateToken(ctx, "nobody"); err == nil {
		t.Fatal("expected an error for an account that does not exist")
	}
	if _, err := s.RotateToken(ctx, "   "); err == nil {
		t.Fatal("expected an error for a blank name")
	}
}
