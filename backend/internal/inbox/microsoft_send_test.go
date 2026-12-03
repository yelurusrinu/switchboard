package inbox

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOutlookReplyAllAndForwardViaGraphDrafts(t *testing.T) {
	var calls []string
	var patch, oneStep map[string]any
	var attached []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/me/messages":
			_, _ = w.Write([]byte(`{"value":[
				{"id":"m1","subject":"KYC","receivedDateTime":"2026-10-01T10:00:00Z","from":{"emailAddress":{"name":"Ravi","address":"ravi@hdfc.bank.in"}},"toRecipients":[{"emailAddress":{"address":"me@moneyone.in"}},{"emailAddress":{"name":"Asha","address":"asha@moneyone.in"}}],"ccRecipients":[{"emailAddress":{"address":"ops@hdfc.bank.in"}}]},
				{"id":"m0","subject":"KYC","receivedDateTime":"2026-09-30T10:00:00Z","from":{"emailAddress":{"address":"x@y.in"}}},
				{"id":"d9","isDraft":true,"receivedDateTime":"2026-10-02T10:00:00Z","from":{"emailAddress":{"address":"me@moneyone.in"}}}
			]}`))
		case r.URL.Path == "/me/messages/m1/replyAll" || r.URL.Path == "/me/messages/m1/forward":
			b, _ := io.ReadAll(r.Body)
			oneStep = nil
			_ = json.Unmarshal(b, &oneStep)
			w.WriteHeader(http.StatusAccepted)
		case r.URL.Path == "/me/messages/m1/createReplyAll" || r.URL.Path == "/me/messages/m1/createForward":
			_, _ = w.Write([]byte(`{"id":"D1","body":{"content":"<div>quoted thread</div>"}}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/me/messages/D1":
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &patch)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		case r.URL.Path == "/me/messages/D1/attachments":
			var a map[string]any
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &a)
			attached = append(attached, a)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{}`))
		case r.URL.Path == "/me/messages/D1/send":
			w.WriteHeader(http.StatusAccepted)
		case r.Method == http.MethodPost && r.URL.Path == "/chats/19:abc@thread.v2/messages":
			var m map[string]map[string]string
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &m)
			if m["body"]["content"] != "on it<br>today" || m["body"]["contentType"] != "html" {
				t.Errorf("teams body %s", b)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	m := &Microsoft{Base: srv.URL, Me: "me@moneyone.in", Token: func(context.Context) (string, error) { return "t", nil }}
	ctx := context.Background()
	// Reply-all plan: from the newest real message (not the draft), without me.
	rc, subj, err := m.OutlookReplyPlan(ctx, "C1")
	if err != nil || subj != "KYC" || strings.Join(rc.To, "|") != "Ravi <ravi@hdfc.bank.in>|Asha <asha@moneyone.in>" || strings.Join(rc.Cc, "|") != "ops@hdfc.bank.in" {
		t.Fatalf("plan %+v %q %v", rc, subj, err)
	}
	body := MailBody{Text: "Done.", HTML: "<p><b>Done.</b></p>", Files: []MailFile{{Name: "kyc.pdf", Mimetype: "application/pdf", Data: []byte("%PDF")}}}
	if err := m.OutlookSend(ctx, "C1", "reply", body, ReplyRecipients{To: []string{"ravi@hdfc.bank.in"}, Cc: []string{"ops@hdfc.bank.in"}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(calls, ","), "POST /me/messages/m1/createReplyAll") || calls[len(calls)-1] != "POST /me/messages/D1/send" {
		t.Fatalf("calls %v", calls)
	}
	content := patch["body"].(map[string]any)["content"].(string)
	if !strings.HasPrefix(content, "<p><b>Done.</b></p>") || !strings.Contains(content, "quoted thread") {
		t.Errorf("body %q", content)
	}
	if to := patch["toRecipients"].([]any); len(to) != 1 {
		t.Errorf("to %v", to)
	}
	if len(attached) != 1 || attached[0]["name"] != "kyc.pdf" || attached[0]["contentBytes"] != "JVBERg==" {
		t.Errorf("attached %v", attached)
	}
	// No files: one step (Mail.Send is enough). Forward: plain text as the comment.
	calls = nil
	if err := m.OutlookSend(ctx, "C1", "forward", PlainBody("FYI\nsee below"), ReplyRecipients{To: []string{"legal@moneyone.in"}}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(calls, ",") != "GET /me/messages,POST /me/messages/m1/forward" || oneStep["comment"] != "FYI<br>see below" || len(oneStep["toRecipients"].([]any)) != 1 {
		t.Errorf("forward %v %v", calls, oneStep)
	}
	calls = nil
	if err := m.OutlookSend(ctx, "C1", "reply", PlainBody("Thanks"), ReplyRecipients{}); err != nil || strings.Join(calls, ",") != "GET /me/messages,POST /me/messages/m1/replyAll" || oneStep["comment"] != "Thanks" {
		t.Errorf("reply %v %v %v", err, calls, oneStep)
	}
	// Teams: a message in the chat.
	if err := m.TeamsSend(ctx, "19:abc@thread.v2", "on it\ntoday"); err != nil {
		t.Fatal(err)
	}
}

func TestTeamsSendWithoutPermissionSaysReconnect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer srv.Close()
	m := &Microsoft{Base: srv.URL, Token: func(context.Context) (string, error) { return "t", nil }}
	if err := m.TeamsSend(context.Background(), "c", "hi"); err == nil || !strings.Contains(err.Error(), "ChatMessage.Send") {
		t.Fatalf("err %v", err)
	}
}

func TestOutlookFilesWithoutReadWriteSaysWhy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"value":[{"id":"m1","receivedDateTime":"2026-10-01T10:00:00Z","from":{"emailAddress":{"address":"a@b.in"}}}]}`))
			return
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	m := &Microsoft{Base: srv.URL, Token: func(context.Context) (string, error) { return "t", nil }}
	err := m.OutlookSend(context.Background(), "C1", "reply", MailBody{Text: "x", Files: []MailFile{{Name: "a.pdf", Data: []byte("1")}}}, ReplyRecipients{})
	if err == nil || !strings.Contains(err.Error(), "Mail.ReadWrite") {
		t.Fatalf("err %v", err)
	}
}

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Refresh asks for the wider scopes first; an organisation that has not
// granted them is refused (AADSTS65001) and the basics are asked instead,
// so the account stays connected.
func TestMicrosoftRefreshFallsBackWhenExtrasNotGranted(t *testing.T) {
	sec := NewMemorySecrets()
	_ = SaveTokens(sec, "microsoft", Tokens{AccessToken: "old", RefreshToken: "r1", ExpiresAt: "2000-01-01T00:00:00Z"})
	_ = sec.Set("client:microsoft", `{"clientId":"c","clientSecret":"s"}`)
	var asked []string
	hc := &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
		_ = r.ParseForm()
		scope := r.PostForm.Get("scope")
		asked = append(asked, scope)
		body := `{"access_token":"new","refresh_token":"r2","expires_in":3600}`
		code := 200
		if strings.Contains(scope, "ChatMessage.Send") {
			body, code = `{"error":"invalid_grant","error_codes":[65001]}`, 400
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})}
	tok, err := MicrosoftAccessToken(context.Background(), sec, hc)
	if err != nil || tok != "new" {
		t.Fatalf("token %q err %v", tok, err)
	}
	// Everything including creating events, then everything it had before, then the basics.
	if len(asked) != 3 || !strings.Contains(asked[0], "Calendars.ReadWrite") || !strings.Contains(asked[1], "Contacts.Read") || strings.Contains(asked[1], "Calendars.ReadWrite") || strings.Contains(asked[2], "ChatMessage.Send") {
		t.Fatalf("asked %v", asked)
	}
}

// An account that has not consented to creating events (a sign-in from before) keeps what it had: refresh drops only
// Calendars.ReadWrite, so Outlook drafts and Teams replies keep working until it reconnects.
func TestMicrosoftRefreshKeepsDraftAndTeamsWhenOnlyCalendarWriteIsMissing(t *testing.T) {
	sec := NewMemorySecrets()
	_ = SaveTokens(sec, "microsoft", Tokens{AccessToken: "old", RefreshToken: "r1", ExpiresAt: "2000-01-01T00:00:00Z"})
	_ = sec.Set("client:microsoft", `{"clientId":"c","clientSecret":"s"}`)
	var asked []string
	hc := &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
		_ = r.ParseForm()
		scope := r.PostForm.Get("scope")
		asked = append(asked, scope)
		body, code := `{"access_token":"new","refresh_token":"r2","expires_in":3600}`, 200
		if strings.Contains(scope, "Calendars.ReadWrite") {
			body, code = `{"error":"invalid_grant","error_codes":[65001]}`, 400
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})}
	if tok, err := MicrosoftAccessToken(context.Background(), sec, hc); err != nil || tok != "new" {
		t.Fatalf("token %q err %v", tok, err)
	}
	if len(asked) != 2 || !strings.Contains(asked[1], "Mail.ReadWrite") || !strings.Contains(asked[1], "ChatMessage.Send") || strings.Contains(asked[1], "Calendars.ReadWrite") {
		t.Fatalf("the second ask must keep drafts and Teams: %v", asked)
	}
}
