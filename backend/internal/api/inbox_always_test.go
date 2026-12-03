package api

import (
	"context"
	"encoding/json"
	"net/url"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// "Always show this sender in For you": a person whose mail lands in Other (copied, a list) can be pinned, and from
// then on everything they send counts as yours: in the list, the For you tab and the counts. Only them: another
// sender in the same state stays in Other. Taking it back puts them where they were.
func TestAlwaysShowSenderInForYou(t *testing.T) {
	srv, h := mcpTestServer(t)
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "bhargava@equal.in"})
	mail := func(id, from string) store.InboxItem {
		return store.InboxItem{ID: id, Source: "gmail", Title: id, Sender: from, ExternalID: id, SourceTime: time.Now(), Status: store.InboxPending,
			FullContent: "--- d ---\nFrom: " + from + " <" + from + "@client.com>\nTo: team@equal.in\n\nHello team, an update"}
	}
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{mail("gmail-thread-priya", "priya"), mail("gmail-thread-bob", "bob"), mail("gmail-thread-priya2", "priya")}, true)

	tabs := func() (forYou, other int) {
		var out struct {
			Tabs struct {
				ForYou int `json:"forYou"`
				Other  int `json:"other"`
			} `json:"tabs"`
		}
		res := do(h, "GET", "/api/v1/inbox/page?"+url.Values{"view": {"waiting"}, "tab": {"foryou"}}.Encode(), "", "")
		if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil || res.Code != 200 {
			t.Fatalf("%d %v %s", res.Code, err, res.Body.String())
		}
		return out.Tabs.ForYou, out.Tabs.Other
	}
	if f, o := tabs(); f != 0 || o != 3 {
		t.Fatalf("before: For you %d, Other %d (all three are copied lists, want 0 and 3)", f, o)
	}

	res := do(h, "POST", "/api/v1/inbox/items/gmail-thread-priya/always-for-you", "", `{"on":true}`)
	if res.Code != 200 {
		t.Fatalf("pin: %d %s", res.Code, res.Body.String())
	}
	var pinned struct {
		Sender  string   `json:"sender"`
		Senders []string `json:"senders"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &pinned)
	if pinned.Sender != "priya@client.com" || len(pinned.Senders) != 1 {
		t.Fatalf("pin said %+v", pinned)
	}
	if f, o := tabs(); f != 2 || o != 1 {
		t.Fatalf("pinned: For you %d, Other %d (want Priya's two in For you, Bob's one in Other)", f, o)
	}
	// Pinning twice keeps one entry.
	do(h, "POST", "/api/v1/inbox/items/gmail-thread-priya2/always-for-you", "", `{"on":true}`)
	if got := srv.alwaysSenders(ctx); len(got) != 1 {
		t.Fatalf("pinned twice: %v", got)
	}

	res = do(h, "POST", "/api/v1/inbox/items/gmail-thread-priya/always-for-you", "", `{"on":false}`)
	if res.Code != 200 {
		t.Fatalf("unpin: %d %s", res.Code, res.Body.String())
	}
	if f, o := tabs(); f != 0 || o != 3 {
		t.Fatalf("unpinned: For you %d, Other %d (want back to 0 and 3)", f, o)
	}
	if res := do(h, "POST", "/api/v1/inbox/items/gmail-thread-nope/always-for-you", "", `{"on":true}`); res.Code != 404 {
		t.Fatalf("an item that is not there: %d", res.Code)
	}
}

func TestSenderKey(t *testing.T) {
	cases := []struct {
		name string
		it   store.InboxItem
		want string
	}{
		{"mail: the newest message's sender, lowercased", store.InboxItem{Source: "gmail", FullContent: "--- a ---\nFrom: Old <old@x.com>\n\nhi\n--- b ---\nFrom: Priya <Priya@Client.com>\n\nhello"}, "priya@client.com"},
		{"mail with no From line falls back to the sender field", store.InboxItem{Source: "outlook", Sender: "Ravi <ravi@x.in>"}, "ravi@x.in"},
		{"slack is by name and place", store.InboxItem{Source: "slack", Sender: "Priya Sharma"}, "slack:priya sharma"},
		{"a channel is nobody", store.InboxItem{Source: "slack", Sender: "#general"}, ""},
		{"nobody", store.InboxItem{Source: "gmail"}, ""},
	}
	for _, tc := range cases {
		if got := inbox.SenderKey(tc.it); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
