package api

import (
	"net"
	"os"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Local trust: when a password is guarding nothing.
 *
 * The desktop app starts this server itself, on a random loopback port, for one
 * person on one machine. A password there protects nothing an attacker with that
 * user account could not already take: they could read the database, the token
 * store, and jcode's own credentials directly. What it does cost is a sign-in
 * screen in front of a local tool, which is the first thing a new user meets.
 *
 * So the desktop app can ask for local trust and skip the login. Any server
 * reachable from another machine keeps its password, because there the account
 * boundary is the only thing between a session and the network.
 *
 * The rule this file exists to enforce: local trust may only ever be granted on
 * a loopback bind. It is a request, never a command. A misread flag, a copied
 * launch script or a config file carried from a laptop to a shared box must not
 * be able to expose an unauthenticated Manager, so the decision is taken from
 * the address actually bound rather than from the caller's intent.
 */

/**
 * LoopbackOnly reports whether a listen address can only be reached from this
 * machine.
 *
 * Conservative by construction: anything it cannot prove is loopback is treated
 * as remote. An unparseable address, a hostname it will not resolve, and the
 * wildcard bind all answer false, because each of them can be reachable from
 * the network and being wrong in that direction is the one failure that matters.
 */
func LoopbackOnly(addr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		// Possibly a bare host with no port. Try it whole rather than refusing
		// outright, since ":7777" and "localhost" are both things people write.
		host = strings.TrimSpace(addr)
	}
	host = strings.Trim(host, "[]")

	if host == "" {
		// ":7777" and "" mean every interface. This is the case most likely to
		// be mistaken for local, and the most dangerous to get wrong.
		return false
	}

	// "localhost" is the spelling people actually use. Resolved rather than
	// trusted by name: a hosts file can point it anywhere, and if every address
	// it resolves to is loopback then the name is telling the truth here.
	if strings.EqualFold(host, "localhost") {
		ips, err := net.LookupIP(host)
		if err != nil || len(ips) == 0 {
			return false
		}
		for _, ip := range ips {
			if !ip.IsLoopback() {
				return false
			}
		}
		return true
	}

	ip := net.ParseIP(host)
	if ip == nil {
		// Some other hostname. It may well be loopback, but proving that means
		// trusting name resolution for a security decision, and the desktop app
		// binds a literal 127.0.0.1 anyway.
		return false
	}
	// Covers 127.0.0.0/8 and ::1. Explicitly not IsPrivate: a 192.168 address
	// is reachable by everyone else on the network.
	return ip.IsLoopback()
}

/**
 * The identity used when the machine is the credential.
 *
 * Handlers read the caller from the request context to answer "who am I" and to
 * gate the few actions a viewer may not take, so local trust has to supply
 * someone rather than nothing. This is that someone: not a database row, and
 * never written to one, because creating an account would leave a real user
 * behind that outlives the mode and could be signed into from the network.
 *
 * Named from the operating system, so the profile menu says the name of the
 * person actually sitting there instead of a placeholder. Falling back to
 * "Local" rather than to an empty string keeps the UI from rendering a blank
 * where a name belongs.
 *
 * The role is administrator because there is exactly one person here and it is
 * their machine. A lesser role would only hide their own features from them.
 */
func localUser() *store.User {
	name := os.Getenv("USER")
	if name == "" {
		name = os.Getenv("USERNAME")
	}
	if name == "" {
		name = "Local"
	}
	return &store.User{
		// A fixed, obviously-synthetic id. Anything that stores it alongside
		// real ids should read as local rather than as a plausible account.
		ID:   "local-trust",
		Name: name,
		/**
		 * Super administrator, not administrator.
		 *
		 * There is one person here and they own the machine: the database, the
		 * provider credentials and every session file are already readable by
		 * whoever can launch this. Giving them anything less would hide their
		 * own sessions from them, because private-by-default means an ordinary
		 * admin sees only what they created — and the desktop app records no
		 * creator, since there is no account to record.
		 *
		 * This was `RoleAdmin` and the desktop app listed nothing at all once
		 * sessions became private.
		 */
		Role:      store.RoleSuperAdmin,
		CreatedAt: time.Time{},
	}
}
