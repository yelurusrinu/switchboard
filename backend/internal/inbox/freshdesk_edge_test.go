package inbox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Rate limiting says when to try again; paging reads past 100 and marks a
// capped read incomplete (so missing tickets are not taken as resolved).
func TestFreshdeskRateLimitAndPaging(t *testing.T) {
	pages := 0
	limited := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/agents/me":
			if limited {
				w.Header().Set("Retry-After", "42")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			_, _ = w.Write([]byte(`{"id":1}`))
		case "/tickets":
			pages++
			var batch []map[string]any
			for i := 0; i < 100; i++ {
				batch = append(batch, map[string]any{"id": pages*1000 + i, "subject": "s", "status": 2, "priority": 2,
					"created_at": "2026-10-10T10:00:00Z", "updated_at": "2026-10-10T10:00:00Z"})
			}
			_ = json.NewEncoder(w).Encode(batch)
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer srv.Close()
	SetFreshdeskBaseForTest(srv.URL)
	defer SetFreshdeskBaseForTest("")
	f := &Freshdesk{Domain: "acme.freshdesk.com", Key: func() (string, error) { return "k", nil }}
	if _, _, _, err := f.WhoAmI(context.Background()); err == nil || !strings.Contains(err.Error(), "42") {
		t.Fatalf("rate limit: %v", err)
	}
	limited = false
	items, complete, err := f.Fetch(context.Background())
	if err != nil || len(items) != 500 || complete || pages != 5 {
		t.Fatalf("paging: %d items complete=%v pages=%d err=%v", len(items), complete, pages, err)
	}
	seen := map[string]bool{}
	for _, it := range items {
		if seen[it.ID] {
			t.Fatalf("duplicate %s", it.ID)
		}
		seen[it.ID] = true
	}
}

// A helpdesk that is down fails the sync with a reason, not a panic.
func TestFreshdeskUnreachable(t *testing.T) {
	SetFreshdeskBaseForTest("http://127.0.0.1:1")
	defer SetFreshdeskBaseForTest("")
	f := &Freshdesk{Domain: "acme.freshdesk.com", Key: func() (string, error) { return "k", nil }}
	if _, _, err := f.Fetch(context.Background()); err == nil {
		t.Fatal("no error from an unreachable helpdesk")
	}
	none := &Freshdesk{Domain: "acme.freshdesk.com", Key: func() (string, error) { return "", fmt.Errorf("none") }}
	if _, _, err := none.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("no key: %v", err)
	}
	if _, _, err := freshdeskTicketID("freshdesk-12;rm"); err == nil {
		t.Fatal("a non-numeric ticket id was accepted")
	}
}

// The reader's text: paragraphs kept, the quoted thread cut (from the user's
// real ticket, which arrived as one long line with every earlier mail in it).
func TestFreshdeskTextReadsLikeAMessage(t *testing.T) {
	html := `<div>Dear HR Team,<br><br>I have not received my Degree Certificate from the university yet. Kindly guide me on what I should do.<br><br>Regards,<br>Pramoth Mandal</div>` +
		`<div class="freshdesk_quote"><blockquote class="freshdesk_quote">On Mon, Oct 12, 2026, 5:02 PM Equal Support &lt;support@equal.in&gt; wrote:<br>Hi Pramoth</blockquote></div>`
	got := freshdeskText(html, "")
	want := "Dear HR Team,\n\nI have not received my Degree Certificate from the university yet. Kindly guide me on what I should do.\n\nRegards,\nPramoth Mandal"
	if got != want {
		t.Fatalf("html:\n%q\nwant\n%q", got, want)
	}
	// Plain text only, quote inline (as body_text gives it).
	plain := "Dear HR Team, I have not received it.  Regards,  Pramoth Mandal        On Mon, Oct 12, 2026, 5:02 PM Equal Support <support@equal.in> wrote:  Hi Pramoth"
	if got := freshdeskText("", plain); got != "Dear HR Team, I have not received it.  Regards,  Pramoth Mandal" {
		t.Fatalf("plain: %q", got)
	}
	// "On Sun, 11 Oct at 10:46 AM, X wrote:" (Gmail mobile) on its own line.
	if got := freshdeskText("<p>Uploaded.</p><p>On Sun, 11 Oct at 10:46 AM, Pramoth &lt;p@x.com&gt; wrote:</p><p>old</p>", ""); got != "Uploaded." {
		t.Fatalf("own line: %q", got)
	}
	// A message that is only a quote keeps its text rather than going blank.
	if got := freshdeskText(`<blockquote>only quoted</blockquote>`, ""); got != "only quoted" {
		t.Fatalf("only quote: %q", got)
	}
}
