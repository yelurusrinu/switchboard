package inbox

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func b64(s string) string { return base64.URLEncoding.EncodeToString([]byte(s)) }

func msg(id, from, subject string, labels []string, body string) gmailMessage {
	m := gmailMessage{ID: id, ThreadID: "t1", LabelIDs: labels, Snippet: body, InternalDate: "1790000000000"}
	m.Payload.MimeType = "text/plain"
	m.Payload.Headers = []gmailHeader{{"From", from}, {"Subject", subject}, {"Date", "Mon, 28 Sep 2026 10:00:00 +0530"}}
	m.Payload.Body.Data = b64(body)
	return m
}

// The rules ported from equal-focus's fetchMessagesForQuery.
func TestGmailRules(t *testing.T) {
	them := msg("m1", "Jane Doe <jane@acme.com>", "Contract", []string{"INBOX", "UNREAD"}, "Can you sign by Friday?")
	item, ok := gmailItem([]gmailMessage{them})
	if !ok || item.Sender != "Jane Doe" || item.ExternalID != "m1" || item.ID != "gmail-thread-t1" {
		t.Fatalf("a message waiting on you: %+v %v", item, ok)
	}
	you := msg("m2", "Me <me@x.com>", "Re: Contract", []string{"SENT"}, "Signed.")
	if it, ok := gmailItem([]gmailMessage{them, you}); !ok || !it.Answered || it.ExternalID != "m2" {
		t.Errorf("you replied last: returned as answered, so the stored item can be closed: %+v %v", it, ok)
	}
	if it, _ := gmailItem([]gmailMessage{them}); it.Answered {
		t.Error("their message last is not answered")
	}
	if _, ok := gmailItem([]gmailMessage{msg("m3", "GitHub <notifications@github.com>", "PR", nil, "x")}); ok {
		t.Error("GitHub notification mail is covered elsewhere")
	}
	if _, ok := gmailItem([]gmailMessage{msg("m4", "a@b.c", "Automatic reply: away", nil, "x")}); ok {
		t.Error("auto-replies are skipped")
	}
	invite := msg("m5", "calendar-notification@google.com", "Invitation: Sync", nil, "Join Zoom Meeting https://zoom.us/j/123")
	if _, ok := gmailItem([]gmailMessage{invite}); ok {
		t.Error("a bare calendar invite is skipped")
	}
	reply := msg("m6", "Jane <jane@acme.com>", "Re: Invitation", nil, strings.Repeat("I cannot make this time, could we move it to Thursday afternoon instead? ", 3))
	if _, ok := gmailItem([]gmailMessage{invite, reply}); !ok {
		t.Error("an invite with a real reply is kept")
	}
}

// DMs and mentions against a fake Slack, ported from fetchSlackItems.
func TestSlackDMsAndMentions(t *testing.T) {
	const me = "UME"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := strings.TrimPrefix(r.URL.Path, "/")
		reply := map[string]any{"ok": true}
		switch method {
		case "auth.test":
			reply["url"] = "https://acme.slack.com/"
			reply["user"] = "me"
		case "conversations.list":
			if !strings.Contains(r.URL.Query().Get("types"), "mpim") {
				t.Errorf("group DMs not asked for: types=%s", r.URL.Query().Get("types"))
			}
			reply["channels"] = []map[string]any{{"id": "DWAIT", "user": "UJ"}, {"id": "DDONE", "user": "UK"}, {"id": "DBOT", "user": "UB"}, {"id": "GMP", "is_mpim": true, "name": "mpdm-me--jay--kay-1"},
				// No messages in the window (search does not list it): its history
				// is never asked for. Its "updated" is recent on purpose: for a DM
				// that field is not the last message, and must not be trusted.
				{"id": "DOLD", "user": "UJ", "updated": 9999999999999}}
		case "conversations.history":
			switch r.URL.Query().Get("channel") {
			case "DWAIT":
				reply["messages"] = []map[string]any{{"user": "UJ", "text": "ping <@UME>?", "ts": "200.0"}, {"user": me, "text": "hi", "ts": "100.0"}}
			case "DDONE":
				reply["messages"] = []map[string]any{{"user": me, "text": "done", "ts": "300.0"}, {"user": "UK", "text": "q", "ts": "250.0"}}
			case "CW":
				reply["messages"] = []map[string]any{
					{"user": "UK", "text": "customer asks about refunds", "ts": "700.0"},
					{"user": "UJ", "text": "answered already", "ts": "650.0", "reply_count": 1},
					{"user": "UB", "bot_id": "B", "text": "[CI] build", "ts": "640.0"},
				}
			case "DOLD":
				t.Error("history read for a conversation with no activity in the window")
			case "GMP":
				reply["messages"] = []map[string]any{{"user": "UK", "text": "can you share a slot?", "ts": "910.0"}, {"user": "UJ", "text": "hi all", "ts": "905.0"}}
			case "DBOT":
				reply["messages"] = []map[string]any{{"user": "UB", "bot_id": "B1", "text": "[ALERT] x", "ts": "400.0"}}
			}
		case "search.messages":
			q := r.URL.Query().Get("query")
			matches := []map[string]any{}
			switch {
			case strings.HasPrefix(q, "is:dm"):
				// Which DMs had messages lately (DOLD did not). The list's
				// "updated" is not used: it lies for DMs.
				for _, id := range []string{"DWAIT", "DDONE", "DBOT", "GMP"} {
					matches = append(matches, map[string]any{"ts": "1.0", "channel": map[string]any{"id": id}})
				}
			case strings.HasPrefix(q, "<@UME>"):
				matches = []map[string]any{
					{"user": "UJ", "text": "<@UME> review?", "ts": "500.0", "channel": map[string]any{"id": "CA", "name": "eng"}},
					{"user": "UK", "text": "<@UME> answered", "ts": "600.0", "channel": map[string]any{"id": "CB", "name": "ops"}},
				}
			case strings.HasPrefix(q, "<!here>"), strings.HasPrefix(q, "@here"):
				// The same message found by both queries is one item; a word
				// match without the markup ("the @here rule") is not a mention.
				matches = []map[string]any{
					{"user": "UK", "text": "<!here> deploying ihub at 5pm", "ts": "800.0", "channel": map[string]any{"id": "CR", "name": "releases"}},
					{"user": "UJ", "text": "please stop using the @here rule", "ts": "810.0", "channel": map[string]any{"id": "CR", "name": "releases"}},
				}
			case strings.HasPrefix(q, "<!channel>"):
				matches = []map[string]any{{"user": "UJ", "text": "<!channel> all hands moved", "ts": "900.0", "channel": map[string]any{"id": "CG", "name": "general"}}}
			}
			reply["messages"] = map[string]any{"paging": map[string]int{"pages": 1}, "matches": matches}
		case "conversations.replies":
			if r.URL.Query().Get("channel") == "CW" {
				reply["messages"] = []map[string]any{{"user": "UJ", "text": "answered already", "ts": "650.0"}, {"user": me, "text": "done", "ts": "651.0"}}
			} else if r.URL.Query().Get("channel") == "CB" {
				reply["messages"] = []map[string]any{{"user": "UK", "text": "<@UME> answered", "ts": "600.0"}, {"user": me, "text": "yes", "ts": "601.0"}}
			} else {
				reply["messages"] = []map[string]any{{"user": "UJ", "text": "<@UME> review?", "ts": "500.0"}}
			}
		case "users.info":
			reply["user"] = map[string]any{"profile": map[string]string{"display_name": map[string]string{"UJ": "Jay", "UK": "Kay"}[r.URL.Query().Get("user")]}}
		}
		_ = json.NewEncoder(w).Encode(reply)
	}))
	defer srv.Close()
	s := &Slack{Base: srv.URL, UserID: me, Channels: []string{"CW"}, ChannelNames: map[string]string{"CW": "support"},
		Token: func() (Tokens, error) { return Tokens{AccessToken: "xoxp"}, nil }}
	items, complete, err := s.Fetch(context.Background())
	if err != nil || !complete {
		t.Fatalf("fetch: %v complete=%v", err, complete)
	}
	ids := map[string]bool{}
	for _, it := range items {
		ids[it.ID] = true
	}
	for _, it := range items {
		if it.ID == "slack-dm-GMP" && (it.Channel != "Group: jay, kay" || it.Folder != "Direct messages" || !strings.Contains(it.FullContent, "Jay: hi all") || !strings.Contains(it.FullContent, "Kay: can you share")) {
			t.Errorf("group DM item: %+v", it)
		}
	}
	if !ids["slack-dm-GMP"] {
		t.Errorf("group DM waiting on you is missing: %v", ids)
	}
	if !ids["slack-dm-DWAIT"] || ids["slack-dm-DDONE"] || ids["slack-dm-DBOT"] {
		t.Errorf("DMs: want only the one waiting on you, got %v", ids)
	}
	if !ids["slack-700.0-CW"] || ids["slack-650.0-CW"] || ids["slack-640.0-CW"] {
		t.Errorf("watched channel: want only the unanswered human message, got %v", ids)
	}
	if !ids["slack-500.0-CA"] || ids["slack-600.0-CB"] {
		t.Errorf("mentions: want the unanswered one only, got %v", ids)
	}
	// @here / @channel from any channel, in their own folder, once each.
	if !ids["slack-800.0-CR"] || !ids["slack-900.0-CG"] || ids["slack-810.0-CR"] {
		t.Errorf("group mentions: want @here and @channel, not a word match, got %v", ids)
	}
	n := 0
	for _, it := range items {
		if it.ID == "slack-800.0-CR" {
			n++
			if it.Folder != "@here / @channel" || it.Channel != "#releases" || !strings.Contains(it.Title, "@here deploying") {
				t.Errorf("group mention item: %+v", it)
			}
		}
	}
	if n != 1 {
		t.Errorf("found by two queries, listed %d times", n)
	}
	s.NoGroupMentions = true
	items, _, _ = s.Fetch(context.Background())
	for _, it := range items {
		if it.Folder == "@here / @channel" {
			t.Errorf("switched off, still got %s", it.ID)
		}
	}
	for _, it := range items {
		if it.ID == "slack-dm-DWAIT" && (it.Sender != "Jay" || !strings.Contains(it.Title, "@UME") && !strings.Contains(it.Title, "@")) {
			t.Errorf("DM item: %+v", it)
		}
	}
}

// A stray callback (wrong state) is refused without cancelling the connect.
func TestOAuthStrayCallbackKeepsWaiting(t *testing.T) {
	sec := NewMemorySecrets()
	_ = SaveCredentials(sec, "slack", Credentials{ClientID: "id", ClientSecret: "secret"})
	o := &OAuth{Secrets: sec, RedirectBase: "http://127.0.0.1:38917"}
	consent, err := o.Start("slack")
	if err != nil {
		t.Skipf("port busy: %v", err)
	}
	if !strings.Contains(consent, "redirect_uri=http%3A%2F%2F127.0.0.1%3A38917%2Fapi%2Foauth%2Fslack%2Fcallback") || !strings.Contains(consent, "search%3Aread") {
		t.Fatalf("consent URL: %s", consent)
	}
	for i := 0; i < 2; i++ {
		res, err := http.Get("http://127.0.0.1:38917/api/oauth/slack/callback?state=bogus&code=x")
		if err != nil {
			t.Fatalf("callback %d: listener gone after a stray request: %v", i, err)
		}
		res.Body.Close()
	}
	o.mu.Lock()
	o.stopLocked()
	o.mu.Unlock()
}

// Chosen labels are pulled one by one and name the item's folder; a thread
// in two chosen labels appears once.
func TestGmailLabelsAndFolders(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/threads"):
			label := r.URL.Query().Get("labelIds")
			asked = append(asked, label)
			ids := map[string][]string{"INBOX": {"t1"}, "Label_7": {"t1", "t2"}}[label]
			var threads []map[string]string
			for _, id := range ids {
				threads = append(threads, map[string]string{"id": id})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"threads": threads})
		case strings.Contains(r.URL.Path, "/threads/"):
			id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
			m := msg("m"+id, "Jane <jane@acme.com>", "Subject "+id, []string{"INBOX"}, "hello")
			m.ThreadID = id
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": []gmailMessage{m}})
		}
	}))
	defer srv.Close()
	g := &Gmail{Base: srv.URL, Labels: []string{"INBOX", "Label_7"}, LabelNames: map[string]string{"Label_7": "Clients/HDFC"},
		Token: func(context.Context) (string, error) { return "tok", nil }}
	items, complete, err := g.Fetch(context.Background())
	if err != nil || !complete || len(items) != 2 {
		t.Fatalf("items=%d complete=%v err=%v", len(items), complete, err)
	}
	folders := map[string]string{}
	for _, it := range items {
		folders[it.ID] = it.Folder
	}
	if folders["gmail-thread-t1"] != "Inbox" || folders["gmail-thread-t2"] != "Clients/HDFC" {
		t.Errorf("folders: %v", folders)
	}
	if strings.Join(asked, ",") != "INBOX,Label_7" {
		t.Errorf("asked labels: %v", asked)
	}
}

func TestMutedFilter(t *testing.T) {
	in := []store.InboxItem{{Sender: "Jira Bot"}, {Sender: "Jane", FullContent: "--- x ---\nFrom: Jane <jane@noisy.io>\n\nhi"}, {Sender: "Priya"}}
	out := mutedFilter([]string{"jira", "noisy.io"})(in)
	if len(out) != 1 || out[0].Sender != "Priya" {
		t.Fatalf("muted: %+v", out)
	}
	// A client writing To or Cc a muted address is not muted: only who sent it counts.
	client := store.InboxItem{Sender: "Rajvi", FullContent: "--- d ---\nFrom: Rajvi <rajvi@hdfc.bank.in>\nTo: Me <me@equal.in>, Equal Support <support@equal.in>\nCc: bgv <hdfc.bgv@equal.in>\n\nPAN failed"}
	if out := mutedFilter([]string{"support@equal.in", "hdfc.bgv@equal.in"})([]store.InboxItem{client}); len(out) != 1 {
		t.Fatal("a mute matched To/Cc")
	}
	// A thread the muted sender started or last wrote is still muted.
	thread := store.InboxItem{Sender: "Rajvi", FullContent: "--- a ---\nFrom: BGV <hdfc.bgv@equal.in>\n\nreport\n\n--- b ---\nFrom: Rajvi <rajvi@hdfc.bank.in>\nTo: support@equal.in\n\nok"}
	if out := mutedFilter([]string{"hdfc.bgv@equal.in"})([]store.InboxItem{thread}); len(out) != 0 {
		t.Fatal("a thread the muted sender started was kept")
	}
}

func TestSlackReplyAndReact(t *testing.T) {
	if tg, ok := ParseSlackItemID("slack-dm-D123"); !ok || tg.Channel != "D123" || tg.ThreadTS != "" {
		t.Fatalf("dm: %+v", tg)
	}
	if tg, ok := ParseSlackItemID("slack-1790.0012-C9"); !ok || tg.Channel != "C9" || tg.ThreadTS != "1790.0012" {
		t.Fatalf("thread: %+v", tg)
	}
	if _, ok := ParseSlackItemID("gmail-thread-x"); ok {
		t.Fatal("gmail id parsed as slack")
	}
	var posted []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := strings.TrimPrefix(r.URL.Path, "/")
		if r.Method == http.MethodPost {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			body["_method"] = method
			posted = append(posted, body)
			if method == "reactions.add" && body["name"] == "nope" {
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "missing_scope", "needed": "reactions:write"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "ts": "9.9"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "messages": []map[string]any{
			{"user": "UK", "text": "root", "ts": "1.0"}, {"user": "UJ", "text": "latest from them", "ts": "2.0"}, {"user": "UME", "text": "mine", "ts": "3.0"},
		}})
	}))
	defer srv.Close()
	s := &Slack{Base: srv.URL, UserID: "UME", Token: func() (Tokens, error) { return Tokens{AccessToken: "xoxp"}, nil }}
	ctx := context.Background()
	if _, err := s.Reply(ctx, SlackTarget{Channel: "C9", ThreadTS: "1.0"}, "On it"); err != nil {
		t.Fatal(err)
	}
	if err := s.React(ctx, SlackTarget{Channel: "C9", ThreadTS: "1.0"}, ":eyes:"); err != nil {
		t.Fatal(err)
	}
	if posted[0]["_method"] != "chat.postMessage" || posted[0]["thread_ts"] != "1.0" || posted[0]["text"] != "On it" {
		t.Errorf("reply: %v", posted[0])
	}
	if posted[1]["_method"] != "reactions.add" || posted[1]["timestamp"] != "2.0" || posted[1]["name"] != "eyes" {
		t.Errorf("react should target the newest message from someone else: %v", posted[1])
	}
	if err := s.React(ctx, SlackTarget{Channel: "C9"}, "nope"); err == nil || !strings.Contains(err.Error(), "reactions:write") {
		t.Errorf("missing scope should say which: %v", err)
	}
}

func TestGmailThreadKeepsHTMLAndAttachments(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m := gmailMessage{ID: "m1", ThreadID: "t1", LabelIDs: []string{"INBOX"}, InternalDate: "1790000000000"}
		m.Payload.MimeType = "multipart/mixed"
		m.Payload.Headers = []gmailHeader{{"From", "Jane <jane@acme.com>"}, {"To", "me@x.com"}}
		alt := gmailPart{MimeType: "multipart/alternative"}
		plain := gmailPart{MimeType: "text/plain"}
		plain.Body.Data = b64("Hi, table below")
		htmlPart := gmailPart{MimeType: "text/html"}
		htmlPart.Body.Data = b64("<p>Hi,</p><table><tr><td>RH1</td></tr></table>")
		alt.Parts = []gmailPart{plain, htmlPart}
		att := gmailPart{MimeType: "application/pdf", Filename: "offer.pdf", Headers: []gmailHeader{{"Content-Disposition", `attachment; filename="offer.pdf"; size=187607; creation-date="Mon, 28 Sep 2026"`}}}
		att.Body.AttachmentID = "ATT1"
		att.Body.Size = 187607
		m.Payload.Parts = []gmailPart{alt, att}
		_ = json.NewEncoder(w).Encode(map[string]any{"messages": []gmailMessage{m}})
	}))
	defer srv.Close()
	g := &Gmail{Base: srv.URL, Token: func(context.Context) (string, error) { return "t", nil }}
	msgs, err := g.Thread(context.Background(), "t1")
	if err != nil || len(msgs) != 1 {
		t.Fatalf("%v %d", err, len(msgs))
	}
	m := msgs[0]
	if !strings.Contains(m.HTML, "<table>") || m.Text != "Hi, table below" || len(m.Attachments) != 1 || m.Attachments[0].Name != "offer.pdf" || m.Attachments[0].ID != "ATT1" || m.Attachments[0].Size != 187607 || m.To != "me@x.com" {
		t.Fatalf("message: %+v", m)
	}
}

func TestSlackConversationWithFilesAndFileGuard(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "messages": []map[string]any{
			{"user": "UME", "text": "mine", "ts": "3.0"},
			{"user": "UJ", "text": "screenshot", "ts": "2.0", "files": []map[string]any{{"id": "F1", "name": "shot.png", "mimetype": "image/png", "url_private": "https://files.slack.com/x/shot.png", "thumb_720": "https://files.slack.com/x/shot_720.png"}}},
		}})
	}))
	defer srv.Close()
	s := &Slack{Base: srv.URL, UserID: "UME", Token: func() (Tokens, error) { return Tokens{AccessToken: "x"}, nil }}
	msgs, err := s.Conversation(context.Background(), SlackTarget{Channel: "D1"})
	if err != nil || len(msgs) != 2 {
		t.Fatalf("%v %d", err, len(msgs))
	}
	// DM history arrives newest first; the reader wants oldest first.
	if msgs[0].TS != "2.0" || !msgs[1].Mine || msgs[1].Who != "You" || len(msgs[0].Files) != 1 || msgs[0].Files[0].Thumb == "" {
		t.Fatalf("msgs: %+v", msgs)
	}
	for _, bad := range []string{"http://files.slack.com/a", "https://evil.example/a", "https://files.slack.com.evil.io/a", "file:///etc/passwd"} {
		if _, err := s.FetchFile(context.Background(), bad); err == nil {
			t.Errorf("%s should be refused", bad)
		}
	}
}

func TestSlackGroupMarkup(t *testing.T) {
	for in, want := range map[string]string{
		"@here deploying now":       "<!here> deploying now",
		"hi @all, done":             "hi <!channel>, done",
		"ping @Channel":             "ping <!channel>",
		"mail me at a@here.com":     "mail me at a@here.com",
		"already <!here> marked":    "already <!here> marked",
		"@everyone: town hall at 5": "<!everyone>: town hall at 5",
	} {
		if got := groupMarkup(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestSlackRetriesWhenRateLimited(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		if n == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"url":"https://x/"}`))
	}))
	defer srv.Close()
	s := &Slack{Base: srv.URL}
	var out struct{ URL string }
	if err := s.call(context.Background(), "t", "auth.test", nil, &out); err != nil || out.URL != "https://x/" || n != 2 {
		t.Fatalf("err=%v out=%+v calls=%d", err, out, n)
	}
}

// An unsent draft is not a reply: the thread still waits on you, and the
// item says a draft is saved.
func TestGmailDraftIsNotAReply(t *testing.T) {
	them := msg("m1", "Jane Doe <jane@acme.com>", "Contract", []string{"INBOX"}, "Can you sign?")
	draft := msg("m2", "Me <me@x.com>", "Re: Contract", []string{"DRAFT"}, "Signed, see attached")
	it, ok := gmailItem([]gmailMessage{them, draft})
	if !ok || it.Answered || !it.HasDraft || it.ExternalID != "m1" || strings.Contains(it.FullContent, "Signed, see attached") {
		t.Fatalf("draft counted as a reply or shown as the conversation: %+v %v", it, ok)
	}
}
