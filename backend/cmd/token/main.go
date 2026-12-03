// Command token mints an access token for the Manager.
//
// Tokens are stored as a SHA-256 hash and shown exactly once, at creation. That
// is the right design: a database read should not hand someone an account. It
// does mean a lost token cannot be recovered, only replaced, and until now the
// only way to replace one was to delete the database and lose every group,
// name, and tag along with it.
//
// Creating a user through the API needs an existing token, which is circular
// when the token is what you have lost. This talks to the database directly,
// which is safe because it requires filesystem access to the Manager's own
// state.
//
//	go run ./cmd/token                 # list accounts
//	go run ./cmd/token -rotate NAME    # new token for an existing account
//	go run ./cmd/token -create NAME    # new account, admin by default
package main

import (
	"context"
	"flag"
	"fmt"
	"github.com/bhargava/equal-work-manager/backend/internal/brand"
	"os"
	"path/filepath"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func defaultDBPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(brand.DataDir(dir), "manager.db")
}

func main() {
	var (
		dbPath = flag.String("db", defaultDBPath(), "Manager metadata database path")
		rotate = flag.String("rotate", "", "issue a new token for this account, invalidating the old one")
		create = flag.String("create", "", "create an account with this name")
		role   = flag.String("role", store.RoleAdmin, "role for -create: admin, operator, or viewer")
		remove = flag.String("delete", "", "remove this account and invalidate its token")
	)
	flag.Parse()

	db, err := store.Open(*dbPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open database:", err)
		os.Exit(1)
	}
	defer db.Close()

	ctx := context.Background()

	switch {
	case *create != "":
		user, token, err := db.CreateUser(ctx, *create, *role)
		if err != nil {
			fmt.Fprintln(os.Stderr, "create:", err)
			os.Exit(1)
		}
		fmt.Printf("created %s (%s)\n\n%s\n\n", user.Name, user.Role, token)
		fmt.Println("Paste that into the Manager's sign-in box. It is not stored and cannot be shown again.")

	/**
	 * Remove an account.
	 *
	 * Creating a throwaway account to check something is a reasonable thing to
	 * do, and until this existed there was no way to take one away again: the
	 * token stays valid for as long as the row does, and the API route needs
	 * an existing administrator's token to call. That left a live credential
	 * on a deployed machine with no means of revoking it.
	 *
	 * The last-administrator guard lives in the store, so it applies here too.
	 */
	case *remove != "":
		user, err := findByName(ctx, db, *remove)
		if err != nil {
			fmt.Fprintln(os.Stderr, "delete:", err)
			os.Exit(1)
		}
		if err := db.DeleteUser(ctx, user.ID); err != nil {
			fmt.Fprintln(os.Stderr, "delete:", err)
			os.Exit(1)
		}
		fmt.Printf("deleted %s (%s). Its token no longer works.\n", user.Name, user.Role)

	case *rotate != "":
		token, err := db.RotateToken(ctx, *rotate)
		if err != nil {
			fmt.Fprintln(os.Stderr, "rotate:", err)
			os.Exit(1)
		}
		fmt.Printf("new token for %s\n\n%s\n\n", *rotate, token)
		fmt.Println("The previous token no longer works. Any other browser signed in as this account will be signed out.")

	default:
		users, err := db.Users(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, "list:", err)
			os.Exit(1)
		}
		if len(users) == 0 {
			fmt.Println("No accounts yet. Open the Manager in a browser to create the first one,")
			fmt.Println("or run: go run ./cmd/token -create YOUR_NAME")
			return
		}
		fmt.Printf("%-28s %-10s %s\n", "NAME", "ROLE", "CREATED")
		for _, u := range users {
			fmt.Printf("%-28s %-10s %s\n", u.Name, u.Role, u.CreatedAt.Local().Format("2006-01-02 15:04"))
		}
		fmt.Println("\nTokens are hashed and cannot be read back.")
		fmt.Println("To sign in again: go run ./cmd/token -rotate NAME")
	}
}

/**
 * findByName resolves an account by name or email.
 *
 * By name first, because that is what the listing above prints and so what a
 * person will copy. Email is accepted because an account created through
 * sign-in is known by its address.
 */
func findByName(ctx context.Context, db *store.Store, who string) (*store.User, error) {
	users, err := db.Users(ctx)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(who))
	for _, u := range users {
		if strings.ToLower(u.Name) == needle || strings.ToLower(u.Email) == needle {
			return &u, nil
		}
	}
	return nil, fmt.Errorf("no account named %q", who)
}
