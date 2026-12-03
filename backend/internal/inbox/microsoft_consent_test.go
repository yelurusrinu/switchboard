package inbox

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// An organisation that needs an admin to approve a permission refuses the
// sign-in; Dispatch asks again for the basics in the same tab instead of
// failing, and only once.
func TestMicrosoftSignInFallsBackWhenAdminApprovalIsNeeded(t *testing.T) {
	for _, s := range microsoftSignInScopes {
		if s == "Chat.ReadWrite" {
			t.Fatal("sign-in must not ask for Chat.ReadWrite (needs admin approval in many organisations)")
		}
	}
	o := &OAuth{}
	p := &pendingConnect{source: "microsoft", conn: "microsoft", state: "st", result: make(chan error, 1)}
	creds := Credentials{ClientID: "cid"}
	refused := "/api/oauth/microsoft/callback?state=st&error=consent_required&error_description=" + url.QueryEscape("AADSTS65001: The user or administrator has not consented to use the application")

	w := httptest.NewRecorder()
	o.handleCallback(w, httptest.NewRequest(http.MethodGet, refused, nil), p, creds)
	if w.Code != http.StatusFound {
		t.Fatalf("want a redirect to ask again, got %d %s", w.Code, w.Body.String())
	}
	loc := w.Header().Get("Location")
	scope, _ := url.ParseQuery(loc[strings.Index(loc, "?")+1:])
	got := scope.Get("scope")
	if !strings.Contains(got, "Mail.Read") || strings.Contains(got, "Mail.ReadWrite") || strings.Contains(got, "ChatMessage.Send") {
		t.Fatalf("fallback should ask the basics only: %q", got)
	}
	if !p.fellBack || len(p.scopes) != len(microsoftFallbackScopes) {
		t.Fatal("the exchange must use the fallback scopes")
	}

	// Refused again: it stops, and says what an admin can do.
	w = httptest.NewRecorder()
	o.handleCallback(w, httptest.NewRequest(http.MethodGet, refused, nil), p, creds)
	if w.Code == http.StatusFound || !strings.Contains(w.Body.String(), "Grant admin consent") {
		t.Fatalf("second refusal should explain, got %d %s", w.Code, w.Body.String())
	}
}

// Creating an invite needs Calendars.ReadWrite: asked at sign-in, tried first on refresh, and never the only thing an account
// refreshes with (an account that has not consented to it keeps its draft and Teams permissions).
func TestCalendarWriteScopesAreAskedAtConnect(t *testing.T) {
	has := func(list []string, s string) bool {
		for _, x := range list {
			if x == s {
				return true
			}
		}
		return false
	}
	if !has(microsoftSignInScopes, "Calendars.ReadWrite") || !has(microsoftSignInScopes, "Mail.ReadWrite") || !has(microsoftSignInScopes, "ChatMessage.Send") {
		t.Fatalf("sign-in must ask for calendar write and keep the others: %v", microsoftSignInScopes)
	}
	if has(microsoftPreviousScopes, "Calendars.ReadWrite") || has(microsoftFallbackScopes, "Calendars.ReadWrite") {
		t.Fatal("the fallbacks must not need calendar write, or an account that never consented stops refreshing")
	}
	found := false
	for _, s := range gmailScopes {
		found = found || s == "https://www.googleapis.com/auth/calendar.events"
	}
	if !found {
		t.Fatal("Google connect must ask for calendar.events")
	}
}

// Who is signing in, not what is asked for: asking again for fewer permissions cannot help, and the advice is to add the person.
func TestMicrosoftNotAssignedIsNotRetriedAndSaysHowToAddThePerson(t *testing.T) {
	desc := "AADSTS50105: Your administrator has configured the application to block users unless they are specifically granted access to the application."
	if microsoftRefused("access_denied", desc) {
		t.Fatal("a person who is not assigned must not be retried with fewer permissions")
	}
	h := microsoftHint(desc)
	if !strings.Contains(h, "Users and groups") || strings.Contains(h, "Grant admin consent") {
		t.Fatalf("wrong advice: %s", h)
	}
	other := microsoftHint("AADSTS50020: User account 'x@other.com' from identity provider does not exist in tenant")
	if !strings.Contains(other, "guest") || strings.Contains(other, "Grant admin consent") {
		t.Fatalf("wrong advice: %s", other)
	}
	if !microsoftRefused("consent_required", "AADSTS65001: The user or administrator has not consented") {
		t.Fatal("a missing approval must still be retried")
	}
	if h := microsoftHint("AADSTS65001: not consented"); !strings.Contains(h, "Grant admin consent") {
		t.Fatalf("approval advice lost: %s", h)
	}
}
