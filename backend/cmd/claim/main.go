// Command claim assigns existing sessions to an account.
//
// Sessions created before ownership was recorded have no `created_by`, and
// there is no way to work out who made them: the runtimes do not record it,
// and until recently neither did the Manager. Once sessions are private by
// default those rows belong to nobody, which means nobody can open them — not
// even the person who actually did the work.
//
// So they are assigned, deliberately and visibly, rather than left to a
// migration that guesses. The default target is the first administrator,
// because on a single-operator install that is whose work it is.
//
//	go run ./cmd/claim                          # show what would change
//	go run ./cmd/claim -to bhargava@equal.in    # assign unowned sessions
//	go run ./cmd/claim -to bhargava@equal.in -all  # reassign owned ones too
//
// Deliberately a command rather than a migration. A migration runs on every
// install, including ones where the answer is different, and it runs silently.
// This has to be chosen.
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"github.com/bhargava/equal-work-manager/backend/internal/brand"
	"os"
	"path/filepath"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func main() {
	var (
		to     = flag.String("to", "", "email or name of the account to assign sessions to")
		all    = flag.Bool("all", false, "also reassign sessions that already have an owner")
		dbPath = flag.String("db", defaultDBPath(), "Manager database path")
		apply  = flag.Bool("apply", false, "make the change; without it this only reports")
	)
	flag.Parse()

	db, err := store.Open(*dbPath)
	if err != nil {
		fail(err)
	}
	defer db.Close()
	ctx := context.Background()

	unowned, owned, err := counts(ctx, db)
	if err != nil {
		fail(err)
	}

	fmt.Printf("%s\n", *dbPath)
	fmt.Printf("  sessions with no owner: %d\n", unowned)
	fmt.Printf("  sessions with an owner: %d\n", owned)

	if *to == "" {
		fmt.Println("\nPass -to EMAIL to assign them. Nothing has been changed.")
		return
	}

	user, err := findUser(ctx, db, *to)
	if err != nil {
		fail(err)
	}
	fmt.Printf("\n  target: %s (%s, %s)\n", user.Name, user.Email, user.Role)

	target := unowned
	if *all {
		target = unowned + owned
	}
	if target == 0 {
		fmt.Println("  nothing to do")
		return
	}

	if !*apply {
		fmt.Printf("\nWould assign %d session(s) to %s.\n", target, user.Email)
		fmt.Println("Re-run with -apply to make the change.")
		return
	}

	changed, err := db.ClaimSessions(ctx, user.ID, *all)
	if err != nil {
		fail(err)
	}
	fmt.Printf("\nAssigned %d session(s) to %s.\n", changed, user.Email)
}

// counts reports how many sessions have an owner and how many do not.
func counts(ctx context.Context, db *store.Store) (unowned, owned int, err error) {
	if unowned, err = db.UnownedSessionCount(ctx); err != nil {
		return 0, 0, err
	}
	if owned, err = db.OwnedSessionCount(ctx); err != nil {
		return 0, 0, err
	}
	return unowned, owned, nil
}

// findUser resolves an account by email or by name.
//
// Email first, because that is what a person will type and what is unique.
// Name is accepted for accounts created before addresses existed.
func findUser(ctx context.Context, db *store.Store, who string) (*store.User, error) {
	users, err := db.Users(ctx)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(who))
	for _, u := range users {
		if strings.ToLower(u.Email) == needle {
			return &u, nil
		}
	}
	for _, u := range users {
		if strings.ToLower(u.Name) == needle {
			return &u, nil
		}
	}
	names := make([]string, 0, len(users))
	for _, u := range users {
		names = append(names, fmt.Sprintf("%s (%s)", u.Name, u.Email))
	}
	return nil, fmt.Errorf("no account matches %q. Accounts: %s", who, strings.Join(names, ", "))
}

func defaultDBPath() string {
	if explicit := os.Getenv("JCM_DB"); explicit != "" {
		return explicit
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "manager.db"
	}
	return filepath.Join(brand.DataDir(dir), "manager.db")
}

func fail(err error) {
	if errors.Is(err, sql.ErrNoRows) {
		err = errors.New("no such row")
	}
	fmt.Fprintf(os.Stderr, "claim: %v\n", err)
	os.Exit(1)
}
