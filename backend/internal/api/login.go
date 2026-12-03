package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/creack/pty"
)

/*
 * Signing a provider in from the browser.
 *
 * The setup screen used to say "Run `jcode login claude` in a terminal, then
 * recheck above". On a laptop that is a small ask. On a server it is an SSH
 * session for a step the Manager could carry, and it is the last thing on the
 * setup screen that cannot be finished from a browser.
 *
 * It looked unautomatable because the sign-in is an OAuth flow that wants a
 * browser, and the Manager's browser is not the CLI's. jcode already solved
 * that for scripts:
 *
 *   jcode login <provider> --print-auth-url --no-browser
 *       prints the authorize URL and persists pending state under
 *       ~/.jcode/pending-login/<provider>.json
 *
 *   jcode login --provider <p> --callback-url '<url>'   (or --auth-code)
 *       completes it later, from anywhere
 *
 * So the two halves map onto two endpoints: one starts the flow and hands the
 * URL to the browser that is already open, the other takes back whatever the
 * provider redirected to. Nobody has to touch a terminal, and the credential
 * still ends up where jcode keeps it rather than anywhere the Manager can see.
 *
 * The same rules as install.go apply, for the same reasons: the provider is
 * chosen from a fixed list, MANAGE_SERVER only, and nothing from the request
 * is interpolated into a command.
 */

// loginTimeout bounds each half of the flow. Both are quick -- one prints a
// URL, the other exchanges a code -- so a minute is generous and still stops a
// hung CLI from holding a request open.
const loginTimeout = 60 * time.Second

/*
 * loginProviders is the set that can be signed in this way.
 *
 * jcode's own list is far longer, but most of those take a plain API key,
 * which the Manager already handles through /jcode/providers/{id}/api-key.
 * These are the subscription sign-ins that needed a terminal, which is the
 * gap being closed. Keeping the list short and explicit is also what keeps the
 * request from reaching a shell.
 */
var loginProviders = map[string]string{
	"claude": "Claude",
	"openai": "OpenAI",
}

/*
 * handleStartProviderLogin begins a sign-in and returns the URL to visit.
 *
 * The pending state jcode writes is what makes this work across two requests:
 * the browser can take as long as it likes, and the completion call finds the
 * flow waiting.
 */
func (s *Server) handleStartProviderLogin(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	label, ok := loginProviders[provider]
	if !ok {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput,
			"That provider does not use a browser sign-in. Providers that take an API key are set up with a key instead.", nil)
		return
	}
	if _, err := exec.LookPath(jcodeCommand()); err != nil {
		s.fail(w, r, http.StatusPreconditionFailed, sessions.CodeJcodeNotInstalled,
			"jcode is not installed, so there is nothing to sign in to yet.", err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), loginTimeout)
	defer cancel()

	// --no-browser matters as much as --print-auth-url: without it the CLI
	// tries to open a browser on the server, which on a headless box either
	// fails or, worse, succeeds into nothing.
	cmd := exec.CommandContext(ctx, jcodeCommand(), "login", provider, "--print-auth-url", "--no-browser")
	out, err := cmd.CombinedOutput()
	text := string(out)

	url := firstAuthURL(text)
	if url == "" {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			s.fail(w, r, http.StatusGatewayTimeout, sessions.CodeTimeout,
				"jcode did not return a sign-in link in time.", ctx.Err())
			return
		}
		s.Log.Warn("could not start provider login", "provider", provider, "error", err)
		s.fail(w, r, http.StatusBadGateway, sessions.CodeUnknown,
			fmt.Sprintf("jcode did not return a sign-in link for %s.", label), errors.New(tailLines(text, 5)))
		return
	}

	s.Log.Info("started provider login", "provider", provider)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"provider": provider,
		"label":    label,
		"authUrl":  url,
	})
}

/*
 * handleCompleteProviderLogin finishes a flow the browser has been through.
 *
 * Takes whatever the provider redirected to, which is either a full callback
 * URL or a bare code depending on how the person got it back. Both are handed
 * to jcode as a single argument, never through a shell, so a paste containing
 * an ampersand or a quote is data rather than syntax.
 */
func (s *Server) handleCompleteProviderLogin(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	label, ok := loginProviders[provider]
	if !ok {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput,
			"That provider does not use a browser sign-in.", nil)
		return
	}

	var body struct {
		// Either. A person copying from the address bar has the whole URL; one
		// reading a code off the page has just the code.
		CallbackURL string `json:"callbackUrl"`
		AuthCode    string `json:"authCode"`
	}
	if !s.decode(w, r, &body) {
		return
	}

	callback := strings.TrimSpace(body.CallbackURL)
	code := strings.TrimSpace(body.AuthCode)
	if callback == "" && code == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"Paste the address you were redirected to, or the code shown on the page.", nil)
		return
	}

	// A pasted URL is the common case and also the more specific one, so it
	// wins when somehow both arrive.
	arg, flag := code, "--auth-code"
	if callback != "" {
		arg, flag = callback, "--callback-url"
	}

	ctx, cancel := context.WithTimeout(r.Context(), loginTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, jcodeCommand(), "login", "--provider", provider, flag, arg)
	out, err := cmd.CombinedOutput()

	if err != nil {
		s.Log.Warn("provider login did not complete", "provider", provider, "error", err)
		s.writeJSON(w, http.StatusOK, map[string]any{
			"provider": provider,
			"signedIn": false,
			"error":    fmt.Sprintf("%s did not accept that. It may have expired, in which case start again.", label),
			"log":      tailLines(string(out), 20),
		})
		return
	}

	s.Log.Info("provider signed in", "provider", provider)
	s.writeJSON(w, http.StatusOK, map[string]any{"provider": provider, "signedIn": true})
}

/*
 * handleLocalProviderLogin: one button, on the machine the person is sitting at.
 *
 * When the Manager runs on this Mac (LocalTrust), `jcode login <provider>`
 * does the whole thing itself: it opens the default browser on the sign-in
 * page, listens on localhost for the redirect, and stores the credential. So
 * the button starts it in the background and answers at once; the page then
 * watches /jcode/auth until the provider shows as signed in.
 *
 * On a server (no LocalTrust) a browser opened there is on the wrong machine,
 * so this refuses and the page uses the link-and-paste flow above.
 */
var localLogins sync.Map // provider -> *exec.Cmd still running

func (s *Server) handleLocalProviderLogin(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	label, ok := loginProviders[provider]
	if !ok {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "That provider does not use a browser sign-in.", nil)
		return
	}
	if !s.LocalTrust {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, "This Manager is not on your computer: use the sign-in link instead.", nil)
		return
	}
	if _, err := exec.LookPath(jcodeCommand()); err != nil {
		s.fail(w, r, http.StatusPreconditionFailed, sessions.CodeJcodeNotInstalled, "jcode is not installed yet.", err)
		return
	}
	// A second press while one is waiting: the browser is already open.
	if _, busy := localLogins.Load(provider); busy {
		s.writeJSON(w, http.StatusAccepted, map[string]any{"provider": provider, "label": label, "started": true, "already": true})
		return
	}
	// Five minutes to sign in, then it gives up (the button can be pressed again).
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Minute)
	cmd := exec.CommandContext(ctx, jcodeCommand(), "login", provider, "--no-update")
	// On a terminal. Without one jcode decides it is in a "manual-safe" place (a script, a server), prints the link and
	// exits WITHOUT opening the browser, so the button did nothing the person could see. A pseudo-terminal is what a
	// person typing the command has, and then jcode opens the browser and waits for the redirect on localhost.
	tty, err := pty.Start(cmd)
	if err != nil {
		cancel()
		s.fail(w, r, http.StatusBadGateway, sessions.CodeUnknown, "Could not start the "+label+" sign-in.", err)
		return
	}
	localLogins.Store(provider, cmd)
	go func() {
		defer cancel()
		// Its output must be read or it blocks once the terminal buffer is full.
		go func() { _, _ = io.Copy(io.Discard, tty) }()
		err := cmd.Wait()
		_ = tty.Close()
		localLogins.Delete(provider)
		s.Log.Info("local provider login finished", "provider", provider, "error", err)
	}()
	s.Log.Info("started local provider login", "provider", provider)
	s.writeJSON(w, http.StatusAccepted, map[string]any{"provider": provider, "label": label, "started": true})
}

/*
 * firstAuthURL picks the authorize link out of jcode's output.
 *
 * The command prints the URL on its own line and then several lines of
 * explanation, a QR code, and an expiry -- so this takes the first https line
 * rather than assuming the URL is alone or that it is last. Returning "" when
 * there is no link is what lets the caller report a real failure instead of
 * handing the browser an empty address.
 */
func firstAuthURL(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "https://") && !strings.ContainsAny(line, " \t") {
			return line
		}
	}
	return ""
}
