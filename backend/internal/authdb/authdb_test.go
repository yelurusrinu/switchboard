package authdb

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type call struct {
	sql  string
	args []any
}

type fakeConn struct {
	execs    []call
	queries  []call
	execErr  error
	allowed  map[string]bool
	queryErr error
	deadline time.Duration
}

func (f *fakeConn) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	f.noteDeadline(ctx)
	f.execs = append(f.execs, call{sql, args})
	return pgconn.CommandTag{}, f.execErr
}

func (f *fakeConn) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	f.noteDeadline(ctx)
	f.queries = append(f.queries, call{sql, args})
	return fakeRow{conn: f, email: args[0].(string)}
}

func (f *fakeConn) noteDeadline(ctx context.Context) {
	if d, ok := ctx.Deadline(); ok {
		f.deadline = time.Until(d)
	} else {
		f.deadline = -1
	}
}

type fakeRow struct {
	conn  *fakeConn
	email string
}

func (r fakeRow) Scan(dest ...any) error {
	if r.conn.queryErr != nil {
		return r.conn.queryErr
	}
	*dest[0].(*bool) = r.conn.allowed[r.email]
	return nil
}

func TestParseEmailList(t *testing.T) {
	got := ParseEmailList(" A@Example.com, ,b@example.com,a@example.com ")
	if strings.Join(got, "|") != "a@example.com|b@example.com" {
		t.Fatalf("got %q", got)
	}
	if ParseEmailList("") != nil {
		t.Fatal("empty input should give no addresses")
	}
}

func TestInitMigratesAndSeedsOnce(t *testing.T) {
	fake := &fakeConn{}
	db := newWithConn(fake, []string{"Boss@Example.com", "boss@example.com"})
	if err := db.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := db.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(fake.execs) != 2 {
		t.Fatalf("execs = %d, want one migration and one seed", len(fake.execs))
	}
	if !strings.Contains(fake.execs[0].sql, "CREATE TABLE IF NOT EXISTS allowed_emails") ||
		!strings.Contains(fake.execs[0].sql, "sign_in_events") {
		t.Fatalf("migration did not create the schema: %q", fake.execs[0].sql)
	}
	if fake.execs[1].args[0] != "boss@example.com" {
		t.Fatalf("seeded %v, want the lowercased address", fake.execs[1].args)
	}
	if fake.deadline <= 0 || fake.deadline > opTimeout {
		t.Fatalf("deadline = %v, want within %v", fake.deadline, opTimeout)
	}
}

func TestInitRetriesAfterFailure(t *testing.T) {
	fake := &fakeConn{execErr: errors.New("connection refused")}
	db := newWithConn(fake, nil)
	if err := db.Init(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	fake.execErr = nil
	if err := db.Init(context.Background()); err != nil {
		t.Fatalf("second Init should retry and succeed: %v", err)
	}
}

func TestIsAllowed(t *testing.T) {
	fake := &fakeConn{allowed: map[string]bool{"person@example.com": true}}
	db := newWithConn(fake, nil)
	ok, err := db.IsAllowed(context.Background(), " Person@Example.com ")
	if err != nil || !ok {
		t.Fatalf("allowed = %v, %v; want true", ok, err)
	}
	ok, err = db.IsAllowed(context.Background(), "stranger@example.com")
	if err != nil || ok {
		t.Fatalf("allowed = %v, %v; want false", ok, err)
	}
	if fake.deadline <= 0 || fake.deadline > opTimeout {
		t.Fatalf("deadline = %v, want within %v", fake.deadline, opTimeout)
	}
}

func TestIsAllowedFailsClosed(t *testing.T) {
	fake := &fakeConn{queryErr: errors.New("timeout")}
	db := newWithConn(fake, nil)
	ok, err := db.IsAllowed(context.Background(), "person@example.com")
	if ok || !errors.Is(err, ErrUnavailable) {
		t.Fatalf("allowed = %v, %v; want false with ErrUnavailable", ok, err)
	}

	down := newWithConn(&fakeConn{execErr: errors.New("down")}, nil)
	if ok, err := down.IsAllowed(context.Background(), "person@example.com"); ok || err == nil {
		t.Fatalf("allowed = %v, %v; an unmigrated database must refuse", ok, err)
	}
}

func TestRecordSignIn(t *testing.T) {
	fake := &fakeConn{}
	db := newWithConn(fake, nil)
	ctx := context.Background()

	if err := db.RecordSignIn(ctx, SignInEvent{GoogleSub: "1", Email: "A@x.com", Name: "A", OK: true, IP: "1.2.3.4"}); err != nil {
		t.Fatal(err)
	}
	last := fake.execs[len(fake.execs)-1]
	if !strings.Contains(last.sql, "INSERT INTO accounts") || !strings.Contains(last.sql, "sign_in_events") {
		t.Fatalf("success should record the event and upsert the account: %q", last.sql)
	}
	if last.args[1] != "a@x.com" {
		t.Fatalf("email arg = %v, want lowercased", last.args[1])
	}

	if err := db.RecordSignIn(ctx, SignInEvent{Email: "b@x.com", Reason: strings.Repeat("r", 900)}); err != nil {
		t.Fatal(err)
	}
	last = fake.execs[len(fake.execs)-1]
	if strings.Contains(last.sql, "accounts") {
		t.Fatalf("a refusal must not touch accounts: %q", last.sql)
	}
	if last.args[2] != false || len(last.args[3].(string)) != 500 {
		t.Fatalf("refusal args = %v", last.args[2:4])
	}

	fake.execErr = errors.New("down")
	if err := db.RecordSignIn(ctx, SignInEvent{GoogleSub: "1", Email: "a@x.com", OK: true}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}

func TestOpenRejectsBadDSNWithoutEchoingIt(t *testing.T) {
	_, err := Open("postgres://user:hunter2@[bad", nil)
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("err = %v", err)
	}
}
