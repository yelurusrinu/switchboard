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

// What Slack is sent for a message that names someone. Only <@U123> makes a real mention: "@Pawan Kumar Vishwakarma" as
// plain text is shown as plain text and nobody is told. The composer in the Inbox already converts what you type; the other
// ways a message reaches Slack (the assistant, the pet, an agent through MCP, a reply written by a routine) send the words as
// they were written, so the server has to do it for them.
func slackFake(t *testing.T, posted *[]map[string]any) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users.list":
			_, _ = w.Write([]byte(`{"ok":true,"members":[
				{"id":"U09","name":"pawan.k","profile":{"display_name":"","real_name":"Pawan Kumar Vishwakarma","email":"pawan@equal.in"}},
				{"id":"U10","name":"dhoorjati.v","profile":{"display_name":"Dhoorjati Varma","real_name":"Dhoorjati Varma"}},
				{"id":"U11","name":"srijan","profile":{"display_name":"Srijan","real_name":"Srijan S"}},
				{"id":"U12","name":"krishna.c","profile":{"display_name":"Krishna Chaudhary","real_name":"Krishna Chaudhary"}},
				{"id":"U13","name":"krishna.chaudhary2","profile":{"display_name":"Krishna Chaudhary","real_name":"Krishna Chaudhary"}},
				{"id":"U14","name":"pawan.singh","profile":{"display_name":"Pawan Singh","real_name":"Pawan Singh"}},
				{"id":"U15","name":"pawan.sharma","profile":{"display_name":"Pawan Sharma","real_name":"Pawan Sharma"}},
				{"id":"U16","name":"asha","profile":{"display_name":"Asha","real_name":"Asha Rao"}},
				{"id":"U17","name":"krishna","profile":{"display_name":"Krishna","real_name":"Krishna"}}]}`))
		case "/conversations.open":
			_, _ = w.Write([]byte(`{"ok":true,"channel":{"id":"D9"}}`))
		case "/chat.postMessage":
			b, _ := io.ReadAll(r.Body)
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			*posted = append(*posted, m)
			_, _ = w.Write([]byte(`{"ok":true,"ts":"1.2"}`))
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
}

func sentText(t *testing.T, say string) string {
	t.Helper()
	var posted []map[string]any
	srv := slackFake(t, &posted)
	defer srv.Close()
	s := &Slack{Base: srv.URL, Token: func() (Tokens, error) { return Tokens{AccessToken: "x"}, nil }}
	if _, err := s.Reply(context.Background(), SlackTarget{Channel: "C1", ThreadTS: "9.9"}, say); err != nil {
		t.Fatal(err)
	}
	if len(posted) != 1 {
		t.Fatalf("posted %d", len(posted))
	}
	return posted[0]["text"].(string)
}

func TestSlackReplyTurnsANameIntoARealMention(t *testing.T) {
	for _, c := range []struct{ name, say, want string }{
		{"full name, then a dash", "@Pawan Kumar Vishwakarma - please check", "<@U09> - please check"},
		{"a display name", "Thanks @Dhoorjati Varma.", "Thanks <@U10>."},
		{"two people", "@Dhoorjati Varma / @Srijan - can you join", "<@U10> / <@U11> - can you join"},
		{"a handle", "ping @pawan.k about it", "ping <@U09> about it"},
		{"after a newline and a bracket", "Hi\n(@Srijan)", "Hi\n(<@U11>)"},
		{"a display name that is only one person", "@Asha - hello", "<@U16> - hello"},
		{"a longer word is not a name", "@Ashanti - hello", "@Ashanti - hello"},
		{"already a real mention is left alone", "<@U09> - please check", "<@U09> - please check"},
		{"@here still works", "@here please look", "<!here> please look"},
		{"an email address is not a mention", "mail srijan@equal.in", "mail srijan@equal.in"},
		{"a name that is not in the workspace stays words", "@Nobody Atall - hello", "@Nobody Atall - hello"},
		{"a name inside a code span is left as written", "run `@Srijan` as is", "run `@Srijan` as is"},
	} {
		if got := sentText(t, c.say); got != c.want {
			t.Errorf("%s:\n  said %q\n  sent %q\n  want %q", c.name, c.say, got, c.want)
		}
	}
}

// Two people with the same name, or a first name that fits several people: a wrong person must never be notified, so
// the words stay as written (the composer asks you which one when you type).
func TestSlackReplyNeverGuessesBetweenPeople(t *testing.T) {
	// "Krishna Chaudhary" is two people; "Pawan" is the first word of three different people's names.
	// "Krishna" is also exactly one person's name, but "Krishna Chaudhary" was written: it must not be shortened to him.
	for _, say := range []string{"@Krishna Chaudhary - hello", "@Krishna Chaudhary", "@Pawan - hello"} {
		if got := sentText(t, say); got != say {
			t.Errorf("an ambiguous name must stay as typed: said %q sent %q", say, got)
		}
	}
}

func TestSlackFileCommentAndDMGetTheSameMentions(t *testing.T) {
	var posted []map[string]any
	srv := slackFake(t, &posted)
	defer srv.Close()
	s := &Slack{Base: srv.URL, Token: func() (Tokens, error) { return Tokens{AccessToken: "x"}, nil }}
	if _, err := s.SendDM(context.Background(), "srijan", "@Pawan Kumar Vishwakarma will join"); err != nil {
		t.Fatal(err)
	}
	if len(posted) != 1 || !strings.Contains(posted[0]["text"].(string), "<@U09>") {
		t.Fatalf("a new DM must carry the mention too: %v", posted)
	}
}

// Looking people up must never get in the way of a message: with no name in it there is no lookup at all, with a lookup
// that fails the message still goes (as written), and the list is kept so a second message does not ask again.
func TestSlackMentionLookupNeverBlocksAMessage(t *testing.T) {
	lookups, posts := 0, 0
	fail := false
	var sent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users.list":
			lookups++
			if fail {
				_, _ = w.Write([]byte(`{"ok":false,"error":"ratelimited"}`))
				return
			}
			_, _ = w.Write([]byte(`{"ok":true,"members":[{"id":"U09","name":"pawan.k","profile":{"real_name":"Pawan Kumar Vishwakarma"}}]}`))
		case "/chat.postMessage":
			posts++
			b, _ := io.ReadAll(r.Body)
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			sent, _ = m["text"].(string)
			_, _ = w.Write([]byte(`{"ok":true,"ts":"1.2"}`))
		}
	}))
	defer srv.Close()
	say := func(s *Slack, text string) string {
		if _, err := s.Reply(context.Background(), SlackTarget{Channel: "C1"}, text); err != nil {
			t.Fatal(err)
		}
		return sent
	}
	// A distinct token per case, so the kept list from one case is not seen by the next.
	s1 := &Slack{Base: srv.URL, Token: func() (Tokens, error) { return Tokens{AccessToken: "t-none"}, nil }}
	if got := say(s1, "Thanks, done. See mail me@equal.in and #support @here"); got != "Thanks, done. See mail me@equal.in and #support <!here>" || lookups != 0 {
		t.Fatalf("no name in it: sent %q after %d lookups (want none)", got, lookups)
	}
	s2 := &Slack{Base: srv.URL, Token: func() (Tokens, error) { return Tokens{AccessToken: "t-ok"}, nil }}
	if got := say(s2, "@Pawan Kumar Vishwakarma hi"); got != "<@U09> hi" || lookups != 1 {
		t.Fatalf("first: sent %q after %d lookups", got, lookups)
	}
	if got := say(s2, "@Pawan Kumar Vishwakarma again"); got != "<@U09> again" || lookups != 1 {
		t.Fatalf("second message must use the kept list: sent %q after %d lookups (want 1)", got, lookups)
	}
	fail = true
	s3 := &Slack{Base: srv.URL, Token: func() (Tokens, error) { return Tokens{AccessToken: "t-fail"}, nil }}
	if got := say(s3, "@Pawan Kumar Vishwakarma hi"); got != "@Pawan Kumar Vishwakarma hi" || posts != 4 {
		t.Fatalf("a failed lookup must not stop the message: sent %q (posts %d)", got, posts)
	}
}

// Editing a message you sent is a send too: a name typed while editing must become a real mention.
func TestSlackEditKeepsMentionsReal(t *testing.T) {
	var updated map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users.list":
			_, _ = w.Write([]byte(`{"ok":true,"members":[{"id":"U09","name":"pawan.k","profile":{"real_name":"Pawan Kumar Vishwakarma"}}]}`))
		case "/chat.update":
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &updated)
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	s := &Slack{Base: srv.URL, Token: func() (Tokens, error) { return Tokens{AccessToken: "t-edit"}, nil }}
	if err := s.Edit(context.Background(), "C1", "1.2", "@Pawan Kumar Vishwakarma - corrected"); err != nil {
		t.Fatal(err)
	}
	if updated["text"] != "<@U09> - corrected" {
		t.Fatalf("an edited message must keep the mention real: %v", updated)
	}
}
