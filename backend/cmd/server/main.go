// Command server runs the Work Manager backend: the Manager HTTP/WebSocket API,
// the harness integration, and the embedded web application.
//
// Closing the Manager never stops jcode. A bridge the Manager started is shut
// down; a bridge that was already running is left alone.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/bhargava/equal-work-manager/backend/internal/brand"
	"github.com/bhargava/equal-work-manager/backend/internal/dispatch"
	"github.com/bhargava/equal-work-manager/backend/internal/hubclient"
	"github.com/bhargava/equal-work-manager/backend/internal/mcp"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/api"
	"github.com/bhargava/equal-work-manager/backend/internal/appversion"
	"github.com/bhargava/equal-work-manager/backend/internal/authdb"
	"github.com/bhargava/equal-work-manager/backend/internal/events"
	"github.com/bhargava/equal-work-manager/backend/internal/harness"
	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/jcodeinstall"
	"github.com/bhargava/equal-work-manager/backend/internal/relay"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/speechsetup"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
	"github.com/bhargava/equal-work-manager/backend/internal/update"
	"github.com/bhargava/equal-work-manager/backend/internal/web"
	"github.com/bhargava/equal-work-manager/backend/internal/winpath"

	"github.com/bhargava/equal-work-manager/backend/internal/sandbox"
)

// version is overridden at build time with -ldflags "-X main.version=...".
var version = "0.1.0-dev"

func main() {
	// `equal-work-manager mcp`: a stdio MCP server for clients that start a
	// command (jcode, Codex, Claude Desktop). It relays to the running app's
	// /mcp with DISPATCH_MCP_TOKEN (Preferences → AI access).
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		endpoint := envOr("DISPATCH_MCP_URL", mcp.DefaultEndpoints)
		token := strings.TrimSpace(os.Getenv("DISPATCH_MCP_TOKEN"))
		// `mcp --agent`: the agent-sessions token from the keychain, so a
		// client's config (jcode's mcp.json) holds no secret.
		agentMode := token == "" && len(os.Args) > 2 && os.Args[2] == "--agent"
		if agentMode {
			if t, err := inbox.NewSecrets().Get("mcp:agents-token"); err == nil {
				token = t
			}
		}
		if token == "" {
			fmt.Fprintln(os.Stderr, "set DISPATCH_MCP_TOKEN to a token from Dispatch → Preferences → AI access")
			os.Exit(2)
		}
		// In --agent mode the token lives in the keychain and changes when the app
		// is restarted: look it up again when the app refuses the one held. A
		// token given in the environment is the person's own choice and is never
		// swapped for another client's.
		var refresh func() string
		if agentMode {
			refresh = func() string {
				t, _ := inbox.NewSecrets().Get("mcp:agents-token")
				return t
			}
		}
		if err := mcp.BridgeWith(context.Background(), endpoint, token, refresh, os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	var (
		addr = flag.String("addr", "127.0.0.1:7777", "listen address; loopback by default")

		// Client version policy. All empty by default, which gates nothing.
		appLatest         = flag.String("app-latest", "", "newest native app version; older clients are told an update exists")
		appMinRecommended = flag.String("app-min-recommended", "", "warn native apps older than this")
		appMinSupported   = flag.String("app-min-supported", "", "refuse native apps older than this")
		appDownloadURL    = flag.String("app-download-url", "", "where a new native app build comes from")
		dbPath            = flag.String("db", defaultDBPath(), "Manager metadata database path")
		socket            = flag.String("harness-socket", "", "harness API socket path (default: discovered)")
		binary            = flag.String("jcode", "jcode", "jcode binary")
		origins           = flag.String("origins", "", "extra allowed browser origins, comma separated")
		dev               = flag.Bool("dev", false, "verbose diagnostics and error details")
		// Requested by the desktop app, which starts this server itself for the
		// one person at the machine. Granted below only when the bound address
		// is loopback, so the flag alone cannot expose an open Manager.
		localTrust = flag.Bool("local-trust", false,
			"serve without authentication; honoured only on a loopback address")
		logJSON = flag.Bool("log-json", false, "emit structured JSON logs")
		useTLS  = flag.Bool("tls", false, "serve HTTPS with a self-signed certificate kept next to the database (phones need HTTPS for the microphone)")
	)
	flag.Parse()
	winpath.Refresh()

	level := slog.LevelInfo
	if *dev {
		level = slog.LevelDebug
	}
	var handler slog.Handler
	if *logJSON {
		handler = slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: level})
	} else {
		handler = slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})
	}
	log := slog.New(handler)
	slog.SetDefault(log)

	// Grouped rather than four more positional parameters: they are one
	// decision, and `run` already takes eight.
	policy := appversion.Policy{
		Latest:         *appLatest,
		MinSupported:   *appMinSupported,
		MinRecommended: *appMinRecommended,
		DownloadURL:    *appDownloadURL,
	}

	if err := run(log, *addr, *dbPath, *socket, *binary, *origins, *dev, *localTrust, *useTLS, policy); err != nil {
		log.Error("fatal", "error", err)
		os.Exit(1)
	}
}

/**
 * Where the Manager's own database lives.
 *
 * Still "jcode-manager" after the project was renamed to equal-work-manager,
 * deliberately. This directory holds every group, display name, tag and access
 * token a user has built up; renaming it would silently orphan all of that and
 * present an existing user with an empty Manager on their next launch. A
 * cosmetic rename is not worth anyone's data, and a migration is a larger and
 * riskier change than the rename that prompted it.
 */
func defaultDBPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(brand.DataDir(dir), "manager.db")
}

func run(log *slog.Logger, addr, dbPath, socketPath, binary, extraOrigins string, dev, localTrust, useTLS bool, appVersions appversion.Policy) error {
	/**
	 * Local trust is a request, not an instruction.
	 *
	 * The decision is taken from the address about to be bound rather than from
	 * the flag, so a launch script copied from a laptop to a shared machine, or
	 * a systemd unit someone edited, cannot serve an unauthenticated Manager to
	 * the network. Refusing is loud: silently ignoring the flag would leave
	 * someone believing they had disabled the login when they had not.
	 */
	if localTrust && !api.LoopbackOnly(addr) {
		return fmt.Errorf(
			"-local-trust needs a loopback address, but %s is reachable from the network; "+
				"remove the flag or bind 127.0.0.1", addr)
	}
	if localTrust {
		log.Warn("serving without authentication: loopback only, one machine, no password",
			"addr", addr)
	}

	/**
	 * The identity provider, from the environment.
	 *
	 * Checked before anything is opened or bound, because every failure it
	 * catches is a Manager that would otherwise start and be reachable by more
	 * people than intended. See sso.go for what each check is protecting.
	 */
	sso := ssoFromEnv()
	if err := checkSSOConfig(sso, addr, localTrust); err != nil {
		return err
	}
	if sso.Enabled() {
		log.Info("sign-in is Google only",
			"provider", sso.ProviderName(),
			"issuer", sso.Issuer,
			"allowedDomains", strings.Join(sso.AllowedDomains, ","),
			"allowedEmails", len(sso.AllowedEmails),
			"allowlistDatabase", sso.AllowlistDB,
			"callback", sso.RedirectURL)
	}
	var signIns *authdb.DB
	if sso.Enabled() && sso.AllowlistDB {
		db, err := authdb.Open(os.Getenv("SWITCHBOARD_DATABASE_URL"), sso.AllowedEmails)
		if err != nil {
			return err
		}
		defer db.Close()
		signIns = db
		go func() {
			if err := db.Init(context.Background()); err != nil {
				log.Warn("sign-in database is not reachable; sign-ins fail closed until it is", "error", err)
			}
		}()
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}
	db, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	log.Info("opened manager database", "path", dbPath)

	// Message content encrypted at rest (Inbox v2 A1), desktop only: the
	// key is made once and kept in the keychain; content written before
	// is sealed in place on the first start.
	// JCM_NO_CONTENT_SEALING: tests and rigs only (a throwaway home has no keychain).
	if localTrust && os.Getenv("JCM_NO_CONTENT_SEALING") == "" {
		if err := enableContentSealing(context.Background(), db, log); err != nil {
			log.Warn("content encryption not enabled", "error", err)
		}
	}
	// The hosted Manager's shared Inbox (team sources such as Freshdesk):
	// on only with a content key from the environment, never a flag (ps).
	sharedInbox := false
	if !localTrust {
		if on, err := enableServerSealing(context.Background(), db, log); err != nil {
			log.Warn("shared inbox off", "error", err)
		} else {
			sharedInbox = on
		}
	}

	bus := events.NewBus()
	/**
	 * The bridge runs confined to the workspaces tree.
	 *
	 * Only off loopback. On a laptop the Manager and the person are the same
	 * user, the isolation protects nothing, and it would break the ordinary
	 * case of working on a checkout that lives outside a workspace. On a
	 * shared server it is the difference between an agent that can read
	 * ~/.ssh and one that cannot. See ADR 012.
	 */
	sandboxTree := ""
	if !localTrust {
		sandboxTree = api.WorkspaceParent()
		if ok, why := sandbox.Available(); !ok {
			/**
			 * Said out loud, not silently skipped.
			 *
			 * A boundary that turns itself off when unsupported is the failure
			 * this is meant to prevent: it would be described as present and
			 * not be. Refusing to start would be worse — the Manager is useful
			 * without it — so it warns in terms that name what is lost.
			 */
			log.Warn("agents are NOT sandboxed: they can read this user's whole home directory",
				"reason", why,
				"fix", "install bubblewrap and enable unprivileged user namespaces")
			sandboxTree = ""
		} else {
			log.Info("agents are confined to the workspaces tree", "tree", sandboxTree)
		}
	}

	sup := harness.NewSupervisor(harness.SupervisorOptions{
		SocketPath:  socketPath,
		Binary:      binary,
		Logger:      log,
		SandboxTree: sandboxTree,
	})
	svc := sessions.NewService(sup, bus, log)

	// Windows: jcode is not on the machine until someone puts it there, and a copy downloaded by hand sits in
	// Downloads, on no PATH. So the app fetches its own into its own folder (internal/jcodeinstall), in the
	// background so the window opens at once, then connects. Nothing happens on macOS or Linux.
	if runtime.GOOS == "windows" && !jcodeinstall.Installed() {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
			defer cancel()
			if path, err := jcodeinstall.Install(ctx, func(m string) { log.Info("jcode setup: " + m) }); err != nil {
				log.Error("could not download jcode", "error", err)
			} else {
				log.Info("jcode downloaded", "path", path)
				winpath.Refresh()
				if err := svc.Reconnect(ctx); err != nil {
					log.Warn("jcode downloaded but did not connect", "error", err)
				}
			}
		}()
	}

	startCtx, cancelStart := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancelStart()

	// A missing jcode is a first-class, actionable state rather than a crash:
	// the UI must be able to explain it.
	//
	// Which means not exiting here. The onboarding screen that explains a missing
	// jcode is served by this process, so exiting made the one state the UI most
	// needed to show the one state it could never reach. The session endpoints
	// already answer JCODE_NOT_INSTALLED and SERVER_CONNECTION_FAILED on their
	// own, and /api/v1/jcode/recheck reconnects once the user has installed it.
	if err := svc.Start(startCtx); err != nil {
		if errors.Is(err, harness.ErrJcodeNotInstalled) {
			log.Error("jcode is not installed or not on PATH; install jcode, then use the Manager's onboarding screen to recheck")
		} else {
			log.Error("could not connect to jcode; serving the Manager anyway", "error", err)
		}
	} else {
		info := svc.ServerInfo()
		log.Info("connected to jcode",
			"server", info.Server,
			"jcodeVersion", info.JcodeVersion,
			"socket", info.SocketPath,
			"bridgeOwned", info.BridgeOwned,
			"capabilities", strings.Join(info.Capabilities, ","))
	}

	apiServer := &api.Server{
		Sessions: svc,
		Store:    db,
		Bus:      bus,
		Log:      log,
		Version:  version,
		/**
		 * Which app builds this server serves.
		 *
		 * Read from flags so a deployment can tighten the floor without a
		 * rebuild, and left empty by default: a Manager nobody has configured
		 * must not decide that every client is too old to run.
		 */
		AppVersions:    appVersions,
		DevMode:        dev,
		AllowedOrigins: allowedOrigins(addr, extraOrigins),
		// Already checked against the bound address above: by here it is a
		// decision, not a request.
		LocalTrust: localTrust,
		SSO:        sso,
	}
	if signIns != nil {
		apiServer.SignIns = signIns
	}
	if useTLS {
		apiServer.AllowedOrigins = withHTTPS(apiServer.AllowedOrigins)
	}
	if !localTrust {
		// The hub (api/hub.go): releases kept next to the database, and published with a key from the environment, never a flag.
		apiServer.HubDir = filepath.Join(filepath.Dir(dbPath), "hub")
		apiServer.HubPublishKey = strings.TrimSpace(os.Getenv("JCM_HUB_PUBLISH_KEY"))
	}
	if localTrust {
		// A readable copy of the pet's memory in ~/.dispatch/pet/MEMORY.md, kept current on every change.
		apiServer.MirrorPetMemory()
	}

	// The stored reply style, applied before the first request. Left until a
	// setting is next saved, the toggle would read as on while the agent
	// ignored it, which is worse than not persisting it at all.
	apiServer.LoadReplyStyle(context.Background())

	assets, err := web.Handler()
	if err != nil {
		// A backend without a UI is still useful over the API, so this is a
		// warning rather than a failure.
		log.Warn("web assets are not embedded; serving API only", "error", err)
	}

	// Pending tasks: read the runtimes' todo lists and pending pages in the
	// background, so "Needs you" is right without anyone opening the app.
	taskCtx, stopTasks := context.WithCancel(context.Background())
	defer stopTasks()
	apiServer.StartTaskSync(taskCtx)
	// Scheduled prompts (A1), desktop only.
	apiServer.StartSchedules(taskCtx)
	// Sleep: nightly tidy-up of stale tasks and the pet's one-shot sessions, desktop only.
	apiServer.StartSleep(taskCtx)
	// Views whose schedule says they refresh by themselves (daily, weekly, monthly), desktop only.
	apiServer.StartViews(taskCtx)
	// The pet's morning briefing (09:00 by default), desktop only.
	apiServer.StartPetBriefings(taskCtx)
	// The pet notices when an agent asks you something.
	apiServer.StartPetAsks(taskCtx)
	// Inbox: only in the single-user desktop app (answer to the Inbox
	// scoping question "just me"): its accounts and keychain are yours.
	if localTrust {
		apiServer.Inbox = inbox.NewService(db, log)
		// Which organisations and Workspace domain to offer at Connect: from
		// the user's config, never compiled in (the binary ships in the app).
		if home, err := os.UserHomeDir(); err == nil {
			inbox.LoadConnectorConfig(filepath.Join(home, ".config", "work-manager", "connectors.json"))
		}
		apiServer.Inbox.OAuth.After = "http://" + addr + "/inbox"
		configureInboxGoogle(apiServer.Inbox.OAuth)
		// From the Mac app: back to the app, not to a browser tab.
		if appBundle() != "" {
			apiServer.Inbox.OAuth.AppLink = "dispatch://inbox"
		}
		// Triage new items after each sync, so the Inbox is read before you open it.
		apiServer.TriageInBackground(taskCtx)
		apiServer.Inbox.Start(taskCtx)
		// The pet notices a new draft left after an agent finished (needs the inbox, so after it).
		apiServer.StartPetDrafts(taskCtx)
		apiServer.StartRoutines(taskCtx)
		// Self-update (M2), like equal-focus's: only when running from the
		// installed .app, which it can replace.
		// The hub (manager.dev.equal.in) is the only place updates and the sign-in apps' setup file come from: no GitHub, gh or git.
		// The person signs in once at first open; the setup file is then pulled by itself, now and every few hours.
		hub := &hubclient.Client{Secrets: apiServer.Inbox.Secrets, Version: version, Log: log,
			OnConfig: func() {
				if home, err := os.UserHomeDir(); err == nil {
					inbox.LoadConnectorConfig(filepath.Join(home, ".config", "work-manager", "connectors.json"))
				}
			}}
		apiServer.HubClient = hub
		apiServer.Updater = &update.Updater{Current: version, AppPath: appBundle(), Hub: hub, SignedIn: func() bool { return hub.Token() != "" }}
		if runtime.GOOS == "windows" {
			// The Windows installer is a public download (nothing to sign in to), so its update list is public too, beside it.
			// The package is still checked against the built-in key before anything runs, so a public address is safe.
			apiServer.Updater.ManifestURL = "https://manager.dev.equal.in/get/latest-windows.json"
		}
		apiServer.Updater.Start(taskCtx)
		go hub.Run(taskCtx, 4*time.Hour)
		// Agent sessions (Claude Code, Codex) get Dispatch's tools, read-only
		// until the person raises it in Preferences → AI access.
		if os.Getenv("JCM_NO_CONTENT_SEALING") != "" {
			// A rig with a throwaway home: no keychain, so agents get no MCP wiring.
		} else if err := apiServer.EnableAgentMCP(taskCtx, apiServer.Inbox.Secrets, addr); err != nil {
			log.Warn("mcp: agent sessions not connected", "error", err)
		}
		// The pet (the assistant) looks things up anywhere in the app with
		// the read tools, as its own client ("Dispatch pet").
		if os.Getenv("JCM_NO_CONTENT_SEALING") != "" {
			// Rig: no keychain.
		} else if err := apiServer.EnableAssistantMCP(taskCtx, apiServer.Inbox.Secrets, addr); err != nil {
			log.Warn("mcp: the pet has no read tools", "error", err)
		}
		// Dispatch workspace sign-in (ADR 014): only when the user's config
		// names a pool. Re-checked every 10 minutes, so a member the owner
		// removes is signed out soon after.
		if home, err := os.UserHomeDir(); err == nil {
			if cfg := dispatch.LoadConfig(filepath.Join(home, ".config", "work-manager", "dispatch.json")); cfg.Enabled() {
				apiServer.Dispatch = &dispatch.Service{Config: cfg, Secrets: apiServer.Inbox.Secrets, Log: log}
				go apiServer.Dispatch.Run(taskCtx, 10*time.Minute)
			}
		}
	}
	serverInbox := !localTrust && strings.TrimSpace(os.Getenv("SWITCHBOARD_SERVER_INBOX")) == "1"
	if serverInbox && !sharedInbox {
		log.Error("SWITCHBOARD_SERVER_INBOX=1 but " + contentKeyEnv + " is missing or invalid; the inbox stays off")
	}
	if serverInbox && sharedInbox {
		// Off here: hub client and self-updater (Mac .app), local whisper speech.
		apiServer.Inbox = inbox.NewServerService(db, log)
		configureInboxGoogle(apiServer.Inbox.OAuth)
		seedDemoInbox(db, log)
		apiServer.TriageInBackground(taskCtx)
		apiServer.Inbox.Start(taskCtx)
		// Started earlier, before the inbox existed, so they declined; now they run.
		apiServer.StartPetBriefings(taskCtx)
		apiServer.StartPetAsks(taskCtx)
		apiServer.StartPetDrafts(taskCtx)
		apiServer.StartRoutines(taskCtx)
		// /mcp tokens are per client, not per user: only super_admin sessions get the wiring.
		apiServer.RestrictMCPToSuperAdmins()
		if err := apiServer.EnableAgentMCP(taskCtx, apiServer.Inbox.Secrets, addr); err != nil {
			log.Warn("mcp: agent sessions not connected", "error", err)
		}
		if err := apiServer.EnableAssistantMCP(taskCtx, apiServer.Inbox.Secrets, addr); err != nil {
			log.Warn("mcp: the pet has no read tools", "error", err)
		}
		log.Info("admin-only server inbox on", "sources", inbox.ServerSources)
	} else if sharedInbox {
		// Team sources only, keys sealed in the database. Signed-in people
		// read and answer; administrators connect (api.sharedAdminRoutes).
		apiServer.Inbox = inbox.NewSharedService(db, log)
		apiServer.TriageInBackground(taskCtx)
		apiServer.Inbox.Start(taskCtx)
		log.Info("shared inbox on", "sources", inbox.SharedSources)
	}
	// The hosted Manager can also be a relay for phones (internal/relay):
	// on only with an access key from the environment, never a flag (ps).
	if key := strings.TrimSpace(os.Getenv("JCM_RELAY_KEY")); key != "" && !localTrust {
		apiServer.Relay = &relay.Hub{Key: key, Log: log}
		log.Info("phone relay on")
	}
	if a := strings.TrimSpace(os.Getenv("JCM_PHONE_ADDR")); a != "" {
		api.PhoneAddr = a
	}
	// Dictation (desktop app only): the engine in the app bundle, the model
	// and ffmpeg fetched at first run, all kept under the app's own folder.
	// Started at launch when the person has not turned it off, so dictation
	// works from the first minute; the onboarding screen shows progress.
	if localTrust {
		if cfg, err := os.UserConfigDir(); err == nil {
			home, _ := os.UserHomeDir()
			// The port the speech proxy already uses (JCODE_MANAGER_SPEECH_URL).
			speechAddr := ""
			if u := strings.TrimSpace(os.Getenv("JCODE_MANAGER_SPEECH_URL")); u != "" {
				speechAddr = strings.TrimPrefix(strings.TrimPrefix(strings.TrimRight(u, "/"), "http://"), "https://")
			}
			apiServer.Speech = &speechsetup.Manager{
				Addr:        speechAddr,
				Dir:         filepath.Join(cfg, brand.Name, "speech"),
				Log:         log,
				ReuseModels: []string{filepath.Join(home, ".voicemode", "services", "whisper", "models")},
			}
			apiServer.SetSpeechContext(taskCtx)
			if os.Getenv("JCM_NO_SPEECH_SETUP") == "" {
				apiServer.Speech.Ensure(taskCtx)
			}
			defer apiServer.Speech.Stop()
		}
	}
	handler := apiServer.Routes(assets)
	// Paired phones (mobile app) reach the desktop again after a restart.
	if localTrust {
		marker := filepath.Join(filepath.Dir(dbPath), "phone-access-off")
		apiServer.ResumePhoneAccess(context.Background(), marker)
	}
	httpServer := &http.Server{
		Addr:    addr,
		Handler: handler,
		// No global write timeout: WebSocket connections are long-lived by
		// design, and a long model turn must not look like a network failure.
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	// The allowlist is logged because a 403 about origins is otherwise
	// undiagnosable: the message names the origin that was refused but not the
	// ones that would have worked, and the list is derived from the machine's
	// own interfaces rather than written down anywhere.
	log.Info("jcode manager listening",
		"addr", listener.Addr().String(),
		"version", version,
		"allowedOrigins", strings.Join(apiServer.AllowedOrigins, " "))

	if count, err := db.UserCount(context.Background()); err == nil && count == 0 {
		log.Info("no accounts yet: open the Manager in a browser to create the first administrator")
	}

	errCh := make(chan error, 1)
	go func() {
		serve := func() error { return httpServer.Serve(listener) }
		if useTLS {
			cert, key, err := selfSignedCert(filepath.Dir(dbPath))
			if err != nil {
				errCh <- fmt.Errorf("tls certificate: %w", err)
				return
			}
			serve = func() error { return httpServer.ServeTLS(listener, cert, key) }
		}
		if err := serve(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	// The desktop app starts this server as its child and stops it when it quits.
	// If the app is killed without cleanup (a crash, a force quit), the child is
	// left running with launchd as its parent: a second server, holding memory
	// and a port, that nothing will ever use. So the desktop server watches for
	// its parent going away and shuts itself down. Only in local-trust mode, and
	// only when it was started by something (a shell or the app), never when it
	// was already an orphan at launch (a service manager).
	if localTrust {
		if parent := os.Getppid(); parent > 1 {
			go func() {
				t := time.NewTicker(3 * time.Second)
				defer t.Stop()
				for range t.C {
					if os.Getppid() != parent {
						log.Info("the app that started this server is gone; shutting down", "parent", parent)
						stop <- syscall.SIGTERM
						return
					}
				}
			}()
		}
	}

	select {
	case err := <-errCh:
		return err
	case sig := <-stop:
		log.Info("shutting down", "signal", sig.String())
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Warn("http shutdown", "error", err)
	}
	// Terminals are this process's children and cannot outlive it usefully.
	apiServer.ShutdownTerminals()
	// Releases watchers and connections, and stops the bridge only if we started
	// it. jcode sessions keep running either way.
	svc.Shutdown()
	log.Info("stopped; jcode sessions were left running")
	return nil
}

// allowedOrigins builds the CORS/WebSocket allowlist. Same-origin serving is the
// default, so this mostly needs the local address and any dev server.
//
// The packaged apps are not listed here. Their origins are fixed properties of
// the platform rather than deployment configuration, so they live in
// api.AppOrigins and are always allowed.
func allowedOrigins(addr, extra string) []string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		host, port = "127.0.0.1", "7777"
	}
	wildcard := host == "" || host == "0.0.0.0" || host == "::"
	if wildcard {
		host = "127.0.0.1"
	}

	origins := []string{
		fmt.Sprintf("http://%s:%s", host, port),
		fmt.Sprintf("http://127.0.0.1:%s", port),
		fmt.Sprintf("http://localhost:%s", port),
		// The Vite dev server during development.
		"http://127.0.0.1:5173",
		"http://localhost:5173",
	}

	// Binding to a wildcard is how the Manager is reached from a phone, and it
	// used to half-work: the address was rewritten to loopback here, so a page
	// loaded from http://192.168.1.20:7777 was served happily but every write
	// was refused. Same-origin GETs carry no Origin header and looked fine,
	// while a same-origin POST does carry one, so signing in failed with a 403
	// about origins on a page that had loaded correctly.
	//
	// Asking for a wildcard is already the decision to be reachable from the
	// network, so the interfaces that decision exposes are added to the list.
	// Nothing new is reachable: these are addresses the listener is answering on
	// regardless.
	if wildcard {
		for _, ip := range localAddresses() {
			origins = append(origins, fmt.Sprintf("http://%s", net.JoinHostPort(ip, port)))
		}
	}

	for _, origin := range strings.Split(extra, ",") {
		origin = strings.TrimSpace(origin)
		if origin != "" {
			origins = append(origins, origin)
		}
	}
	return origins
}

// localAddresses returns this machine's non-loopback unicast IPs.
//
// Failure is not fatal: an empty list means the allowlist keeps only loopback,
// which is the behaviour that existed before and is still correct for the
// default binding.
func localAddresses() []string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []string
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok || ipNet.IP.IsLoopback() || !ipNet.IP.IsGlobalUnicast() {
			continue
		}
		out = append(out, ipNet.IP.String())
	}
	return out
}

// appBundle is the .app this server runs from (Contents/MacOS/<binary>), or
// "" when it is not in one (development).
func appBundle() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if runtime.GOOS == "windows" {
		// The installed app: this server is in <install folder>\binaries\ and the app's own program is one level up. Run from
		// anywhere else (a build folder), it only checks and never replaces itself.
		install := filepath.Dir(filepath.Dir(exe))
		if _, statErr := os.Stat(filepath.Join(install, "equal-work-manager-app.exe")); statErr == nil {
			return install
		}
		return ""
	}
	exe, _ = filepath.EvalSymlinks(exe)
	macos := filepath.Dir(exe)
	contents := filepath.Dir(macos)
	app := filepath.Dir(contents)
	if filepath.Base(macos) == "MacOS" && filepath.Base(contents) == "Contents" && strings.HasSuffix(app, ".app") {
		return app
	}
	return ""
}
