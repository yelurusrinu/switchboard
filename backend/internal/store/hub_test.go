package store

import (
	"context"
	"errors"
	"testing"
)

func TestHubAccessIsOnlyByApproval(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	// A stranger signing in is a request, and gets no token.
	st, err := s.HubSignIn(ctx, "New@Equal.in", "New Person")
	if err != nil || st != HubRequested {
		t.Fatalf("first sign-in: %q %v", st, err)
	}
	if _, _, err := s.HubNewDevice(ctx, "new@equal.in", "Mac", "0.1"); !errors.Is(err, ErrHubNoAccess) {
		t.Fatalf("a request got a token: %v", err)
	}
	// Signing in again does not approve.
	if st, _ := s.HubSignIn(ctx, "new@equal.in", ""); st != HubRequested {
		t.Fatalf("second sign-in: %q", st)
	}
	if err := s.HubDecide(ctx, "new@equal.in", HubApproved, "boss@equal.in"); err != nil {
		t.Fatal(err)
	}
	d, tok, err := s.HubNewDevice(ctx, "new@equal.in", "Asha's Mac", "0.1.240")
	if err != nil || tok == "" {
		t.Fatalf("approved: %v", err)
	}
	if got, err := s.HubDeviceByToken(ctx, tok); err != nil || got.ID != d.ID {
		t.Fatalf("token: %v", err)
	}
	// Revoking the person ends the Mac with it, and the same token no longer works.
	if err := s.HubDecide(ctx, "new@equal.in", HubRevoked, "boss@equal.in"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.HubDeviceByToken(ctx, tok); !errors.Is(err, ErrHubNoAccess) {
		t.Fatalf("revoked person's token still works: %v", err)
	}
	// Re-approving does not bring the old Mac back: it signs in again.
	_ = s.HubDecide(ctx, "new@equal.in", HubApproved, "boss@equal.in")
	if _, err := s.HubDeviceByToken(ctx, tok); !errors.Is(err, ErrHubNoAccess) {
		t.Fatalf("an ended Mac came back with the approval: %v", err)
	}
	// Denied stays denied when they ask again.
	_, _ = s.HubSignIn(ctx, "x@equal.in", "")
	_ = s.HubDecide(ctx, "x@equal.in", HubDenied, "boss@equal.in")
	if st, _ := s.HubSignIn(ctx, "x@equal.in", ""); st != HubDenied {
		t.Fatalf("asking again reopened a denial: %q", st)
	}
}

func TestHubDeviceEndedAloneAndAuditKept(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	_ = s.HubAddMember(ctx, "a@equal.in", "boss")
	d1, t1, _ := s.HubNewDevice(ctx, "a@equal.in", "one", "1")
	_, t2, _ := s.HubNewDevice(ctx, "a@equal.in", "two", "1")
	if err := s.HubRevokeDevice(ctx, d1.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.HubDeviceByToken(ctx, t1); err == nil {
		t.Fatal("ended device still works")
	}
	if _, err := s.HubDeviceByToken(ctx, t2); err != nil {
		t.Fatalf("the other device was ended too: %v", err)
	}
	s.HubAudit(ctx, HubAuditEntry{Email: "A@equal.in", Event: "config.pull", IP: "1.2.3.4", Detail: "abc"})
	s.HubAudit(ctx, HubAuditEntry{Email: "b@equal.in", Event: "login"})
	all, _ := s.HubAuditLog(ctx, "", 10)
	mine, _ := s.HubAuditLog(ctx, "a@equal.in", 10)
	if len(all) != 2 || len(mine) != 1 || mine[0].Email != "a@equal.in" || mine[0].IP != "1.2.3.4" {
		t.Fatalf("audit: %+v / %+v", all, mine)
	}
}
