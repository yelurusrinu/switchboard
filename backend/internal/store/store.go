// Package store owns Manager-only metadata in SQLite.
//
// It never stores jcode conversation state, transcripts, or credentials: jcode
// owns those, and duplicating them would create a second source of truth that
// could contradict the harness.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Store is the Manager metadata database.
type Store struct {
	db *sql.DB

	// OnPetMemoryChange, when set, is called after a person's pet memory changes (added, edited, pinned, forgotten),
	// so a readable copy can be kept up to date. It must not block for long and must not call back into the store's
	// writers.
	OnPetMemoryChange func(owner string)
}

// Open opens or creates the database and applies migrations.
func Open(path string) (*Store, error) {
	// Foreign keys are off by default in SQLite and must be requested.
	// _txlock=immediate takes the write lock when a transaction begins rather
	// than on its first write. Without it, a transaction that reads before it
	// writes (the group depth and cycle checks do exactly that) can deadlock
	// against another connection in the pool, and busy_timeout cannot break a
	// real deadlock: it surfaces as SQLITE_BUSY no matter how long it waits.
	dsn := fmt.Sprintf(
		"file:%s?_txlock=immediate&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)",
		path,
	)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	// SQLite tolerates concurrent readers but one writer; a small pool with a
	// busy timeout is more predictable than many contending connections.
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)

	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close releases the database.
func (s *Store) Close() error { return s.db.Close() }

type migration struct {
	version int
	name    string
	stmts   []string
}

var migrations = []migration{
	{
		version: 1,
		name:    "initial",
		stmts: []string{
			`CREATE TABLE IF NOT EXISTS servers (
				id TEXT PRIMARY KEY,
				display_name TEXT NOT NULL DEFAULT '',
				type TEXT NOT NULL DEFAULT 'local',
				endpoint TEXT NOT NULL DEFAULT '',
				created_at TEXT NOT NULL,
				updated_at TEXT NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS projects (
				id TEXT PRIMARY KEY,
				server_id TEXT NOT NULL DEFAULT 'local',
				name TEXT NOT NULL,
				path TEXT NOT NULL,
				repository TEXT NOT NULL DEFAULT '',
				favorite INTEGER NOT NULL DEFAULT 0,
				created_at TEXT NOT NULL,
				updated_at TEXT NOT NULL,
				last_opened_at TEXT
			)`,
			// A project is identified by (server, path), not path alone, so the
			// same directory can exist on more than one server later.
			`CREATE UNIQUE INDEX IF NOT EXISTS projects_server_path ON projects(server_id, path)`,
			`CREATE TABLE IF NOT EXISTS session_metadata (
				session_id TEXT NOT NULL,
				server_id TEXT NOT NULL DEFAULT 'local',
				display_name TEXT NOT NULL DEFAULT '',
				favorite INTEGER NOT NULL DEFAULT 0,
				hidden INTEGER NOT NULL DEFAULT 0,
				notes TEXT NOT NULL DEFAULT '',
				project_id TEXT,
				created_at TEXT NOT NULL,
				updated_at TEXT NOT NULL,
				last_viewed_at TEXT,
				PRIMARY KEY (server_id, session_id)
			)`,
			`CREATE TABLE IF NOT EXISTS session_tags (
				session_id TEXT NOT NULL,
				server_id TEXT NOT NULL DEFAULT 'local',
				tag TEXT NOT NULL,
				PRIMARY KEY (server_id, session_id, tag)
			)`,
			`CREATE INDEX IF NOT EXISTS session_tags_tag ON session_tags(tag)`,
			`CREATE TABLE IF NOT EXISTS preferences (
				key TEXT PRIMARY KEY,
				value TEXT NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS notification_preferences (
				key TEXT PRIMARY KEY,
				enabled INTEGER NOT NULL DEFAULT 1
			)`,
			`CREATE TABLE IF NOT EXISTS users (
				id TEXT PRIMARY KEY,
				name TEXT NOT NULL UNIQUE,
				token_hash TEXT NOT NULL UNIQUE,
				role TEXT NOT NULL DEFAULT 'admin',
				created_at TEXT NOT NULL,
				last_seen_at TEXT
			)`,
		},
	},
	{
		version: 2,
		name:    "session_groups",
		stmts: []string{
			// A user-arranged hierarchy for organizing sessions.
			//
			// parent_id references the same table, so groups nest to any depth.
			// ON DELETE CASCADE means removing a group removes its subtree, which
			// is what a user expects from deleting a folder. It never touches a
			// jcode session: only the grouping disappears.
			`CREATE TABLE IF NOT EXISTS session_groups (
				id TEXT PRIMARY KEY,
				server_id TEXT NOT NULL DEFAULT 'local',
				parent_id TEXT REFERENCES session_groups(id) ON DELETE CASCADE,
				name TEXT NOT NULL,
				color TEXT NOT NULL DEFAULT '',
				position INTEGER NOT NULL DEFAULT 0,
				collapsed INTEGER NOT NULL DEFAULT 0,
				created_at TEXT NOT NULL,
				updated_at TEXT NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS session_groups_parent ON session_groups(server_id, parent_id)`,

			// A session belongs to at most one group, so this is a column on the
			// membership table rather than a join table. Dropping the group sets
			// the session loose rather than deleting its metadata.
			`CREATE TABLE IF NOT EXISTS session_group_members (
				session_id TEXT NOT NULL,
				server_id TEXT NOT NULL DEFAULT 'local',
				group_id TEXT NOT NULL REFERENCES session_groups(id) ON DELETE CASCADE,
				position INTEGER NOT NULL DEFAULT 0,
				assigned_at TEXT NOT NULL,
				PRIMARY KEY (server_id, session_id)
			)`,
			`CREATE INDEX IF NOT EXISTS session_group_members_group ON session_group_members(group_id, position)`,
		},
	},
	{
		version: 3,
		name:    "email and password sign-in",
		stmts: []string{
			// Nullable, because accounts created before this migration have
			// neither. They keep working with the token they already hold until
			// someone sets a password, which is the only way to avoid locking a
			// user out of their own database on upgrade.
			`ALTER TABLE users ADD COLUMN email TEXT`,
			`ALTER TABLE users ADD COLUMN password_hash TEXT`,

			// Unique where present. A partial index is what allows several
			// legacy rows to hold NULL while still refusing two accounts on one
			// address: in SQL, NULL is not equal to NULL, but being explicit
			// here says the intent rather than relying on that.
			`CREATE UNIQUE INDEX IF NOT EXISTS users_email ON users(email) WHERE email IS NOT NULL`,

			// Failed sign-in attempts, for rate limiting. Keyed by email rather
			// than by user, so attempts against an address that does not exist
			// are counted too; otherwise guessing addresses would be free.
			`CREATE TABLE IF NOT EXISTS login_attempts (
				email TEXT PRIMARY KEY,
				failures INTEGER NOT NULL DEFAULT 0,
				last_failure_at TEXT NOT NULL
			)`,
		},
	},
	{
		version: 4,
		name:    "claude_code_sessions",
		stmts: []string{
			// Claude Code sessions this app created. The conversation itself is
			// the CLI's own JSONL on disk; this records only which sessions are
			// ours, so a restart can re-adopt them without sweeping up the
			// hundreds of unrelated sessions the user ran from a terminal.
			`CREATE TABLE IF NOT EXISTS claude_sessions (
				session_id TEXT PRIMARY KEY,
				working_dir TEXT NOT NULL,
				created_at TEXT NOT NULL
			)`,
		},
	},
	{
		/**
		 * 7, not 5.
		 *
		 * Versions 5 and 6 are already applied in databases in the field, by
		 * work that has not reached this branch. A migration numbered below the
		 * highest a database has seen never runs, so this would have created a
		 * table that silently did not exist and failed at the first query
		 * against it. Found by opening a copy of a real database and reading
		 * its schema_migrations rather than by counting entries here.
		 */
		version: 7,
		name:    "codex_sessions",
		stmts: []string{
			/**
			 * Codex sessions this app created.
			 *
			 * A separate table rather than a runtime column on the one above,
			 * because the two runtimes do not record the same thing: Codex
			 * assigns its own thread id and Claude Code accepts ours, so one
			 * table would carry a column that is meaningless for half its rows.
			 *
			 * thread_id is empty until a turn has run, which is a fact worth
			 * storing: it says the next message starts a fresh conversation
			 * rather than resuming one the CLI never made.
			 */
			`CREATE TABLE IF NOT EXISTS codex_sessions (
				session_id TEXT PRIMARY KEY,
				working_dir TEXT NOT NULL,
				thread_id TEXT NOT NULL DEFAULT '',
				created_at TEXT NOT NULL
			)`,
		},
	},
	{
		version: 8,
		name:    "google sign-in only",
		stmts: []string{
			/**
			 * Which federated identity an account belongs to.
			 *
			 * The subject, not the email. An address can be reassigned to a new
			 * person after someone leaves, and matching on it alone would hand
			 * the newcomer the old account's sessions. `sub` is stable for the
			 * life of the identity and is what the provider actually promises.
			 *
			 * Nullable because the local desktop account has no provider: it is
			 * trusted for being on the machine. Unique where present, so one
			 * Google identity cannot end up owning two accounts.
			 */
			`ALTER TABLE users ADD COLUMN sso_subject TEXT`,
			`CREATE UNIQUE INDEX IF NOT EXISTS users_sso_subject ON users(sso_subject) WHERE sso_subject IS NOT NULL`,

			/**
			 * Passwords are gone, and so are the stored hashes.
			 *
			 * Sign-in is Google only now. Leaving the column would leave
			 * credentials in the database that nothing checks and nobody can
			 * rotate, which is a liability with no remaining purpose. SQLite
			 * cannot drop a column in older versions, so the values are cleared
			 * rather than the column removed; the code no longer reads it.
			 */
			`UPDATE users SET password_hash = NULL`,
			`DROP TABLE IF EXISTS login_attempts`,
		},
	},
	{
		version: 9,
		name:    "teams and session ownership",
		stmts: []string{
			/**
			 * Existing operators keep the access they were given.
			 *
			 * `operator` used to mean read-write and now means read-only. Every
			 * account carrying that string was granted write access on purpose,
			 * so redefining the word in place would demote real people without
			 * anyone deciding to. They become developers, which is what they
			 * actually had; the new meaning applies from here on.
			 *
			 * First, because everything below assumes roles mean what the code
			 * now says they mean.
			 */
			`UPDATE users SET role = 'developer' WHERE role = 'operator'`,

			/**
			 * A team is a set of people, not a set of sessions.
			 *
			 * Deliberately not `session_groups`, which already exists and is a
			 * folder in the sidebar for arranging sessions. The two would share
			 * a word and nothing else, and every later query would have to say
			 * which kind of group it meant.
			 *
			 * `workspace_path` is where the team's projects live on disk. Null
			 * until phase 2 provisions it: recording the intent now means the
			 * column does not have to be added later to a table with rows.
			 */
			`CREATE TABLE IF NOT EXISTS teams (
				id TEXT PRIMARY KEY,
				name TEXT NOT NULL,
				slug TEXT NOT NULL,
				description TEXT NOT NULL DEFAULT '',
				workspace_path TEXT,
				created_at TEXT NOT NULL,
				updated_at TEXT NOT NULL
			)`,
			// The slug names a directory and a unix group in phase 2, so it has
			// to be unique for a reason stronger than tidiness.
			`CREATE UNIQUE INDEX IF NOT EXISTS teams_slug ON teams(slug)`,

			/**
			 * Membership, with the role on the membership rather than the user.
			 *
			 * This is the whole point of per-team roles: the same person can be
			 * a developer on one team and an operator on another. A role column
			 * on `users` cannot express that, so the one there becomes a floor
			 * rather than the answer. See EffectiveRole.
			 */
			`CREATE TABLE IF NOT EXISTS team_members (
				team_id TEXT NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
				user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
				role TEXT NOT NULL,
				added_at TEXT NOT NULL,
				PRIMARY KEY (team_id, user_id)
			)`,
			`CREATE INDEX IF NOT EXISTS team_members_user ON team_members(user_id)`,

			/**
			 * Which projects a team works on.
			 *
			 * `access` is the team's grant on that project, which is not the
			 * same as the member's role: a team may hold a project read-only
			 * while containing developers. The narrower of the two wins.
			 */
			`CREATE TABLE IF NOT EXISTS team_projects (
				team_id TEXT NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
				project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
				access TEXT NOT NULL DEFAULT 'write',
				added_at TEXT NOT NULL,
				PRIMARY KEY (team_id, project_id)
			)`,
			`CREATE INDEX IF NOT EXISTS team_projects_project ON team_projects(project_id)`,

			/**
			 * Who created a session, and for which team.
			 *
			 * Added to `session_metadata` rather than a new table because a
			 * session already has exactly one row there, and a join for one
			 * column would be a second lookup on the busiest query in the app.
			 *
			 * Null means "created before ownership existed", which is a real
			 * state and not a defect: those sessions belong to the bridge that
			 * made them and are shown to admins. Backfilling them to whoever
			 * runs the migration would be inventing a fact.
			 */
			`ALTER TABLE session_metadata ADD COLUMN created_by TEXT`,
			`ALTER TABLE session_metadata ADD COLUMN team_id TEXT`,
			`CREATE INDEX IF NOT EXISTS session_metadata_created_by ON session_metadata(created_by)`,

			// A personal workspace, for the same reason as the team one: the
			// column is cheap now and awkward later.
			`ALTER TABLE users ADD COLUMN workspace_path TEXT`,
		},
	},
	{
		version: 10,
		name:    "super admin",
		stmts: []string{
			/**
			 * The first administrator becomes the super administrator.
			 *
			 * Two privileges are moving out of `admin`: seeing everyone's
			 * sessions, and managing the machine's runtimes and provider keys.
			 * Applied here rather than left to a person, because without it
			 * the deploy that introduces private sessions locks the existing
			 * administrator out of their own work, and the account that could
			 * fix that is the one being removed.
			 *
			 * By creation order, because on an install that grew from one
			 * person that is whose instance it is. Exactly one row: a later
			 * administrator was granted administration, not ownership, and
			 * promoting all of them would make the separation meaningless on
			 * every existing install.
			 */
			`UPDATE users SET role = 'super_admin' WHERE id = (
				SELECT id FROM users WHERE role = 'admin' ORDER BY created_at, id LIMIT 1
			)`,

			/**
			 * Sharing a session with a person or a team.
			 *
			 * Created now, with the boundary, rather than alongside the UI
			 * that will populate it. The visibility check has to consider
			 * shares from the first version or it would be written twice, and
			 * the second version is where the hole gets left.
			 *
			 * No access level yet: a share is "can see this session". Read
			 * versus write on a shared session is a phase 2 question, and a
			 * column defaulting to something nobody chose would be a guess
			 * baked into the schema.
			 */
			`CREATE TABLE IF NOT EXISTS session_shares (
				server_id TEXT NOT NULL DEFAULT 'local',
				session_id TEXT NOT NULL,
				subject_kind TEXT NOT NULL,
				subject_id TEXT NOT NULL,
				shared_by TEXT,
				shared_at TEXT NOT NULL,
				PRIMARY KEY (server_id, session_id, subject_kind, subject_id)
			)`,
			// The lookup that matters is "what can this person see", which
			// runs on every list request.
			`CREATE INDEX IF NOT EXISTS session_shares_subject ON session_shares(subject_kind, subject_id)`,
		},
	},
	{
		version: 11,
		name:    "pending tasks",
		stmts: []string{
			/**
			 * The pending-task list (ROADMAP X1).
			 *
			 * One row per task, whatever produced it: the agent's todo list,
			 * a pending page, or a person. `source_key` identifies the item in
			 * its source so a re-read updates the row instead of adding a
			 * duplicate; it is empty for tasks added by hand.
			 *
			 * `state` is the source's view (open, waiting, blocked, done).
			 * `user_state` is a person's decision (done, closed) and wins over
			 * the source: the agent rewrites its list every turn, and a task
			 * someone closed must not reopen because the next turn still lists
			 * it. `agent_notified` records that the agent has been told.
			 */
			`CREATE TABLE IF NOT EXISTS tasks (
				id TEXT PRIMARY KEY,
				server_id TEXT NOT NULL DEFAULT 'local',
				session_id TEXT NOT NULL,
				project TEXT NOT NULL DEFAULT '',
				source TEXT NOT NULL,
				source_key TEXT NOT NULL DEFAULT '',
				title TEXT NOT NULL,
				detail TEXT NOT NULL DEFAULT '',
				owner TEXT NOT NULL DEFAULT '',
				state TEXT NOT NULL DEFAULT 'open',
				user_state TEXT NOT NULL DEFAULT '',
				closed_by TEXT NOT NULL DEFAULT '',
				agent_notified INTEGER NOT NULL DEFAULT 0,
				seen_open_idle INTEGER NOT NULL DEFAULT 0,
				gone INTEGER NOT NULL DEFAULT 0,
				created_at TEXT NOT NULL,
				updated_at TEXT NOT NULL
			)`,
			`CREATE UNIQUE INDEX IF NOT EXISTS tasks_source ON tasks(server_id, session_id, source, source_key) WHERE source_key <> ''`,
			`CREATE INDEX IF NOT EXISTS tasks_session ON tasks(server_id, session_id)`,
		},
	},
	{
		version: 12,
		name:    "inbox",
		stmts: []string{
			/**
			 * The Inbox (ROADMAP I1): what needs a reply across connected
			 * sources, ported from equal-focus's model.
			 *
			 * `external_id` is the latest activity in the source (the newest
			 * message id or ts). A sync that sees a different one means new
			 * activity, which is what brings a done or snoozed item back
			 * (equal-focus's reactivation rule). Everything a person set
			 * (status, snooze, read, links) survives a re-sync.
			 */
			`CREATE TABLE IF NOT EXISTS inbox_items (
				id TEXT PRIMARY KEY,
				source TEXT NOT NULL,
				title TEXT NOT NULL,
				summary TEXT NOT NULL DEFAULT '',
				sender TEXT NOT NULL DEFAULT '',
				channel TEXT NOT NULL DEFAULT '',
				priority TEXT NOT NULL DEFAULT 'medium',
				grp TEXT NOT NULL DEFAULT '',
				status TEXT NOT NULL DEFAULT 'pending',
				read INTEGER NOT NULL DEFAULT 0,
				snooze_until TEXT NOT NULL DEFAULT '',
				external_id TEXT NOT NULL DEFAULT '',
				external_url TEXT NOT NULL DEFAULT '',
				full_content TEXT NOT NULL DEFAULT '',
				source_time TEXT NOT NULL,
				task_id TEXT NOT NULL DEFAULT '',
				session_id TEXT NOT NULL DEFAULT '',
				gone INTEGER NOT NULL DEFAULT 0,
				created_at TEXT NOT NULL,
				updated_at TEXT NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS inbox_items_status ON inbox_items(status, source_time)`,
			/**
			 * One row per connected source. Tokens are not here: they live in
			 * the OS keychain (equal-focus's local-store rule), and this row
			 * holds only what is safe to read: account, status, last sync.
			 */
			`CREATE TABLE IF NOT EXISTS inbox_integrations (
				source TEXT PRIMARY KEY,
				account TEXT NOT NULL DEFAULT '',
				config TEXT NOT NULL DEFAULT '{}',
				status TEXT NOT NULL DEFAULT 'connected',
				error TEXT NOT NULL DEFAULT '',
				last_sync_at TEXT NOT NULL DEFAULT '',
				last_sync_count INTEGER NOT NULL DEFAULT 0,
				connected_at TEXT NOT NULL
			)`,
		},
	},
	{
		version: 13,
		name:    "inbox folders and settings",
		stmts: []string{
			// Where an item sits in its source: a Gmail label, a Slack channel,
			// "Direct messages". The Inbox rail lists these under each source.
			`ALTER TABLE inbox_items ADD COLUMN folder TEXT NOT NULL DEFAULT ''`,
			// What to sync, per source (labels, channels, DMs on or off), apart
			// from what the connect recorded about the account.
			`ALTER TABLE inbox_integrations ADD COLUMN settings TEXT NOT NULL DEFAULT '{}'`,
		},
	},
	{
		version: 14,
		name:    "inbox activity",
		stmts: []string{
			// What the person did with each item, and how soon: the record the
			// pet learns from (what gets done at once, what goes to an agent,
			// which session takes which kind of mail).
			`CREATE TABLE inbox_activity (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				item_id TEXT NOT NULL,
				source TEXT NOT NULL,
				action TEXT NOT NULL,
				sender TEXT NOT NULL DEFAULT '',
				sender_domain TEXT NOT NULL DEFAULT '',
				folder TEXT NOT NULL DEFAULT '',
				category TEXT NOT NULL DEFAULT '',
				subject TEXT NOT NULL DEFAULT '',
				session_id TEXT NOT NULL DEFAULT '',
				via TEXT NOT NULL DEFAULT '',
				seconds_open INTEGER NOT NULL DEFAULT 0,
				note TEXT NOT NULL DEFAULT '',
				created_at TEXT NOT NULL
			)`,
			`CREATE INDEX inbox_activity_by_time ON inbox_activity(created_at)`,
			`CREATE INDEX inbox_activity_by_sender ON inbox_activity(sender_domain, action)`,
		},
	},
	{
		version: 15,
		name:    "inbox summaries",
		stmts: []string{
			// A thread's summary, made once and kept: for the message it
			// covers (external_id), so a new message marks it out of date
			// rather than silently wrong. edited = the person corrected it;
			// their text is never overwritten by a regenerate they did not ask for.
			`CREATE TABLE inbox_summaries (
				item_id TEXT PRIMARY KEY,
				text TEXT NOT NULL,
				covers TEXT NOT NULL DEFAULT '',
				edited INTEGER NOT NULL DEFAULT 0,
				model TEXT NOT NULL DEFAULT '',
				created_at TEXT NOT NULL,
				updated_at TEXT NOT NULL
			)`,
		},
	},
	{
		version: 16,
		name:    "inbox drafts",
		stmts: []string{
			// An unsent Gmail draft saved on the thread, so the list can say so.
			`ALTER TABLE inbox_items ADD COLUMN has_draft INTEGER NOT NULL DEFAULT 0`,
		},
	},
	{
		version: 17,
		name:    "inbox triage",
		stmts: []string{
			// The triage agent's read of an item (I2): the ask in one line,
			// how urgent, whether it is really for the person, and what it
			// suggests doing. For the message it covers, so a new message
			// gets a fresh read. decision = what the person did with the
			// suggestion (accepted / dismissed), which it learns from.
			`CREATE TABLE inbox_triage (
				item_id TEXT PRIMARY KEY,
				covers TEXT NOT NULL DEFAULT '',
				ask TEXT NOT NULL DEFAULT '',
				urgency TEXT NOT NULL DEFAULT 'normal',
				for_me INTEGER NOT NULL DEFAULT 1,
				suggestion TEXT NOT NULL DEFAULT '',
				session_id TEXT NOT NULL DEFAULT '',
				reason TEXT NOT NULL DEFAULT '',
				model TEXT NOT NULL DEFAULT '',
				decision TEXT NOT NULL DEFAULT '',
				created_at TEXT NOT NULL,
				updated_at TEXT NOT NULL
			)`,
		},
	},
	{
		version: 18,
		name:    "schedules",
		stmts: []string{
			// Scheduled prompts (A1): at the given days and time (or every N
			// minutes), start a session with the prompt, or send it to an
			// existing one. next_run_at is worked out from the rule; the run
			// history is the sessions themselves (filed in a group).
			`CREATE TABLE schedules (
				id TEXT PRIMARY KEY,
				name TEXT NOT NULL,
				prompt TEXT NOT NULL,
				runtime TEXT NOT NULL DEFAULT 'jcode',
				working_dir TEXT NOT NULL DEFAULT '',
				session_id TEXT NOT NULL DEFAULT '',
				days TEXT NOT NULL DEFAULT '',
				at_time TEXT NOT NULL DEFAULT '',
				every_minutes INTEGER NOT NULL DEFAULT 0,
				enabled INTEGER NOT NULL DEFAULT 1,
				next_run_at TEXT NOT NULL DEFAULT '',
				last_run_at TEXT NOT NULL DEFAULT '',
				last_session_id TEXT NOT NULL DEFAULT '',
				last_error TEXT NOT NULL DEFAULT '',
				runs INTEGER NOT NULL DEFAULT 0,
				created_at TEXT NOT NULL,
				updated_at TEXT NOT NULL
			)`,
		},
	},
	{
		version: 19,
		name:    "triage rules applied",
		stmts: []string{
			// What a standing rule did to the item, shown on it with Undo.
			`ALTER TABLE inbox_triage ADD COLUMN auto TEXT NOT NULL DEFAULT ''`,
		},
	},
	{
		version: 20,
		name:    "inbox accounts",
		stmts: []string{
			// Several accounts per source (your Gmail and support@): each item
			// belongs to one connection ("gmail", "gmail~2"). The connection
			// id is also inbox_integrations.source; the item's source stays the
			// kind ("gmail") so filters and rules keep working.
			`ALTER TABLE inbox_items ADD COLUMN conn TEXT NOT NULL DEFAULT ''`,
			`UPDATE inbox_items SET conn = source WHERE conn = ''`,
		},
	},
	{
		version: 21,
		name:    "triage corrections",
		stmts: []string{
			// What the triage got wrong, in the person's words ("the ask is
			// only RH21415; for us it is a reply, not a task"), kept with the
			// read and given to later reads.
			`ALTER TABLE inbox_triage ADD COLUMN correction TEXT NOT NULL DEFAULT ''`,
		},
	},
	{
		version: 22,
		name:    "contacts",
		stmts: []string{
			// Addresses seen in mail (From, To, Cc), for To/Cc autocomplete:
			// the name last used, how often and how lately they were seen,
			// and whether you wrote to them (ranked first).
			`CREATE TABLE contacts (
				email TEXT PRIMARY KEY,
				name TEXT NOT NULL DEFAULT '',
				seen INTEGER NOT NULL DEFAULT 0,
				sent_to INTEGER NOT NULL DEFAULT 0,
				last_seen TEXT NOT NULL DEFAULT '',
				source TEXT NOT NULL DEFAULT ''
			)`,
		},
	},
	{
		version: 23,
		name:    "prompt templates",
		stmts: []string{
			// Prompts you send often (ROADMAP S4), with {{variables}} filled
			// in on insert. Yours, or shared with everyone on this Manager.
			`CREATE TABLE templates (
				id TEXT PRIMARY KEY,
				owner TEXT NOT NULL DEFAULT '',
				name TEXT NOT NULL,
				body TEXT NOT NULL,
				shared INTEGER NOT NULL DEFAULT 0,
				uses INTEGER NOT NULL DEFAULT 0,
				created_at TEXT NOT NULL,
				updated_at TEXT NOT NULL
			)`,
		},
	},
	{
		version: 24,
		name:    "awaiting reply",
		stmts: []string{
			// Threads where you wrote last and they have not answered: the
			// "Sent, awaiting reply" view. Set on each sync; when you wrote.
			`ALTER TABLE inbox_items ADD COLUMN awaiting_since TEXT NOT NULL DEFAULT ''`,
		},
	},
	{
		version: 25,
		name:    "inbox settings kept across disconnect",
		stmts: []string{
			// A connection's settings (leave-out rules, labels, channels,
			// window) by kind and account, so disconnecting and connecting the
			// same account again does not reset them.
			`CREATE TABLE IF NOT EXISTS inbox_saved_settings (
				kind TEXT NOT NULL,
				account TEXT NOT NULL,
				settings TEXT NOT NULL,
				saved_at TEXT NOT NULL,
				PRIMARY KEY (kind, account)
			)`,
		},
	},
	{
		version: 26,
		name:    "mcp clients, approvals and activity",
		stmts: []string{
			// Who may call the app's tools, and how far (internal/mcp).
			// Only a token's hash is kept.
			`CREATE TABLE IF NOT EXISTS mcp_clients (
				id TEXT PRIMARY KEY,
				name TEXT NOT NULL,
				token_hash TEXT NOT NULL UNIQUE,
				max_risk TEXT NOT NULL,
				builtin INTEGER NOT NULL DEFAULT 0,
				created_at TEXT NOT NULL,
				last_used_at TEXT NOT NULL DEFAULT '',
				revoked_at TEXT NOT NULL DEFAULT ''
			)`,
			// A send held for the person's yes. The arguments are kept only
			// until it is decided, then cleared.
			`CREATE TABLE IF NOT EXISTS mcp_approvals (
				id TEXT PRIMARY KEY,
				client_id TEXT NOT NULL,
				tool TEXT NOT NULL,
				args TEXT NOT NULL,
				summary TEXT NOT NULL,
				status TEXT NOT NULL,
				result TEXT NOT NULL DEFAULT '',
				created_at TEXT NOT NULL,
				decided_at TEXT NOT NULL DEFAULT ''
			)`,
			// Every call, without its arguments or content.
			`CREATE TABLE IF NOT EXISTS mcp_activity (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				client_id TEXT NOT NULL,
				tool TEXT NOT NULL,
				risk TEXT NOT NULL,
				outcome TEXT NOT NULL,
				ms INTEGER NOT NULL,
				at TEXT NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS mcp_activity_at ON mcp_activity(at)`,
		},
	},
	{
		version: 27,
		name:    "inbox sync completeness",
		stmts: []string{
			// Whether the last sync read everything in its window ("nothing
			// missed", Inbox v2 A5), and when the last complete one was.
			`ALTER TABLE inbox_integrations ADD COLUMN last_complete INTEGER NOT NULL DEFAULT 1`,
			`ALTER TABLE inbox_integrations ADD COLUMN last_complete_at TEXT NOT NULL DEFAULT ''`,
		},
	},
	{
		version: 28,
		name:    "inbox starred",
		stmts: []string{
			`ALTER TABLE inbox_items ADD COLUMN starred INTEGER NOT NULL DEFAULT 0`,
		},
	},
	{
		version: 29,
		name:    "paired devices",
		stmts: []string{
			// Phones paired with this Mac (mobile app). Only a hash of each
			// device's token is kept; revoking a device deletes its row.
			`CREATE TABLE IF NOT EXISTS devices (
				id TEXT PRIMARY KEY,
				name TEXT NOT NULL,
				token_hash TEXT NOT NULL UNIQUE,
				created_at TEXT NOT NULL,
				last_seen_at TEXT NOT NULL DEFAULT ''
			)`,
		},
	},
	{
		version: 30,
		name:    "inbox remind if no reply",
		stmts: []string{
			// E1: bring a conversation back at snooze_until if they still have
			// not answered (awaiting_since still set).
			`ALTER TABLE inbox_items ADD COLUMN remind_if_no_reply INTEGER NOT NULL DEFAULT 0`,
		},
	},
	{
		version: 31,
		name:    "meetings",
		stmts: []string{
			// Notes and recorded meetings (docs/MEETINGS_PLAN.md). Each is
			// also an inbox_items row (source "meetings"); text only, sealed.
			`CREATE TABLE IF NOT EXISTS meetings (
				id TEXT PRIMARY KEY,
				item_id TEXT NOT NULL UNIQUE,
				title TEXT NOT NULL,
				kind TEXT NOT NULL DEFAULT 'meeting',
				template TEXT NOT NULL DEFAULT 'general',
				attendees TEXT NOT NULL DEFAULT '[]',
				state TEXT NOT NULL DEFAULT 'live',
				started_at TEXT NOT NULL,
				ended_at TEXT NOT NULL DEFAULT '',
				seconds REAL NOT NULL DEFAULT 0,
				notes TEXT NOT NULL DEFAULT '',
				transcript TEXT NOT NULL DEFAULT '',
				result TEXT NOT NULL DEFAULT '',
				device TEXT NOT NULL DEFAULT '',
				updated_at TEXT NOT NULL
			)`,
		},
	},
	{
		version: 32,
		name:    "inbox custom actions",
		stmts: []string{
			// Saved message actions ("document pendency": reply all, add
			// Simon in To, Dhoorjati and Sarath in Cc, ask Simon to check).
			// spec is the sealed JSON; sig names the recipients pattern so a
			// suggestion is not offered again once saved or dismissed.
			`CREATE TABLE IF NOT EXISTS inbox_actions (
				id TEXT PRIMARY KEY,
				state TEXT NOT NULL DEFAULT 'active',
				sig TEXT NOT NULL DEFAULT '',
				spec TEXT NOT NULL,
				uses INTEGER NOT NULL DEFAULT 0,
				created_at TEXT NOT NULL,
				updated_at TEXT NOT NULL
			)`,
		},
	},
	{
		version: 33,
		name:    "assistant chat history",
		stmts: []string{
			// The assistant's chat as the window shows it (questions, answers,
			// what was proposed and how it ended), kept so it survives a
			// restart and is the same in the main window and the pet. One
			// row; the body is sealed JSON.
			`CREATE TABLE IF NOT EXISTS assistant_history (
				id INTEGER PRIMARY KEY CHECK (id = 1),
				body TEXT NOT NULL,
				updated_at TEXT NOT NULL
			)`,
		},
	},
	{
		version: 34,
		name:    "inbox spaces",
		stmts: []string{
			// What an item is about: the space (client, org or project:
			// "HDFC") and the issue in it ("RH153308 onboarding kit"). Items
			// with the same names form the Inbox's map. Read by the model, or
			// set by the person (by_person: never overwritten by a read).
			// Kept apart from triage so done items are filed too, and filing
			// never resets a triage decision. Names sealed.
			`CREATE TABLE IF NOT EXISTS inbox_space (
				item_id TEXT PRIMARY KEY,
				space TEXT NOT NULL,
				issue TEXT NOT NULL DEFAULT '',
				by_person INTEGER NOT NULL DEFAULT 0,
				updated_at TEXT NOT NULL
			)`,
		},
	},
	{
		version: 35,
		name:    "server secrets",
		stmts: []string{
			// Keys for shared connectors (a helpdesk's API key) on the hosted
			// Manager, which has no keychain. Values sealed with the content
			// key; without one nothing is written (see DBSecrets).
			`CREATE TABLE IF NOT EXISTS server_secret (
				key TEXT PRIMARY KEY,
				value TEXT NOT NULL,
				updated_at TEXT NOT NULL
			)`,
		},
	},
	{
		version: 36,
		name:    "day plan",
		stmts: []string{
			// Plan my day: where a task sits in a day, how long it takes and how
			// important it is, as the person set them. Kept apart from `tasks`, whose
			// rows are re-synced from agents. A row exists only once the person
			// placed, sized or ranked a task; no row means "not planned yet". The
			// plan lives here, in Dispatch: it never writes to a calendar.
			`CREATE TABLE IF NOT EXISTS day_plan (
				task_id TEXT NOT NULL,
				day TEXT NOT NULL,
				start_min INTEGER NOT NULL DEFAULT -1,
				minutes INTEGER NOT NULL DEFAULT 0,
				priority INTEGER NOT NULL DEFAULT 0,
				updated_at TEXT NOT NULL,
				PRIMARY KEY (task_id, day)
			)`,
			`CREATE INDEX IF NOT EXISTS day_plan_day ON day_plan(day)`,
		},
	},
	{
		version: 37,
		name:    "pet memory",
		stmts: []string{
			// The pet's own memory (what it has learned about the person and how they
			// work together), kept apart from jcode's shared memory so it is the pet's
			// and the person can see, pin, edit and delete every line of it. The text is
			// sealed like the Inbox: it names people and quotes mail. `kind` is one of
			// fact, preference, person, habit, voice, persona. `source` says where a
			// line came from (told, saw, reflected, edited), `pinned` lines are never
			// dropped to make room.
			`CREATE TABLE IF NOT EXISTS pet_memory (
				id TEXT PRIMARY KEY,
				owner TEXT NOT NULL DEFAULT '',
				kind TEXT NOT NULL,
				text TEXT NOT NULL,
				source TEXT NOT NULL DEFAULT 'told',
				pinned INTEGER NOT NULL DEFAULT 0,
				uses INTEGER NOT NULL DEFAULT 0,
				created_at TEXT NOT NULL,
				updated_at TEXT NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS pet_memory_owner ON pet_memory(owner, kind)`,
		},
	},
	{
		version: 38,
		name:    "pet briefing",
		stmts: []string{
			// The pet's morning briefing, one row per person per day. The row's existence is
			// what makes it "once a day": whatever happens (the Mac slept through 9, the app
			// restarted, two windows are open) a day with a row is done. The text is sealed
			// like the Inbox (it names people and quotes mail). `seen_at` is set when the
			// person has seen it, so a briefing made while the app was closed is shown the next
			// time the pet is on screen.
			`CREATE TABLE IF NOT EXISTS pet_briefing (
				owner TEXT NOT NULL,
				day TEXT NOT NULL,
				text TEXT NOT NULL,
				facts TEXT NOT NULL DEFAULT '',
				source TEXT NOT NULL DEFAULT 'morning',
				created_at TEXT NOT NULL,
				seen_at TEXT NOT NULL DEFAULT '',
				PRIMARY KEY (owner, day)
			)`,
		},
	},
	{
		version: 39,
		name:    "pet sent",
		stmts: []string{
			// What the pet sent to agents for the person (after their yes), so the pet can
			// show where each one stands. The text is sealed: it quotes mail and names people.
			`CREATE TABLE IF NOT EXISTS pet_sent (
				id TEXT PRIMARY KEY,
				owner TEXT NOT NULL,
				session_id TEXT NOT NULL,
				text TEXT NOT NULL,
				sent_at TEXT NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS pet_sent_owner ON pet_sent (owner, sent_at DESC)`,
		},
	},
	{
		version: 40,
		name:    "recipient greetings",
		stmts: []string{
			// How the person opens a message to each recipient, learned from what they send
			// ("Hi Lijesh Sir", "Hi", "Hi Senthil"): one row per recipient address and greeting form, with
			// how many times it was used and when last. The address is the key, so it is sealed like the
			// rest of the Inbox, and the form too (it carries the recipient's name).
			`CREATE TABLE IF NOT EXISTS recipient_greetings (
				owner TEXT NOT NULL,
				recipient TEXT NOT NULL,
				form TEXT NOT NULL,
				uses INTEGER NOT NULL DEFAULT 1,
				last_at TEXT NOT NULL,
				PRIMARY KEY (owner, recipient, form)
			)`,
			// Messages already read for this (the one-time backfill and live sends), so a message is never
			// counted twice.
			`CREATE TABLE IF NOT EXISTS greeting_seen (
				owner TEXT NOT NULL,
				message TEXT NOT NULL,
				PRIMARY KEY (owner, message)
			)`,
		},
	},
	{
		version: 41,
		name:    "group notes",
		stmts: []string{
			// What belongs in an Inbox group or sub-group, in the person's words: a definition they wrote
			// ("definition") or a lesson from moving a message and saying why ("lesson"). Everything is
			// sealed like the rest of the Inbox (the group names, the words and the message it came from),
			// so they are read whole and filtered in code.
			`CREATE TABLE IF NOT EXISTS group_notes (
				id TEXT PRIMARY KEY,
				kind TEXT NOT NULL,
				space TEXT NOT NULL,
				issue TEXT NOT NULL,
				body TEXT NOT NULL,
				context TEXT NOT NULL,
				created_at TEXT NOT NULL
			)`,
		},
	},
	{
		version: 42,
		name:    "routines",
		stmts: []string{
			// A routine: when new mail is filed in a group (or sub-group), hand it to an agent session with an
			// instruction, to leave a DRAFT (never a send). The group, the agent's name and the instruction are
			// sealed like the rest of the Inbox. A run is one mail the routine took: its state and what came of it.
			`CREATE TABLE IF NOT EXISTS routines (
				id TEXT PRIMARY KEY,
				name TEXT NOT NULL,
				space TEXT NOT NULL,
				issue TEXT NOT NULL,
				agent_session TEXT NOT NULL,
				agent_title TEXT NOT NULL,
				instruction TEXT NOT NULL,
				enabled INTEGER NOT NULL DEFAULT 1,
				created_at TEXT NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS routine_runs (
				id TEXT PRIMARY KEY,
				routine_id TEXT NOT NULL,
				item_id TEXT NOT NULL,
				subject TEXT NOT NULL,
				state TEXT NOT NULL,
				note TEXT NOT NULL,
				started_at TEXT NOT NULL,
				finished_at TEXT NOT NULL,
				seen INTEGER NOT NULL DEFAULT 0
			)`,
			`CREATE UNIQUE INDEX IF NOT EXISTS routine_runs_once ON routine_runs (routine_id, item_id)`,
			`CREATE INDEX IF NOT EXISTS routine_runs_state ON routine_runs (state, started_at)`,
		},
	},
	{
		version: 43,
		name:    "routine_description_and_matches",
		stmts: []string{
			// A routine can be described in words (sealed like the instruction) instead of, or as well as, filed
			// under a group: each is a filter, and a mail must pass every one that is set. The group may now be empty.
			`ALTER TABLE routines ADD COLUMN description TEXT NOT NULL DEFAULT ''`,
			// Which routine (or none: routine_id empty) a mail was decided to belong to. One decision per mail, made
			// once, so the model is asked once however often the mail is looked at.
			`CREATE TABLE IF NOT EXISTS routine_matches (
				item_id TEXT PRIMARY KEY,
				routine_id TEXT NOT NULL,
				reason TEXT NOT NULL,
				matcher TEXT NOT NULL,
				decided_at TEXT NOT NULL
			)`,
		},
	},
	{
		version: 44,
		name:    "group_rules",
		stmts: []string{
			// A filter that files mail into a group: the person's own rule ("from:hdfc.bank.in", "subject:kit"),
			// read in code before the model files anything. The group, sub-group and filter are sealed.
			`CREATE TABLE IF NOT EXISTS group_rules (
				id TEXT PRIMARY KEY,
				space TEXT NOT NULL,
				issue TEXT NOT NULL,
				filter TEXT NOT NULL,
				enabled INTEGER NOT NULL DEFAULT 1,
				applied INTEGER NOT NULL DEFAULT 0,
				created_at TEXT NOT NULL
			)`,
			// Why an item sits in its group, when a rule put it there ("" otherwise).
			`ALTER TABLE inbox_space ADD COLUMN rule_id TEXT NOT NULL DEFAULT ''`,
		},
	},
	{
		version: 45,
		name:    "group_description_matches",
		stmts: []string{
			// Which group (or none: space empty) a group description decided for a mail. One decision per mail, made
			// once, so the matcher is asked once however often the mail is looked at.
			`CREATE TABLE IF NOT EXISTS group_desc_matches (
				item_id TEXT PRIMARY KEY,
				space TEXT NOT NULL,
				issue TEXT NOT NULL,
				reason TEXT NOT NULL,
				decided_at TEXT NOT NULL
			)`,
			// Why an item sits in its group, when a description put it there (1) rather than a filter or a guess.
			`ALTER TABLE inbox_space ADD COLUMN by_desc INTEGER NOT NULL DEFAULT 0`,
		},
	},
	{
		version: 46,
		name:    "docs",
		stmts: []string{
			// Shareable documents that belong to a session (docs/PLAN-docs.md). One row per doc, one per version.
			`CREATE TABLE IF NOT EXISTS docs (
				id TEXT PRIMARY KEY,
				session_id TEXT NOT NULL DEFAULT '',
				title TEXT NOT NULL,
				kind TEXT NOT NULL DEFAULT 'markdown',
				version INTEGER NOT NULL DEFAULT 1,
				author TEXT NOT NULL DEFAULT 'person',
				owner TEXT NOT NULL DEFAULT '',
				share_token TEXT NOT NULL DEFAULT '',
				created_at TEXT NOT NULL,
				updated_at TEXT NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS docs_session ON docs(session_id, updated_at)`,
			`CREATE INDEX IF NOT EXISTS docs_share ON docs(share_token)`,
			`CREATE TABLE IF NOT EXISTS doc_versions (
				doc_id TEXT NOT NULL,
				version INTEGER NOT NULL,
				title TEXT NOT NULL,
				content TEXT NOT NULL,
				author TEXT NOT NULL DEFAULT 'person',
				note TEXT NOT NULL DEFAULT '',
				created_at TEXT NOT NULL,
				PRIMARY KEY (doc_id, version)
			)`,
		},
	},
	{
		version: 47,
		name:    "routine_notes",
		stmts: []string{
			// What a routine has learned it is NOT for, one rule per line (sealed), from the person saying "wrong" on a
			// match. Kept apart from the description so that editing the routine never erases what it learned.
			`ALTER TABLE routines ADD COLUMN notes TEXT NOT NULL DEFAULT ''`,
			// A routine can do more than hand a message to an agent (this is the merge of the old "rules" into routines):
			// action is agent (default), done, ignore, snooze or task; match is an optional filter in the search box's
			// language ("from:support@x.com", sealed); snooze_hours is how long "snooze" waits.
			`ALTER TABLE routines ADD COLUMN action TEXT NOT NULL DEFAULT 'agent'`,
			`ALTER TABLE routines ADD COLUMN match_query TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE routines ADD COLUMN snooze_hours INTEGER NOT NULL DEFAULT 0`,
		},
	},
	{
		version: 48,
		name:    "views",
		stmts: []string{
			// A view is a doc pinned to the Inbox with the recipe that makes it again (docs/PLAN-custom-views.md). The doc
			// stays a doc: versions, sharing, export. The view only adds what refreshing needs. Text the person wrote is sealed.
			`CREATE TABLE IF NOT EXISTS views (
				id TEXT PRIMARY KEY,
				doc_id TEXT NOT NULL,
				owner TEXT NOT NULL DEFAULT '',
				brief TEXT NOT NULL DEFAULT '',
				sources TEXT NOT NULL DEFAULT '',
				position INTEGER NOT NULL DEFAULT 0,
				schedule TEXT NOT NULL DEFAULT '',
				at_time TEXT NOT NULL DEFAULT '09:00',
				day_of_week INTEGER NOT NULL DEFAULT 1,
				day_of_month INTEGER NOT NULL DEFAULT 1,
				next_run_at TEXT NOT NULL DEFAULT '',
				last_run_at TEXT NOT NULL DEFAULT '',
				last_status TEXT NOT NULL DEFAULT '',
				last_note TEXT NOT NULL DEFAULT '',
				last_inputs TEXT NOT NULL DEFAULT '',
				refreshing_since TEXT NOT NULL DEFAULT '',
				created_at TEXT NOT NULL
			)`,
			`CREATE UNIQUE INDEX IF NOT EXISTS views_doc ON views(doc_id)`,
			`CREATE INDEX IF NOT EXISTS views_owner ON views(owner, position)`,
		},
	},
	{
		version: 49,
		name:    "whatsapp",
		stmts: []string{
			// WhatsApp Web read in a window of the Mac app (docs/PLAN-whatsapp.md). Names of chats seen (for picking),
			// and, only for picked chats, the latest line and the messages that were on screen. Text is sealed.
			`CREATE TABLE IF NOT EXISTS wa_seen (
				name TEXT PRIMARY KEY,
				seen_at TEXT NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS wa_chat (
				name TEXT PRIMARY KEY,
				preview TEXT NOT NULL DEFAULT '',
				sender TEXT NOT NULL DEFAULT '',
				from_me INTEGER NOT NULL DEFAULT 0,
				unread INTEGER NOT NULL DEFAULT 0,
				shown_at TEXT NOT NULL DEFAULT '',
				changed_at TEXT NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS wa_messages (
				chat TEXT NOT NULL,
				mkey TEXT NOT NULL,
				who TEXT NOT NULL DEFAULT '',
				shown_at TEXT NOT NULL DEFAULT '',
				body TEXT NOT NULL DEFAULT '',
				from_me INTEGER NOT NULL DEFAULT 0,
				seen_at TEXT NOT NULL,
				PRIMARY KEY (chat, mkey)
			)`,
		},
	},
	{
		version: 50,
		name:    "view bookmarks",
		stmts: []string{
			// A bookmarked view is shown at the very top of the left bar, above My views. It is the person's own choice.
			`ALTER TABLE views ADD COLUMN bookmarked INTEGER NOT NULL DEFAULT 0`,
		},
	},
	{
		version: 51,
		name:    "agent loops",
		stmts: []string{
			// A loop: two or more roles hand work back and forth until one says it is done, or it needs the person.
			`CREATE TABLE IF NOT EXISTS loops (
				id TEXT PRIMARY KEY,
				name TEXT NOT NULL,
				brief TEXT NOT NULL,
				workdir TEXT NOT NULL,
				item_id TEXT NOT NULL DEFAULT '',
				state TEXT NOT NULL,
				turn INTEGER NOT NULL DEFAULT 0,
				max_rounds INTEGER NOT NULL,
				note TEXT NOT NULL DEFAULT '',
				created_at TEXT NOT NULL,
				finished_at TEXT NOT NULL DEFAULT ''
			)`,
			`CREATE TABLE IF NOT EXISTS loop_roles (
				loop_id TEXT NOT NULL,
				idx INTEGER NOT NULL,
				name TEXT NOT NULL,
				instruction TEXT NOT NULL,
				session_id TEXT NOT NULL DEFAULT '',
				PRIMARY KEY (loop_id, idx)
			)`,
			`CREATE TABLE IF NOT EXISTS loop_events (
				id TEXT PRIMARY KEY,
				loop_id TEXT NOT NULL,
				turn INTEGER NOT NULL,
				role TEXT NOT NULL,
				verdict TEXT NOT NULL,
				text TEXT NOT NULL,
				at TEXT NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS loop_events_loop ON loop_events (loop_id, at)`,
			`ALTER TABLE loops ADD COLUMN gate_task TEXT NOT NULL DEFAULT ''`,
			// A routine whose action is "loop" starts a loop from the message it takes: its roles, folder and rounds (sealed JSON).
			`ALTER TABLE routines ADD COLUMN loop_spec TEXT NOT NULL DEFAULT ''`,
			// What loops learned about a repository or feature (keyed by folder): short lessons, sealed, each removable.
			// distilled says a finished loop has been read for lessons, so it is read once.
			`CREATE TABLE IF NOT EXISTS loop_memory (
				id TEXT PRIMARY KEY,
				workdir TEXT NOT NULL,
				note TEXT NOT NULL,
				loop_id TEXT NOT NULL,
				created_at TEXT NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS loop_memory_dir ON loop_memory (workdir, created_at)`,
			`ALTER TABLE loops ADD COLUMN distilled INTEGER NOT NULL DEFAULT 0`,
		},
	},
	{
		version: 52,
		name:    "audit log and sleep history",
		stmts: []string{
			// Every change made through the API: who, how, what and how it ended. No bodies (see audit.go).
			`CREATE TABLE IF NOT EXISTS audit_log (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				at TEXT NOT NULL,
				actor TEXT NOT NULL DEFAULT '',
				via TEXT NOT NULL DEFAULT '',
				area TEXT NOT NULL DEFAULT '',
				action TEXT NOT NULL,
				target TEXT NOT NULL DEFAULT '',
				status INTEGER NOT NULL DEFAULT 0,
				outcome TEXT NOT NULL DEFAULT '',
				request_id TEXT NOT NULL DEFAULT '',
				detail TEXT NOT NULL DEFAULT ''
			)`,
			`CREATE INDEX IF NOT EXISTS audit_log_area ON audit_log (area, id)`,
			// Sleep: a row per run (kept past the 30 days its moved files are) and an event per item it touched.
			`CREATE TABLE IF NOT EXISTS sleep_runs (
				run TEXT PRIMARY KEY,
				at TEXT NOT NULL,
				trigger TEXT NOT NULL DEFAULT 'manual',
				tasks INTEGER NOT NULL DEFAULT 0,
				sessions INTEGER NOT NULL DEFAULT 0,
				archived INTEGER NOT NULL DEFAULT 0,
				memories INTEGER NOT NULL DEFAULT 0,
				lessons INTEGER NOT NULL DEFAULT 0,
				failed INTEGER NOT NULL DEFAULT 0,
				bytes INTEGER NOT NULL DEFAULT 0,
				undone_at TEXT NOT NULL DEFAULT ''
			)`,
			`CREATE TABLE IF NOT EXISTS sleep_events (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				run TEXT NOT NULL,
				at TEXT NOT NULL,
				kind TEXT NOT NULL,
				target TEXT NOT NULL DEFAULT '',
				title TEXT NOT NULL DEFAULT '',
				outcome TEXT NOT NULL,
				note TEXT NOT NULL DEFAULT ''
			)`,
			`CREATE INDEX IF NOT EXISTS sleep_events_run ON sleep_events (run, id)`,
		},
	},
	{
		version: 53,
		name:    "a routine run knows its agent session and loop",
		stmts: []string{
			// Which agent took the message (an agent routine: the routine's agent; a loop: its first role's session), and the
			// loop it started, so the message can show progress and link to the work.
			`ALTER TABLE routine_runs ADD COLUMN session_id TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE routine_runs ADD COLUMN loop_id TEXT NOT NULL DEFAULT ''`,
		},
	},
	{
		version: 54,
		name:    "whatsapp history: every latest line kept, with a real time",
		stmts: []string{
			// A chat's thread is no longer only what was on screen while it was open: each new latest line seen in the chat
			// list is kept too (src 'list'), so the thread grows as messages arrive, like Slack's. msg_at is when the line was
			// said as well as it can be told (WhatsApp prints "Yesterday", which is wrong tomorrow); has_time says whether it
			// is a time or only a day.
			`ALTER TABLE wa_messages ADD COLUMN msg_at TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE wa_messages ADD COLUMN has_time INTEGER NOT NULL DEFAULT 0`,
			`ALTER TABLE wa_messages ADD COLUMN src TEXT NOT NULL DEFAULT 'open'`,
		},
	},
	{
		version: 55,
		name:    "the hub: who may use it, which Macs signed in, and what they pulled",
		stmts: []string{
			// The hosted Manager (manager.dev.equal.in) is the hub the Mac apps sign in to for updates and the sign-in apps' setup file.
			// status: approved | requested | denied | revoked. Who is on the list is the whole of "who has access".
			`CREATE TABLE IF NOT EXISTS hub_members (
				email TEXT PRIMARY KEY,
				name TEXT NOT NULL DEFAULT '',
				status TEXT NOT NULL,
				requested_at TEXT NOT NULL DEFAULT '',
				decided_by TEXT NOT NULL DEFAULT '',
				decided_at TEXT NOT NULL DEFAULT '',
				last_login_at TEXT NOT NULL DEFAULT ''
			)`,
			// One row per Mac that signed in. The token is kept as a hash, and is good for the hub only (not for the Manager's API).
			`CREATE TABLE IF NOT EXISTS hub_devices (
				id TEXT PRIMARY KEY,
				email TEXT NOT NULL,
				device_name TEXT NOT NULL DEFAULT '',
				app_version TEXT NOT NULL DEFAULT '',
				token_hash TEXT NOT NULL UNIQUE,
				created_at TEXT NOT NULL,
				last_seen_at TEXT NOT NULL DEFAULT '',
				revoked INTEGER NOT NULL DEFAULT 0
			)`,
			// Who logged in, who asked, who decided, who pulled which file. Append only.
			`CREATE TABLE IF NOT EXISTS hub_audit (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				at TEXT NOT NULL,
				email TEXT NOT NULL DEFAULT '',
				event TEXT NOT NULL,
				device_id TEXT NOT NULL DEFAULT '',
				ip TEXT NOT NULL DEFAULT '',
				detail TEXT NOT NULL DEFAULT ''
			)`,
			`CREATE INDEX IF NOT EXISTS hub_audit_at ON hub_audit (id)`,
			// The sign-in apps' setup file the hub hands to approved Macs (sealed at rest, like every secret in this database).
			`CREATE TABLE IF NOT EXISTS hub_config (
				name TEXT PRIMARY KEY,
				body TEXT NOT NULL,
				updated_by TEXT NOT NULL DEFAULT '',
				updated_at TEXT NOT NULL DEFAULT ''
			)`,
			// Whoever already has an account on this Manager keeps access to the hub.
			`INSERT OR IGNORE INTO hub_members (email, name, status, decided_by, decided_at)
				SELECT lower(email), name, 'approved', 'migration', strftime('%Y-%m-%dT%H:%M:%SZ','now') FROM users WHERE email IS NOT NULL AND email <> ''`,
		},
	},
	{
		version: 56,
		name:    "whatsapp photos: a small preview kept with the message",
		stmts: []string{
			// photo says the message had a picture; image is its preview (a small JPEG as a data: address), sealed like the text.
			// Empty while the picture was there but not yet readable, and filled when a later look reads it.
			`ALTER TABLE wa_messages ADD COLUMN photo INTEGER NOT NULL DEFAULT 0`,
			`ALTER TABLE wa_messages ADD COLUMN image TEXT NOT NULL DEFAULT ''`,
		},
	},
}

func (s *Store) migrate() error {
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return fmt.Errorf("create migrations table: %w", err)
	}

	for _, m := range migrations {
		var count int
		if err := s.db.QueryRow(`SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, m.version).Scan(&count); err != nil {
			return fmt.Errorf("check migration %d: %w", m.version, err)
		}
		if count > 0 {
			continue
		}

		// Transactional so a partial migration cannot leave a half-built schema.
		tx, err := s.db.Begin()
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", m.version, err)
		}
		for _, stmt := range m.stmts {
			if _, err := tx.Exec(stmt); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("migration %d (%s): %w", m.version, m.name, err)
			}
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`,
			m.version, m.name, time.Now().UTC().Format(time.RFC3339)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %d: %w", m.version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", m.version, err)
		}
	}
	return nil
}

// SessionMetadata is Manager-owned session annotation. It is never authoritative
// over jcode state.
type SessionMetadata struct {
	SessionID    string     `json:"sessionId"`
	ServerID     string     `json:"serverId"`
	DisplayName  string     `json:"displayName,omitempty"`
	Favorite     bool       `json:"favorite"`
	Hidden       bool       `json:"hidden"`
	Notes        string     `json:"notes,omitempty"`
	Tags         []string   `json:"tags"`
	LastViewedAt *time.Time `json:"lastViewedAt,omitempty"`
	// CreatedBy is the account that created the session, when one is known.
	// Empty for sessions that predate ownership, and for anything started
	// outside the Manager.
	CreatedBy string `json:"createdBy,omitempty"`
	TeamID    string `json:"teamId,omitempty"`
}

// SessionMetadata reads one session's metadata, returning zero values when none
// has been recorded.
func (s *Store) SessionMetadata(ctx context.Context, serverID, sessionID string) (*SessionMetadata, error) {
	md := &SessionMetadata{SessionID: sessionID, ServerID: serverID, Tags: []string{}}

	var lastViewed sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT display_name, favorite, hidden, notes, last_viewed_at
		 FROM session_metadata WHERE server_id = ? AND session_id = ?`,
		serverID, sessionID,
	).Scan(&md.DisplayName, &md.Favorite, &md.Hidden, &md.Notes, &lastViewed)
	if err != nil && err != sql.ErrNoRows {
		return nil, err
	}
	if lastViewed.Valid {
		if t, perr := time.Parse(time.RFC3339, lastViewed.String); perr == nil {
			md.LastViewedAt = &t
		}
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT tag FROM session_tags WHERE server_id = ? AND session_id = ? ORDER BY tag`,
		serverID, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var tag string
		if err := rows.Scan(&tag); err != nil {
			return nil, err
		}
		md.Tags = append(md.Tags, tag)
	}
	return md, rows.Err()
}

// AllSessionMetadata returns every recorded session annotation, keyed by session
// id, so the list endpoint can enrich without one query per session.
func (s *Store) AllSessionMetadata(ctx context.Context, serverID string) (map[string]*SessionMetadata, error) {
	out := map[string]*SessionMetadata{}

	rows, err := s.db.QueryContext(ctx,
		`SELECT session_id, display_name, favorite, hidden, notes, last_viewed_at,
		        COALESCE(created_by, ''), COALESCE(team_id, '')
		 FROM session_metadata WHERE server_id = ?`, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		md := &SessionMetadata{ServerID: serverID, Tags: []string{}}
		var lastViewed sql.NullString
		if err := rows.Scan(&md.SessionID, &md.DisplayName, &md.Favorite, &md.Hidden, &md.Notes, &lastViewed,
			&md.CreatedBy, &md.TeamID); err != nil {
			return nil, err
		}
		if lastViewed.Valid {
			if t, perr := time.Parse(time.RFC3339, lastViewed.String); perr == nil {
				md.LastViewedAt = &t
			}
		}
		out[md.SessionID] = md
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	tagRows, err := s.db.QueryContext(ctx,
		`SELECT session_id, tag FROM session_tags WHERE server_id = ? ORDER BY tag`, serverID)
	if err != nil {
		return nil, err
	}
	defer tagRows.Close()
	for tagRows.Next() {
		var sessionID, tag string
		if err := tagRows.Scan(&sessionID, &tag); err != nil {
			return nil, err
		}
		md, ok := out[sessionID]
		if !ok {
			md = &SessionMetadata{SessionID: sessionID, ServerID: serverID, Tags: []string{}}
			out[sessionID] = md
		}
		md.Tags = append(md.Tags, tag)
	}
	return out, tagRows.Err()
}

// MetadataPatch is a partial update. Nil fields are left unchanged, which is
// what lets the UI send only what the user actually edited.
type MetadataPatch struct {
	DisplayName *string   `json:"displayName,omitempty"`
	Favorite    *bool     `json:"favorite,omitempty"`
	Hidden      *bool     `json:"hidden,omitempty"`
	Notes       *string   `json:"notes,omitempty"`
	Tags        *[]string `json:"tags,omitempty"`
	Viewed      *bool     `json:"viewed,omitempty"`
}

// UpdateSessionMetadata applies a patch and returns the stored result.
func (s *Store) UpdateSessionMetadata(ctx context.Context, serverID, sessionID string, patch MetadataPatch) (*SessionMetadata, error) {
	now := time.Now().UTC().Format(time.RFC3339)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO session_metadata (session_id, server_id, created_at, updated_at)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(server_id, session_id) DO NOTHING`,
		sessionID, serverID, now, now); err != nil {
		return nil, err
	}

	set := []string{"updated_at = ?"}
	args := []any{now}
	if patch.DisplayName != nil {
		set = append(set, "display_name = ?")
		args = append(args, strings.TrimSpace(*patch.DisplayName))
	}
	if patch.Favorite != nil {
		set = append(set, "favorite = ?")
		args = append(args, boolToInt(*patch.Favorite))
	}
	if patch.Hidden != nil {
		set = append(set, "hidden = ?")
		args = append(args, boolToInt(*patch.Hidden))
	}
	if patch.Notes != nil {
		set = append(set, "notes = ?")
		args = append(args, *patch.Notes)
	}
	if patch.Viewed != nil && *patch.Viewed {
		set = append(set, "last_viewed_at = ?")
		args = append(args, now)
	}
	args = append(args, serverID, sessionID)

	query := "UPDATE session_metadata SET " + strings.Join(set, ", ") + " WHERE server_id = ? AND session_id = ?"
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return nil, err
	}

	if patch.Tags != nil {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM session_tags WHERE server_id = ? AND session_id = ?`, serverID, sessionID); err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		for _, tag := range *patch.Tags {
			tag = strings.ToLower(strings.TrimSpace(tag))
			if tag == "" || seen[tag] {
				continue
			}
			seen[tag] = true
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO session_tags (session_id, server_id, tag) VALUES (?, ?, ?)`,
				sessionID, serverID, tag); err != nil {
				return nil, err
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.SessionMetadata(ctx, serverID, sessionID)
}

// Project is a Manager-level grouping around a working directory.
type Project struct {
	ID           string     `json:"id"`
	ServerID     string     `json:"serverId"`
	Name         string     `json:"name"`
	Path         string     `json:"path"`
	Repository   string     `json:"repository,omitempty"`
	Favorite     bool       `json:"favorite"`
	LastOpenedAt *time.Time `json:"lastOpenedAt,omitempty"`
}

// UpsertProject creates or updates a project by (server, path).
func (s *Store) UpsertProject(ctx context.Context, p Project) (*Project, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	if p.ServerID == "" {
		p.ServerID = "local"
	}
	if p.ID == "" {
		p.ID = newID("prj")
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO projects (id, server_id, name, path, repository, favorite, created_at, updated_at, last_opened_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(server_id, path) DO UPDATE SET
		   name = excluded.name,
		   repository = excluded.repository,
		   favorite = excluded.favorite,
		   updated_at = excluded.updated_at`,
		p.ID, p.ServerID, p.Name, p.Path, p.Repository, boolToInt(p.Favorite), now, now, now); err != nil {
		return nil, err
	}
	return s.ProjectByPath(ctx, p.ServerID, p.Path)
}

// ProjectByPath looks up one project.
func (s *Store) ProjectByPath(ctx context.Context, serverID, path string) (*Project, error) {
	p := &Project{}
	var lastOpened sql.NullString
	var favorite int
	err := s.db.QueryRowContext(ctx,
		`SELECT id, server_id, name, path, repository, favorite, last_opened_at
		 FROM projects WHERE server_id = ? AND path = ?`, serverID, path,
	).Scan(&p.ID, &p.ServerID, &p.Name, &p.Path, &p.Repository, &favorite, &lastOpened)
	if err != nil {
		return nil, err
	}
	p.Favorite = favorite != 0
	if lastOpened.Valid {
		if t, perr := time.Parse(time.RFC3339, lastOpened.String); perr == nil {
			p.LastOpenedAt = &t
		}
	}
	return p, nil
}

// Projects lists projects, most recently opened first.
func (s *Store) Projects(ctx context.Context, serverID string) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, server_id, name, path, repository, favorite, last_opened_at
		 FROM projects WHERE server_id = ?
		 ORDER BY favorite DESC, COALESCE(last_opened_at, '') DESC, name`, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Project{}
	for rows.Next() {
		var p Project
		var lastOpened sql.NullString
		var favorite int
		if err := rows.Scan(&p.ID, &p.ServerID, &p.Name, &p.Path, &p.Repository, &favorite, &lastOpened); err != nil {
			return nil, err
		}
		p.Favorite = favorite != 0
		if lastOpened.Valid {
			if t, perr := time.Parse(time.RFC3339, lastOpened.String); perr == nil {
				p.LastOpenedAt = &t
			}
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// TouchProject records that a project was opened.
func (s *Store) TouchProject(ctx context.Context, serverID, path string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE projects SET last_opened_at = ? WHERE server_id = ? AND path = ?`,
		time.Now().UTC().Format(time.RFC3339), serverID, path)
	return err
}

// DeleteProject removes a Manager project. It never touches the directory or any
// jcode session.
func (s *Store) DeleteProject(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM projects WHERE id = ?`, id)
	return err
}

// Preference reads a Manager preference.
func (s *Store) Preference(ctx context.Context, key string) (string, bool, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM preferences WHERE key = ?`, key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

// SetPreference writes a Manager preference.
func (s *Store) SetPreference(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO preferences (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// Preferences returns every preference as a JSON object.
func (s *Store) Preferences(ctx context.Context) (map[string]json.RawMessage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM preferences`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]json.RawMessage{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		if json.Valid([]byte(value)) {
			out[key] = json.RawMessage(value)
			continue
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		out[key] = encoded
	}
	return out, rows.Err()
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

/**
 * ClaudeSession is a Claude Code session this app started.
 *
 * Only the identity is kept. The conversation lives in the CLI's transcript on
 * disk, and duplicating it here would create a second version of the truth
 * that could disagree with the first.
 */
type ClaudeSession struct {
	SessionID  string
	WorkingDir string
	CreatedAt  time.Time
}

// RecordClaudeSession remembers a session so a restart can re-adopt it.
func (s *Store) RecordClaudeSession(sessionID, workingDir string, createdAt time.Time) error {
	if strings.TrimSpace(sessionID) == "" {
		return errors.New("session id is required")
	}
	_, err := s.db.Exec(
		`INSERT INTO claude_sessions (session_id, working_dir, created_at) VALUES (?, ?, ?)
		 ON CONFLICT(session_id) DO UPDATE SET working_dir = excluded.working_dir`,
		sessionID, workingDir, createdAt.UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("record claude session: %w", err)
	}
	return nil
}

// ListClaudeSessions returns every Claude Code session this app created.
func (s *Store) ListClaudeSessions() ([]ClaudeSession, error) {
	rows, err := s.db.Query(`SELECT session_id, working_dir, created_at FROM claude_sessions ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("list claude sessions: %w", err)
	}
	defer rows.Close()

	var out []ClaudeSession
	for rows.Next() {
		var session ClaudeSession
		var createdAt string
		if err := rows.Scan(&session.SessionID, &session.WorkingDir, &createdAt); err != nil {
			return nil, fmt.Errorf("scan claude session: %w", err)
		}
		session.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
		out = append(out, session)
	}
	return out, rows.Err()
}

/**
 * CodexSession is a Codex session this app started.
 *
 * ThreadID is the CLI's own id for the conversation, learned from the first
 * turn. Empty means the session has never run, so resuming it would mean
 * resuming a thread that does not exist.
 */
type CodexSession struct {
	SessionID  string
	WorkingDir string
	ThreadID   string
	CreatedAt  time.Time
}

// RecordCodexSession remembers a session so a restart can re-adopt it.
func (s *Store) RecordCodexSession(sessionID, workingDir, threadID string, createdAt time.Time) error {
	if strings.TrimSpace(sessionID) == "" {
		return errors.New("session id is required")
	}
	_, err := s.db.Exec(
		`INSERT INTO codex_sessions (session_id, working_dir, thread_id, created_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(session_id) DO UPDATE SET
		   working_dir = excluded.working_dir,
		   -- Never overwritten with an empty one: the id is learned after the
		   -- row is first written, and a later re-record that does not know it
		   -- yet must not erase what the first turn established.
		   thread_id = CASE WHEN excluded.thread_id = '' THEN codex_sessions.thread_id ELSE excluded.thread_id END`,
		sessionID, workingDir, threadID, createdAt.UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("record codex session: %w", err)
	}
	return nil
}

// ListCodexSessions returns every Codex session this app created.
func (s *Store) ListCodexSessions() ([]CodexSession, error) {
	rows, err := s.db.Query(`SELECT session_id, working_dir, thread_id, created_at FROM codex_sessions ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("list codex sessions: %w", err)
	}
	defer rows.Close()

	var out []CodexSession
	for rows.Next() {
		var session CodexSession
		var createdAt string
		if err := rows.Scan(&session.SessionID, &session.WorkingDir, &session.ThreadID, &createdAt); err != nil {
			return nil, fmt.Errorf("scan codex session: %w", err)
		}
		session.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
		out = append(out, session)
	}
	return out, rows.Err()
}

// ForgetCodexSession drops a session from the record.
func (s *Store) ForgetCodexSession(sessionID string) error {
	if _, err := s.db.Exec(`DELETE FROM codex_sessions WHERE session_id = ?`, sessionID); err != nil {
		return fmt.Errorf("forget codex session: %w", err)
	}
	return nil
}

// ForgetClaudeSession drops a session from the record.
func (s *Store) ForgetClaudeSession(sessionID string) error {
	if _, err := s.db.Exec(`DELETE FROM claude_sessions WHERE session_id = ?`, sessionID); err != nil {
		return fmt.Errorf("forget claude session: %w", err)
	}
	return nil
}
