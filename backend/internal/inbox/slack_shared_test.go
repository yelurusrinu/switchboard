package inbox

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A message shared (forwarded) into a DM carries its files inside the
// share's attachment, not on the message: Sandy forwarding two screenshots.
// The reader shows them as images, and not Slack's fallback line of
// "[September 11th, 2026 2:52 PM] sandeepjetwani: a.png b.png".
func TestSlackSharedMessageShowsItsFiles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/conversations.history"):
			_, _ = w.Write([]byte(`{"ok":true,"messages":[{"type":"message","user":"USANDY","ts":"1791360319.007489","text":"","attachments":[{
				"is_share":true,"is_msg_unfurl":true,"author_name":"Sandeep Jetwani",
				"fallback":"[September 11th, 2026 2:52 PM] sandeepjetwani: Screenshot 2026-09-11 at 2.51.57 PM.png Screenshot 2026-09-11 at 2.33.52 PM.png",
				"files":[
					{"id":"F1","name":"Screenshot 2026-09-11 at 2.51.57 PM.png","mimetype":"image/png","url_private":"https://files.slack.com/a.png","thumb_720":"https://files.slack.com/a_720.png","original_w":1650,"original_h":1374},
					{"id":"F2","name":"Screenshot 2026-09-11 at 2.33.52 PM.png","mimetype":"image/png","url_private":"https://files.slack.com/b.png","thumb_360":"https://files.slack.com/b_360.png","original_w":1700,"original_h":1302}
				]}]},
				{"type":"message","user":"USANDY","ts":"1791360400.000001","text":"","attachments":[{"is_share":true,"author_name":"Ravi","text":"Deploy is done","fallback":"[Sept] ravi: Deploy is done"}]}]}`))
		case strings.HasSuffix(r.URL.Path, "/users.info"):
			_, _ = w.Write([]byte(`{"ok":true,"user":{"id":"USANDY","real_name":"Sandy","profile":{"display_name":"Sandy"}}}`))
		default:
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer srv.Close()
	s := &Slack{Base: srv.URL, UserID: "UME", Token: func() (Tokens, error) { return Tokens{AccessToken: "x"}, nil }}
	msgs, err := s.Conversation(context.Background(), SlackTarget{Channel: "D1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 {
		t.Fatalf("messages: %d", len(msgs))
	}
	m := msgs[1] // oldest first: the screenshots
	if len(m.Files) != 2 || m.Files[0].ID != "F1" || m.Files[1].ID != "F2" {
		t.Fatalf("files: %+v", m.Files)
	}
	if m.Files[0].Thumb != "https://files.slack.com/a_720.png" || m.Files[1].Thumb != "https://files.slack.com/b_360.png" || m.Files[0].Mimetype != "image/png" {
		t.Fatalf("thumbs: %+v", m.Files)
	}
	if strings.Contains(m.Text, "[September") || strings.Contains(m.Text, ".png") {
		t.Fatalf("fallback line still shown: %q", m.Text)
	}
	if m.Text != "Shared from Sandeep Jetwani" {
		t.Fatalf("text: %q", m.Text)
	}
	// A shared message with words keeps them.
	if msgs[0].Text != "Deploy is done" || len(msgs[0].Files) != 0 {
		t.Fatalf("shared text: %+v", msgs[0])
	}
}
