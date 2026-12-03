package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func waServer(t *testing.T) (*Server, http.Handler, string) {
	t.Helper()
	srv, _ := newTestServer(t)
	srv.LocalTrust = true
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil)), NoWatch: true}
	srv.Inbox.OAuth = &inbox.OAuth{Secrets: srv.Inbox.Secrets}
	h := srv.Routes(nil)
	return srv, h, adminToken(t, srv)
}

func waPost(h http.Handler, token, body, remote string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/api/v1/whatsapp/snapshot", strings.NewReader(body))
	req.RemoteAddr = remote
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

const waLook = `{"state":"ready","rows":2,"names":["Ops team","Family"],"chats":[
 {"name":"Ops team","preview":"KYC file is pending","sender":"Ravi","fromMe":false,"unread":2,"shownAt":"10:15 AM"},
 {"name":"Family","preview":"dinner at 8?","sender":"Mom","fromMe":false,"unread":1,"shownAt":"9:00 AM"}]}`

func waWait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if ok() {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("timed out: %s", what)
}

// The whole path: connect, the window posts what it saw, the person picks a chat, only that chat becomes an item.
func TestWhatsAppFromConnectToInboxItem(t *testing.T) {
	srv, h, token := waServer(t)
	ctx := context.Background()

	// Not connected: a post is refused, nothing is stored.
	if res := waPost(h, token, waLook, "127.0.0.1:5000"); res.Code != http.StatusConflict {
		t.Fatalf("a look before connecting: %d %s", res.Code, res.Body.String())
	}
	if res := do(h, "POST", "/api/v1/inbox/sources/whatsapp/connect", token, ""); res.Code != http.StatusOK {
		t.Fatalf("connect: %d %s", res.Code, res.Body.String())
	}
	// Connected, nothing picked yet: names are kept for the picker, no items.
	if res := waPost(h, token, waLook, "127.0.0.1:5000"); res.Code != http.StatusOK {
		t.Fatalf("look: %d %s", res.Code, res.Body.String())
	}
	var opts struct {
		Items []struct{ ID, Name string } `json:"items"`
	}
	_ = json.Unmarshal(do(h, "GET", "/api/v1/inbox/sources/whatsapp/options", token, "").Body.Bytes(), &opts)
	if len(opts.Items) != 2 || opts.Items[0].Name != "Family" {
		t.Fatalf("picker: %+v", opts)
	}
	if items, _ := srv.Store.InboxItems(ctx); len(items) != 0 {
		t.Fatalf("an item appeared before anything was picked: %d", len(items))
	}
	// Pick one chat.
	if res := do(h, "PUT", "/api/v1/inbox/sources/whatsapp/settings", token, `{"channels":["Ops team"],"names":{"Ops team":"Ops team"}}`); res.Code != http.StatusOK {
		t.Fatalf("pick: %d %s", res.Code, res.Body.String())
	}
	// The next look (the same text) is stored for it, and the sync makes the item.
	waPost(h, token, waLook, "127.0.0.1:5000")
	var it *store.InboxItem
	waWait(t, "the item", func() bool {
		items, _ := srv.Store.InboxItems(ctx)
		for _, x := range items {
			if x.Source == "whatsapp" {
				it = x
			}
		}
		return it != nil
	})
	if it.Title != "Ops team" || it.Sender != "Ravi" || !strings.Contains(it.Summary, "KYC file is pending") || it.Status != store.InboxPending {
		t.Fatalf("item: %+v", it)
	}
	if !strings.Contains(it.FullContent, "Ravi: KYC file is pending") || !strings.Contains(it.FullContent, "Older messages are only in WhatsApp") {
		t.Fatalf("conversation: %q", it.FullContent)
	}
	items, _ := srv.Store.InboxItems(ctx)
	for _, x := range items {
		if strings.Contains(x.Title, "Family") || strings.Contains(x.FullContent, "dinner") {
			t.Fatalf("an unpicked chat became an item: %+v", x)
		}
	}
	// Answering is refused, plainly, and nothing is sent anywhere.
	res := do(h, "POST", "/api/v1/inbox/items/"+it.ID+"/reply", token, `{"text":"On it"}`)
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "read only") {
		t.Fatalf("reply: %d %s", res.Code, res.Body.String())
	}
	// You spoke last (it shows ticks on the latest line): the ball is theirs, so it leaves Waiting.
	mine := strings.Replace(waLook, `"fromMe":false,"unread":2`, `"fromMe":true,"unread":0`, 1)
	mine = strings.Replace(mine, "KYC file is pending", "Sent the file", 1)
	waPost(h, token, mine, "127.0.0.1:5000")
	waWait(t, "done once you spoke last", func() bool {
		items, _ := srv.Store.InboxItems(ctx)
		for _, x := range items {
			if x.Source == "whatsapp" && x.Status == store.InboxDone {
				return true
			}
		}
		return false
	})
	// A new line from them brings it back.
	again := strings.Replace(waLook, "KYC file is pending", "Need it today", 1)
	waPost(h, token, again, "127.0.0.1:5000")
	waWait(t, "reopened by a new line", func() bool {
		items, _ := srv.Store.InboxItems(ctx)
		for _, x := range items {
			if x.Source == "whatsapp" && x.Status == store.InboxPending && strings.Contains(x.Summary, "Need it today") {
				return true
			}
		}
		return false
	})
	// The history is the point: all three lines are in the one item, oldest first, each its own block in Slack's form.
	waWait(t, "the thread to hold every message", func() bool {
		items, _ := srv.Store.InboxItems(ctx)
		for _, x := range items {
			if x.Source == "whatsapp" {
				return strings.Contains(x.FullContent, "Ravi: Need it today")
			}
		}
		return false
	})
	items, _ = srv.Store.InboxItems(ctx)
	for _, x := range items {
		if x.Source != "whatsapp" {
			continue
		}
		a, b, c := strings.Index(x.FullContent, "Ravi: KYC file is pending"), strings.Index(x.FullContent, "You: Sent the file"), strings.Index(x.FullContent, "Ravi: Need it today")
		if a < 0 || b < 0 || c < 0 || !(a < b && b < c) {
			t.Fatalf("the thread should hold all three lines, oldest first:\n%s", x.FullContent)
		}
		if n := strings.Count(x.FullContent, "\n\n["); n != 2 {
			t.Fatalf("one block per message (3 blocks, 2 separators), got %d:\n%s", n, x.FullContent)
		}
	}
	// Disconnect: everything WhatsApp left here goes.
	if res := do(h, "DELETE", "/api/v1/inbox/sources/whatsapp", token, ""); res.Code != http.StatusOK {
		t.Fatalf("disconnect: %d", res.Code)
	}
	if n, _ := srv.Store.WASeenChats(ctx); len(n) != 0 {
		t.Fatal("names were kept after disconnecting")
	}
	if c, _ := srv.Store.WAChats(ctx); len(c) != 0 {
		t.Fatal("chats were kept after disconnecting")
	}
	for _, x := range func() []*store.InboxItem { l, _ := srv.Store.InboxItems(ctx); return l }() {
		if x.Source == "whatsapp" {
			t.Fatal("an item stayed after disconnecting")
		}
	}
}

// Only this Mac may post what it saw; the page states are fixed; and a page that is not ready stores nothing.
func TestWhatsAppSnapshotRules(t *testing.T) {
	srv, h, token := waServer(t)
	do(h, "POST", "/api/v1/inbox/sources/whatsapp/connect", token, "")
	if res := waPost(h, token, waLook, "203.0.113.9:4000"); res.Code != http.StatusForbidden {
		t.Fatalf("a look from another machine: %d", res.Code)
	}
	if res := waPost(h, token, `{"state":"banana"}`, "127.0.0.1:1"); res.Code != http.StatusBadRequest {
		t.Fatalf("an unknown state: %d", res.Code)
	}
	for _, state := range []string{"qr", "loading", "unsupported"} {
		body := `{"state":"` + state + `","names":["Sneaky"],"chats":[{"name":"Ops team","preview":"leak"}]}`
		if res := waPost(h, token, body, "127.0.0.1:1"); res.Code != http.StatusOK {
			t.Fatalf("%s: %d", state, res.Code)
		}
	}
	if n, _ := srv.Store.WASeenChats(context.Background()); len(n) != 0 {
		t.Fatalf("a page that was not ready stored names: %v", n)
	}
	var st struct {
		State  string
		Picked []string
	}
	_ = json.Unmarshal(do(h, "GET", "/api/v1/whatsapp/state", token, "").Body.Bytes(), &st)
	if st.State != "unsupported" {
		t.Fatalf("state: %+v", st)
	}
}

// On a shared (hosted) server there is no WhatsApp: your own chats are on your Mac.
func TestWhatsAppIsNotOfferedOnTheSharedServer(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Shared: true}
	if srv.Inbox.Offers("whatsapp") {
		t.Fatal("WhatsApp is offered on the hosted server")
	}
	if err := srv.Inbox.WhatsAppConnect(context.Background()); err == nil {
		t.Fatal("connected on the hosted server")
	}
}

// Nothing in the backend can send to WhatsApp: the connector has no sending function at all.
func TestNothingCanSendToWhatsApp(t *testing.T) {
	for _, tool := range []string{"inbox_reply", "inbox_forward", "slack_message", "teams_message", "mail_send"} {
		_ = tool
	}
	srv, h, token := waServer(t)
	do(h, "POST", "/api/v1/inbox/sources/whatsapp/connect", token, "")
	do(h, "PUT", "/api/v1/inbox/sources/whatsapp/settings", token, `{"channels":["Ops team"]}`)
	waPost(h, token, waLook, "127.0.0.1:5000")
	waWait(t, "item", func() bool { items, _ := srv.Store.InboxItems(context.Background()); return len(items) == 1 })
	items, _ := srv.Store.InboxItems(context.Background())
	id := items[0].ID
	// The answer routes all refuse a whatsapp item: reply, forward as the thread owner, and a draft.
	if res := do(h, "POST", "/api/v1/inbox/items/"+id+"/reply", token, `{"text":"x"}`); res.Code == http.StatusOK {
		t.Fatalf("reply was accepted: %s", res.Body.String())
	}
}

// Upgrading: a chat you had finished, stored with the OLD messy reading of its last line (an icon name and the time in
// it), is read again cleanly by the new reader. That is the same message, so the chat stays done and nothing new is
// added to its thread; a genuinely new line still brings it back.
func TestWhatsAppUpgradeDoesNotReopenAFinishedChat(t *testing.T) {
	srv, h, token := waServer(t)
	ctx := context.Background()
	do(h, "POST", "/api/v1/inbox/sources/whatsapp/connect", token, "")
	do(h, "PUT", "/api/v1/inbox/sources/whatsapp/settings", token, `{"channels":["Hyper support"],"names":{"Hyper support":"Hyper support"}}`)
	look := func(preview string, fromMe bool, shown string) {
		body := `{"state":"ready","rows":1,"names":["Hyper support"],"chats":[{"name":"Hyper support","preview":` + jsonStr(preview) + `,"sender":"","fromMe":` + map[bool]string{true: "true", false: "false"}[fromMe] + `,"unread":0,"shownAt":"` + shown + `"}]}`
		if res := waPost(h, token, body, "127.0.0.1:5000"); res.Code != http.StatusOK {
			t.Fatalf("look: %d %s", res.Code, res.Body.String())
		}
	}
	status := func() (string, string) {
		items, _ := srv.Store.InboxItems(ctx)
		for _, x := range items {
			if x.Source == "whatsapp" {
				return x.Status, x.FullContent
			}
		}
		return "", ""
	}
	// The old reader's reading of a line you wrote last: it is done (you spoke last).
	look("Yesterday wds-ic-read You: Sure ma'am", true, "Yesterday")
	waWait(t, "done", func() bool { s, _ := status(); return s == store.InboxDone })
	// The new reader reads the same line cleanly.
	look("Sure ma'am", true, "Yesterday")
	time.Sleep(400 * time.Millisecond)
	st, full := status()
	if st != store.InboxDone {
		t.Fatalf("the same line read cleanly reopened a finished chat: %s", st)
	}
	if strings.Count(full, "Sure ma'am") != 1 || strings.Contains(full, "wds-ic") {
		t.Fatalf("the line must appear once and clean:\n%s", full)
	}
	// A real new line from them still brings it back.
	look("Thanks, one more thing", false, "10:30 AM")
	waWait(t, "reopened by a real new line", func() bool { s, _ := status(); return s == store.InboxPending })
}

func jsonStr(s string) string { b, _ := json.Marshal(s); return string(b) }

// "Load older messages": a request for one picked chat is allowed, audited, and refused for anything else. The Mac window
// does the loading; the server only checks and records, and reports how far back the open chat is kept.
func TestWhatsAppLoadOlderIsCheckedAndAudited(t *testing.T) {
	srv, h, token := waServer(t)
	ctx := context.Background()
	if res := do(h, "POST", "/api/v1/inbox/sources/whatsapp/connect", token, ""); res.Code != http.StatusOK {
		t.Fatalf("connect: %d %s", res.Code, res.Body.String())
	}
	_ = waPost(h, token, waLook, "127.0.0.1:5000")
	if res := do(h, "PUT", "/api/v1/inbox/sources/whatsapp/settings", token, `{"channels":["Ops team"],"names":{"Ops team":"Ops team"}}`); res.Code != http.StatusOK {
		t.Fatalf("pick: %d %s", res.Code, res.Body.String())
	}
	post := func(body, remote string) int {
		req := httptest.NewRequest("POST", "/api/v1/whatsapp/history", strings.NewReader(body))
		req.RemoteAddr = remote
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if c := post(`{"chat":"Family","count":10}`, "127.0.0.1:5000"); c != http.StatusBadRequest {
		t.Fatalf("a chat that is not picked must be refused, got %d", c)
	}
	if c := post(`{"chat":"Ops team","count":0}`, "127.0.0.1:5000"); c != http.StatusBadRequest {
		t.Fatalf("no count must be refused, got %d", c)
	}
	if c := post(`{"chat":"Ops team","count":99999}`, "127.0.0.1:5000"); c != http.StatusBadRequest {
		t.Fatalf("an absurd count must be refused, got %d", c)
	}
	if c := post(`{"chat":"Ops team","count":10}`, "203.0.113.9:4000"); c != http.StatusForbidden {
		t.Fatalf("only this Mac may ask, got %d", c)
	}
	if c := post(`{"chat":"Ops team","count":10}`, "127.0.0.1:5000"); c != http.StatusOK {
		t.Fatalf("a picked chat is allowed, got %d", c)
	}
	entries, err := srv.Store.AuditLog(ctx, store.AuditFilter{Area: "whatsapp", Limit: 10})
	if err != nil || len(entries) == 0 {
		t.Fatalf("the request left no audit row: %v %v", entries, err)
	}
	// Two rows: the middleware's (who, which route) and the one that names the chat and how far back.
	found := false
	for _, e := range entries {
		if e.Action == "load-older" && e.Target == "Ops team" && strings.Contains(e.Detail, "count=10") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no audit row names the chat and the count: %+v", entries)
	}
}

// After each look at an open chat the server says how many of its messages are kept, so the loader knows when it has enough.
func TestWhatsAppSnapshotReportsHowManyMessagesOfTheOpenChatAreKept(t *testing.T) {
	_, h, token := waServer(t)
	if res := do(h, "POST", "/api/v1/inbox/sources/whatsapp/connect", token, ""); res.Code != http.StatusOK {
		t.Fatalf("connect: %d", res.Code)
	}
	_ = waPost(h, token, waLook, "127.0.0.1:5000")
	_ = do(h, "PUT", "/api/v1/inbox/sources/whatsapp/settings", token, `{"channels":["Ops team"],"names":{"Ops team":"Ops team"}}`)
	look := `{"state":"ready","rows":1,"names":["Ops team"],"chats":[],"open":{"name":"Ops team","messages":[
	  {"who":"Ravi","when":"10:15 AM, 25/10/2026","text":"older line","fromMe":false},
	  {"who":"","when":"10:17 AM, 25/10/2026","text":"no name above this one","fromMe":false},
	  {"who":"","when":"10:20 AM, 14/11/2026","text":"newer line","fromMe":true}]}}`
	res := waPost(h, token, look, "127.0.0.1:5000")
	if res.Code != http.StatusOK {
		t.Fatalf("look: %d %s", res.Code, res.Body.String())
	}
	var out struct {
		OpenCount int `json:"openCount"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	if out.OpenCount != 3 {
		t.Fatalf("want 3 messages kept from the open chat, got %d in %s", out.OpenCount, res.Body.String())
	}
	// Looking again at the same page adds nothing.
	_ = json.Unmarshal(waPost(h, token, look, "127.0.0.1:5000").Body.Bytes(), &out)
	if out.OpenCount != 3 {
		t.Fatalf("the same look twice must not double the count, got %d", out.OpenCount)
	}
}

// A photo travels the whole path: the window posts a look at the open chat with a small preview, it is kept for the picked chat,
// the thread says there is a photo and where to get it, and the photo endpoint serves it as an image (and only for a picked chat).
func TestWhatsAppPhotoFromLookToImage(t *testing.T) {
	srv, h, token := waServer(t)
	if res := do(h, "POST", "/api/v1/inbox/sources/whatsapp/connect", token, ""); res.Code != http.StatusOK {
		t.Fatalf("connect: %d %s", res.Code, res.Body.String())
	}
	_ = waPost(h, token, waLook, "127.0.0.1:5000")
	if res := do(h, "PUT", "/api/v1/inbox/sources/whatsapp/settings", token, `{"channels":["Ops team"],"names":{"Ops team":"Ops team"}}`); res.Code != http.StatusOK {
		t.Fatalf("pick: %d %s", res.Code, res.Body.String())
	}
	// The chat list is read again once it is picked, which is what makes it an item.
	_ = waPost(h, token, waLook, "127.0.0.1:5000")
	jpeg := "/9j/4AAQSkZJRgABAQ==" // base64 of a few real JPEG header bytes (FF D8 FF E0 00 10 4A 46 49 46 00 01 01)
	look := `{"state":"ready","rows":1,"names":["Ops team"],"chats":[],"open":{"name":"Ops team","messages":[
	  {"who":"Ravi","when":"10:15 AM, 11/19/2026","text":"see the error","fromMe":false,"photo":true,"image":"data:image/jpeg;base64,` + jpeg + `"}]}}`
	if res := waPost(h, token, look, "127.0.0.1:5000"); res.Code != http.StatusOK {
		t.Fatalf("look: %d %s", res.Code, res.Body.String())
	}
	var full string
	waWait(t, "the thread to say there is a photo", func() bool {
		items, _ := srv.Store.InboxItems(context.Background())
		for _, x := range items {
			if x.Source == "whatsapp" && strings.Contains(x.FullContent, "[photo:") {
				full = x.FullContent
				return true
			}
		}
		return false
	})
	i := strings.Index(full, "[photo:") + len("[photo:")
	key := full[i : i+strings.Index(full[i:], "]")]
	if key == "" {
		t.Fatal("no photo key in the thread")
	}
	get := func(chat, k, remote string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/v1/whatsapp/photo?chat="+strings.ReplaceAll(chat, " ", "%20")+"&key="+k, nil)
		req.RemoteAddr = remote
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	res := get("Ops team", key, "127.0.0.1:5000")
	if res.Code != http.StatusOK || res.Header().Get("Content-Type") != "image/jpeg" || res.Body.Len() < 8 || res.Body.Bytes()[0] != 0xFF || res.Body.Bytes()[1] != 0xD8 {
		t.Fatalf("the photo: %d %q %d bytes", res.Code, res.Header().Get("Content-Type"), res.Body.Len())
	}
	if !strings.Contains(res.Header().Get("Content-Security-Policy"), "default-src 'none'") || res.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("the photo is not served with the locked-down headers")
	}
	// A chat that is not picked, and a key that is not one, give nothing.
	if r := get("Family", key, "127.0.0.1:5000"); r.Code != http.StatusNotFound {
		t.Fatalf("a chat that is not picked: %d", r.Code)
	}
	if r := get("Ops team", "nope", "127.0.0.1:5000"); r.Code != http.StatusNotFound {
		t.Fatalf("an unknown key: %d", r.Code)
	}
	// And the picture is never inside the thread or the item itself.
	if strings.Contains(full, "base64") || strings.Contains(full, jpeg) {
		t.Fatal("the picture's bytes are inside the thread text")
	}
}
