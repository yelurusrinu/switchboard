package authdb

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestPostgresIntegration(t *testing.T) {
	dsn := os.Getenv("SWITCHBOARD_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SWITCHBOARD_TEST_DATABASE_URL not set")
	}
	email := fmt.Sprintf("it-%d@example.com", time.Now().UnixNano())
	db, err := Open(dsn, []string{email})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := db.Init(ctx); err != nil {
		t.Fatal(err)
	}
	if ok, err := db.IsAllowed(ctx, email); err != nil || !ok {
		t.Fatalf("seeded address not allowed: %v %v", ok, err)
	}
	if ok, err := db.IsAllowed(ctx, "nobody-"+email); err != nil || ok {
		t.Fatalf("unknown address allowed: %v %v", ok, err)
	}
	sub := "it-" + email
	for range 2 {
		if err := db.RecordSignIn(ctx, SignInEvent{GoogleSub: sub, Email: email, Name: "IT", OK: true, IP: "127.0.0.1"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.RecordSignIn(ctx, SignInEvent{Email: email, Reason: "test refusal"}); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.pool.QueryRow(ctx, `SELECT sign_ins FROM accounts WHERE google_sub = $1`, sub).Scan(&count); err != nil || count != 2 {
		t.Fatalf("sign_ins = %d, %v; want 2", count, err)
	}
}
