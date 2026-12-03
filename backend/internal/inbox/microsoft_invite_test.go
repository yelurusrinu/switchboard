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

func inviteServer(t *testing.T, response string, posted *[]string, status int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/event"):
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "E1", "isCancelled": false, "responseStatus": map[string]string{"response": response}})
		case r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"value": []map[string]any{{"id": "m1", "@odata.type": "#microsoft.graph.eventMessageRequest",
				"receivedDateTime": time.Now().Format(time.RFC3339), "body": map[string]string{"contentType": "text", "content": "Join us"}}}})
		default:
			b := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&b)
			if b["sendResponse"] != true {
				t.Errorf("the organizer must be told: %v", b)
			}
			*posted = append(*posted, r.URL.Path)
			w.WriteHeader(status)
		}
	}))
}

func TestInviteStateIsRead(t *testing.T) {
	var posted []string
	srv := inviteServer(t, "tentativelyAccepted", &posted, 202)
	defer srv.Close()
	m := &Microsoft{Base: srv.URL, Me: "me@x.com", Token: func(context.Context) (string, error) { return "t", nil }}
	msgs, err := m.OutlookConversation(context.Background(), "A")
	if err != nil || len(msgs) != 1 || msgs[0].Invite == nil || msgs[0].Invite.Response != "tentative" {
		t.Fatalf("%+v %v", msgs, err)
	}
}

func TestInviteAnswersGoToTheEvent(t *testing.T) {
	for answer, verb := range map[string]string{"accept": "/accept", "tentative": "/tentativelyAccept", "decline": "/decline"} {
		var posted []string
		srv := inviteServer(t, "none", &posted, 202)
		m := &Microsoft{Base: srv.URL, Me: "me@x.com", Token: func(context.Context) (string, error) { return "t", nil }}
		if err := m.RespondInvite(context.Background(), "m1", answer); err != nil {
			t.Fatal(answer, err)
		}
		srv.Close()
		if len(posted) != 1 || !strings.HasSuffix(posted[0], "/events/E1"+verb) {
			t.Fatalf("%s: %v", answer, posted)
		}
	}
	m := &Microsoft{Base: "http://127.0.0.1:1", Token: func(context.Context) (string, error) { return "t", nil }}
	if err := m.RespondInvite(context.Background(), "m1", "maybe"); err == nil {
		t.Fatal("an unknown answer must be refused")
	}
}

func TestInviteWithoutCalendarWriteAsksToReconnect(t *testing.T) {
	var posted []string
	srv := inviteServer(t, "none", &posted, 403)
	defer srv.Close()
	m := &Microsoft{Base: srv.URL, Token: func(context.Context) (string, error) { return "t", nil }}
	if err := m.RespondInvite(context.Background(), "m1", "accept"); err != ErrNeedsReconnect {
		t.Fatalf("got %v", err)
	}
}
