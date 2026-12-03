package inbox

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMicrosoftOutlookAndTeams(t *testing.T) {
	now := time.Now().UTC()
	at := func(m int) string { return now.Add(-time.Duration(m) * time.Minute).Format(time.RFC3339) }
	addr := func(name, a string) map[string]any {
		return map[string]any{"emailAddress": map[string]string{"name": name, "address": a}}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/me/messages":
			if !strings.Contains(r.URL.Query().Get("$filter"), "receivedDateTime ge") {
				t.Errorf("no window filter: %s", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"value": []map[string]any{
				// Newest first, as Graph returns them.
				{"id": "a2", "conversationId": "A", "subject": "RE: SSO", "bodyPreview": "Any update?", "importance": "high", "receivedDateTime": at(5), "webLink": "https://outlook/a2",
					"from": addr("Priya", "priya@acme.example"), "toRecipients": []any{addr("Me", "me@moneyone.in")}, "body": map[string]string{"contentType": "html", "content": "<p>Any update?</p>"}},
				{"id": "b1", "conversationId": "B", "subject": "Lunch", "bodyPreview": "Sure", "receivedDateTime": at(10),
					"from": addr("Me", "me@moneyone.in"), "body": map[string]string{"contentType": "text", "content": "Sure"}},
				{"id": "a1", "conversationId": "A", "subject": "SSO", "bodyPreview": "Do you support SSO?", "receivedDateTime": at(60),
					"from": addr("Priya", "priya@acme.example"), "body": map[string]string{"contentType": "text", "content": "Do you support SSO?"}},
				{"id": "d1", "conversationId": "D", "subject": "Draft", "isDraft": true, "receivedDateTime": at(2), "from": addr("Me", "me@moneyone.in")},
				{"id": "o1", "conversationId": "O", "subject": "Automatic reply: away", "receivedDateTime": at(3), "from": addr("Bob", "bob@x.com")},
			}})
		case r.URL.Path == "/me/chats":
			_ = json.NewEncoder(w).Encode(map[string]any{"value": []map[string]any{
				{"id": "c1", "chatType": "oneOnOne", "webUrl": "https://teams/c1", "members": []map[string]string{{"displayName": "Me", "email": "me@moneyone.in", "userId": "u-me"}, {"displayName": "Itla V", "email": "itla@x.com", "userId": "u-itla"}},
					"lastMessagePreview": map[string]any{"id": "p1", "createdDateTime": at(4), "body": map[string]string{"contentType": "html", "content": "<p>Can you check the policy doc?</p>"}, "from": map[string]any{"user": map[string]string{"id": "u-itla", "displayName": "Itla V"}}}},
				{"id": "c2", "chatType": "oneOnOne", "members": []map[string]string{{"displayName": "Me", "email": "me@moneyone.in", "userId": "u-me"}},
					"lastMessagePreview": map[string]any{"id": "p2", "createdDateTime": at(4), "body": map[string]string{"contentType": "text", "content": "mine"}, "from": map[string]any{"user": map[string]string{"id": "u-me", "displayName": "Me"}}}},
				{"id": "19:meeting_x", "chatType": "meeting", "topic": "HDFC weekly", "lastMessagePreview": map[string]any{"id": "pm", "createdDateTime": at(1), "body": map[string]string{"contentType": "html", "content": "<p>N25481</p>"}, "from": map[string]any{"user": map[string]string{"id": "u-apurva", "displayName": "Apurva Jain"}}}},
				{"id": "19:meeting_y", "chatType": "unknownFutureValue", "lastMessagePreview": map[string]any{"createdDateTime": at(1), "body": map[string]string{"content": "<systemEventMessage/>"}}},
			}})
		case r.URL.Path == "/me/chats/c1/messages":
			// Chat.ReadBasic only: not allowed. The preview stands in.
			w.WriteHeader(http.StatusForbidden)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	m := &Microsoft{Base: srv.URL, Me: "me@moneyone.in", Token: func(context.Context) (string, error) { return "tok", nil }}
	mail, complete, err := m.FetchOutlook(context.Background())
	if err != nil || !complete {
		t.Fatal(err, complete)
	}
	got := map[string]bool{}
	for _, it := range mail {
		got[it.ID] = it.Answered
	}
	if len(mail) != 2 || got["outlook-conv-A"] || !got["outlook-conv-B"] {
		t.Fatalf("mail: %+v", mail)
	}
	a := mail[0]
	if a.ID != "outlook-conv-A" || a.Title != "SSO" || a.Priority != "high" || a.Sender != "Priya" || a.Channel != "2 messages" || a.ExternalURL != "https://outlook/a2" {
		t.Errorf("conversation: %+v", a)
	}
	if !strings.Contains(a.FullContent, "From: Priya <priya@acme.example>") || !strings.Contains(a.FullContent, "Any update?") || strings.Contains(a.FullContent, "<p>") || strings.Index(a.FullContent, "Do you support") > strings.Index(a.FullContent, "Any update") {
		t.Errorf("content (oldest first, plain):\n%s", a.FullContent)
	}
	chats, _, err := m.FetchTeams(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(chats) != 2 || chats[1].Title != "HDFC weekly" || chats[1].Folder != "Meeting chats" || chats[1].Summary != "N25481" || chats[1].Sender != "Apurva Jain" {
		t.Fatalf("meeting chat: %+v", chats)
	}
	chats = chats[:1]
	if len(chats) != 1 || chats[0].Title != "Itla V" || chats[0].Sender != "Itla V" || chats[0].Summary != "Can you check the policy doc?" || chats[0].Folder != "Direct messages" || !strings.Contains(chats[0].FullContent, "Itla V: Can you check") {
		t.Fatalf("chats: %+v", chats)
	}
}

func TestMicrosoftSourcesShareOneSignIn(t *testing.T) {
	if providerFor("outlook") != "microsoft" || providerFor("teams") != "microsoft" || providerFor("gmail") != "google" {
		t.Error("provider mapping")
	}
	o := &OAuth{}
	u := o.microsoftConsent(Credentials{ClientID: "cid"}, "st")
	for _, want := range []string{"login.microsoftonline.com/" + DefaultMicrosoftTenant, "Mail.Read", "Chat.ReadBasic", "offline_access", "redirect_uri=http%3A%2F%2Flocalhost%3A3001%2Fapi%2Foauth%2Fmicrosoft%2Fcallback"} {
		if !strings.Contains(u, want) {
			t.Errorf("consent lacks %q: %s", want, u)
		}
	}
}

func TestOutlookBodiesKeepTheirLines(t *testing.T) {
	got := tidyText(htmlToText("<html><head><style>p{}</style></head><body><p>FYI</p><p>Get Outlook for iOS</p><hr><div><b>From:</b> Vivek Kumar<br><b>Sent:</b> Monday</div><p>Dear All,</p><p>We would like&nbsp;to inform you.</p></body></html>"))
	want := "FYI\n\nFrom: Vivek Kumar\nSent: Monday\nDear All,\nWe would like to inform you."
	if got != want {
		t.Errorf("got:\n%q\nwant:\n%q", got, want)
	}
	if got := tidyText("FYI\n\nGet Outlook for iOS<https://aka.ms/o0ukef>\n________________________________\nFrom: V"); got != "FYI\n\nFrom: V" {
		t.Errorf("footer and divider: %q", got)
	}
	if tidyText("a\r\n\r\n\r\n\r\nb  c") != "a\n\nb c" {
		t.Error("tidy")
	}
}

func TestTeamsWithoutChatReadSaysSo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer srv.Close()
	m := &Microsoft{Base: srv.URL, Token: func(context.Context) (string, error) { return "t", nil }}
	if _, _, err := m.FetchTeams(context.Background()); err == nil || !strings.Contains(err.Error(), "Chat.Read") {
		t.Fatalf("want a Chat.Read error, got %v", err)
	}
}

func TestOutlookConversationHasHTMLAndText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		text := strings.Contains(r.Header.Get("Prefer"), `"text"`)
		body := map[string]string{"contentType": "html", "content": "<p>Hello <b>there</b></p>"}
		if text {
			body = map[string]string{"contentType": "text", "content": "Hello there"}
		}
		if !strings.Contains(r.URL.Query().Get("$filter"), "conversationId eq 'A'") {
			t.Errorf("filter: %s", r.URL.RawQuery)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"value": []map[string]any{{"id": "m1", "receivedDateTime": time.Now().Format(time.RFC3339),
			"from": map[string]any{"emailAddress": map[string]string{"name": "Priya", "address": "p@acme.example"}}, "body": body}}})
	}))
	defer srv.Close()
	m := &Microsoft{Base: srv.URL, Me: "me@x.com", Token: func(context.Context) (string, error) { return "t", nil }}
	msgs, err := m.OutlookConversation(context.Background(), "A")
	if err != nil || len(msgs) != 1 || msgs[0].HTML != "<p>Hello <b>there</b></p>" || msgs[0].Text != "Hello there" || msgs[0].From != "Priya <p@acme.example>" {
		t.Fatalf("%+v %v", msgs, err)
	}
}
