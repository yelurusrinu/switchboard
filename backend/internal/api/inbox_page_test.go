package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// The page endpoint must say the same as filtering the whole list: what is in a view, a tab, an account, a
// folder or a search, in which order, how many in all and how many on each day. Every query below is checked
// against a plain filter of GET /inbox, over a mixed set.

type pageOut struct {
	Items  []store.InboxItem `json:"items"`
	Total  int               `json:"total"`
	Offset int               `json:"offset"`
	Limit  int               `json:"limit"`
	Days   []pageDay         `json:"days"`
	Tabs   pageTabs          `json:"tabs"`
}

func seedPageServer(t *testing.T) (http.Handler, string, []store.InboxItem) {
	t.Helper()
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	srv.Inbox.OAuth = &inbox.OAuth{Secrets: srv.Inbox.Secrets}
	handler := srv.Routes(nil)
	token := adminToken(t, srv)
	ctx := context.Background()
	base := time.Date(2026, 10, 28, 20, 30, 0, 0, time.UTC) // 20:30 UTC: already the next day at +05:30
	// Mail to this account is "to you"; mail that opens "Hi Asha," is addressed to you.
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail", Account: "asha@x.in"})
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail~2", Account: "support@x.in"})
	var gm, gm2, sl []store.InboxItem
	for i := 0; i < 60; i++ {
		it := store.InboxItem{
			ID: fmt.Sprintf("gmail-thread-a%03d", i), Source: "gmail", Conn: "gmail", Title: fmt.Sprintf("Mail %03d about report", i), Sender: "Priya",
			ExternalID: fmt.Sprintf("m%d", i), SourceTime: base.Add(-time.Duration(i) * 7 * time.Hour), Priority: "medium",
			FullContent: "From: Priya <p@x.in>\nTo: asha@x.in\n\nbody " + fmt.Sprint(i),
		}
		if i%7 == 0 {
			it.FullContent = "From: Priya <p@x.in>\nTo: team@x.in\n\nHi Asha,\n\ncan you look at this " + fmt.Sprint(i)
		}
		if i%11 == 0 {
			it.FullContent = "From: Priya <p@x.in>\nTo: team@x.in\n\nthe numbers, as asha said, are final " + fmt.Sprint(i)
		}
		if i%3 == 0 {
			it.Folder = "Important"
		}
		if i%5 == 0 {
			it.Starred = true
		}
		if i%4 == 0 {
			it.FullContent = "From: no-reply@x.in\n\nunsubscribe here"
		}
		gm = append(gm, it)
	}
	for i := 0; i < 25; i++ {
		gm2 = append(gm2, store.InboxItem{
			ID: fmt.Sprintf("gmail-thread-b%03d~2", i), Source: "gmail", Conn: "gmail~2", Title: fmt.Sprintf("Support %03d", i), Sender: "Ravi",
			ExternalID: fmt.Sprintf("s%d", i), SourceTime: base.Add(-time.Duration(i) * 11 * time.Hour), Priority: "medium",
			FullContent: "From: Ravi <r@y.in>\n\nsupport body",
		})
	}
	for i := 0; i < 15; i++ {
		ch := "#general"
		if i%2 == 0 {
			ch = "Direct message"
		}
		sl = append(sl, store.InboxItem{
			ID: fmt.Sprintf("slack-%03d", i), Source: "slack", Conn: "slack", Title: fmt.Sprintf("Slack %03d", i), Sender: "Maya", Channel: ch,
			ExternalID: fmt.Sprintf("k%d", i), SourceTime: base.Add(-time.Duration(i) * 5 * time.Hour), Priority: "medium",
		})
	}
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", gm, true)
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail~2", gm2, true)
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "slack", sl, true)
	// Statuses: some done, some snoozed, some read.
	done, snoozed, read := store.InboxDone, store.InboxSnoozed, true
	until := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	for i := 0; i < 60; i += 6 {
		_, _ = srv.Store.PatchInboxItem(ctx, fmt.Sprintf("gmail-thread-a%03d", i), store.InboxPatch{Status: &done})
	}
	for i := 1; i < 60; i += 9 {
		_, _ = srv.Store.PatchInboxItem(ctx, fmt.Sprintf("gmail-thread-a%03d", i), store.InboxPatch{Status: &snoozed, SnoozeUntil: &until})
	}
	for i := 0; i < 60; i += 2 {
		_, _ = srv.Store.PatchInboxItem(ctx, fmt.Sprintf("gmail-thread-a%03d", i), store.InboxPatch{Read: &read})
	}
	var whole struct {
		Items []store.InboxItem `json:"items"`
	}
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox", token, "").Body.Bytes(), &whole)
	if len(whole.Items) != 100 {
		t.Fatalf("seeded %d items, want 100", len(whole.Items))
	}
	var you, mentioned int
	for _, it := range whole.Items {
		if it.Addressed {
			you++
		} else if it.Mentioned {
			mentioned++
		}
	}
	if you == 0 || mentioned == 0 {
		t.Fatalf("the seed has no mail in the You tab (%d) or Mentions tab (%d): the tab tests would prove nothing", you, mentioned)
	}
	return handler, token, whole.Items
}

func getPage(t *testing.T, h http.Handler, token string, q url.Values) pageOut {
	t.Helper()
	res := do(h, "GET", "/api/v1/inbox/page?"+q.Encode(), token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("page %v: %d %s", q, res.Code, res.Body.String())
	}
	var out pageOut
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func itemIDs(items []store.InboxItem) []string {
	out := make([]string, 0, len(items))
	for _, i := range items {
		out = append(out, i.ID)
	}
	return out
}

func TestInboxPageMatchesFilteringTheWholeList(t *testing.T) {
	h, token, whole := seedPageServer(t)
	// What each view holds, written out here on purpose and not by calling the code under test.
	view := func(v string) func(store.InboxItem) bool {
		return func(i store.InboxItem) bool {
			switch v {
			case "waiting":
				return i.Status == "pending"
			case "done":
				return i.Status == "done"
			case "snoozed":
				return i.Status == "snoozed"
			case "saved":
				return i.Starred
			}
			return false
		}
	}
	// The folder a message shows under: a Gmail message with no label is in Inbox; Slack direct messages are
	// "Direct messages"; other Slack is "Mentions".
	folder := func(i store.InboxItem) string {
		if i.Folder != "" {
			return i.Folder
		}
		if i.Source == "gmail" || i.Source == "outlook" {
			return "Inbox"
		}
		if i.Channel == "Direct message" {
			return "Direct messages"
		}
		return "Mentions"
	}
	type c struct {
		name string
		q    url.Values
		keep func(store.InboxItem) bool
	}
	and := func(fs ...func(store.InboxItem) bool) func(store.InboxItem) bool {
		return func(i store.InboxItem) bool {
			for _, f := range fs {
				if !f(i) {
					return false
				}
			}
			return true
		}
	}
	cases := []c{
		{"waiting", url.Values{"view": {"waiting"}}, view("waiting")},
		{"done", url.Values{"view": {"done"}}, view("done")},
		{"snoozed", url.Values{"view": {"snoozed"}}, view("snoozed")},
		{"saved (starred, any status)", url.Values{"view": {"saved"}}, view("saved")},
		{"one account", url.Values{"view": {"waiting"}, "conn": {"gmail~2"}}, and(view("waiting"), func(i store.InboxItem) bool { return i.Conn == "gmail~2" })},
		{"one source", url.Values{"view": {"waiting"}, "source": {"slack"}}, and(view("waiting"), func(i store.InboxItem) bool { return i.Source == "slack" })},
		{"a folder", url.Values{"view": {"waiting"}, "conn": {"gmail"}, "folder": {"Important"}}, and(view("waiting"), func(i store.InboxItem) bool { return i.Conn == "gmail" && folder(i) == "Important" })},
		{"direct messages folder", url.Values{"view": {"waiting"}, "source": {"slack"}, "folder": {"Direct messages"}}, and(view("waiting"), func(i store.InboxItem) bool { return i.Source == "slack" && folder(i) == "Direct messages" })},
		{"gmail default folder is Inbox", url.Values{"view": {"waiting"}, "conn": {"gmail"}, "folder": {"Inbox"}}, and(view("waiting"), func(i store.InboxItem) bool { return i.Conn == "gmail" && folder(i) == "Inbox" })},
		{"tab you", url.Values{"view": {"waiting"}, "tab": {"you"}}, and(view("waiting"), func(i store.InboxItem) bool { return i.Addressed })},
		{"tab mentions", url.Values{"view": {"waiting"}, "tab": {"mentions"}}, and(view("waiting"), func(i store.InboxItem) bool { return i.Mentioned && !i.Addressed })},
		{"tab foryou is You and Mentions together", url.Values{"view": {"waiting"}, "tab": {"foryou"}}, and(view("waiting"), func(i store.InboxItem) bool { return i.Addressed || i.Mentioned })},
		{"tab other", url.Values{"view": {"waiting"}, "tab": {"other"}}, and(view("waiting"), func(i store.InboxItem) bool { return !i.Mentioned && !i.Addressed })},
		{"tab other, kind automated", url.Values{"view": {"waiting"}, "tab": {"other"}, "kind": {"automated"}}, and(view("waiting"), func(i store.InboxItem) bool { return !i.Mentioned && !i.Addressed && i.Kind == "automated" })},
		{"search over the view", url.Values{"view": {"waiting"}, "q": {"report"}}, and(view("waiting"), func(i store.InboxItem) bool { return strings.Contains(strings.ToLower(i.Title), "report") })},
		{"search with an operator", url.Values{"view": {"waiting"}, "q": {"from:ravi"}}, and(view("waiting"), func(i store.InboxItem) bool { return strings.Contains(strings.ToLower(i.Sender), "ravi") })},
		{"unread", url.Values{"view": {"waiting"}, "q": {"is:unread"}}, and(view("waiting"), func(i store.InboxItem) bool { return !i.Read })},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var want []store.InboxItem
			for _, i := range whole {
				if tc.keep(i) {
					want = append(want, i)
				}
			}
			sort.SliceStable(want, func(a, b int) bool { return want[a].SourceTime.After(want[b].SourceTime) })
			tc.q.Set("limit", "500")
			got := getPage(t, h, token, tc.q)
			if got.Total != len(want) || fmt.Sprint(itemIDs(got.Items)) != fmt.Sprint(itemIDs(want)) {
				t.Fatalf("total %d (want %d)\n got %v\nwant %v", got.Total, len(want), itemIDs(got.Items), itemIDs(want))
			}
			sum := 0
			for _, d := range got.Days {
				sum += d.Count
			}
			if sum != len(want) {
				t.Fatalf("the day counts add up to %d, not %d", sum, len(want))
			}
		})
	}
}

func TestInboxPageCutsAtTheLimitAndSaysHowManyThereAre(t *testing.T) {
	h, token, _ := seedPageServer(t)
	all := getPage(t, h, token, url.Values{"view": {"waiting"}, "limit": {"500"}})
	if all.Total < 30 {
		t.Fatalf("test needs more waiting items: %d", all.Total)
	}
	p1 := getPage(t, h, token, url.Values{"view": {"waiting"}, "limit": {"10"}})
	p2 := getPage(t, h, token, url.Values{"view": {"waiting"}, "limit": {"10"}, "offset": {"10"}})
	last := getPage(t, h, token, url.Values{"view": {"waiting"}, "limit": {"10"}, "offset": {fmt.Sprint(all.Total - 4)}})
	if len(p1.Items) != 10 || len(p2.Items) != 10 {
		t.Fatalf("pages hold %d and %d, want 10 each", len(p1.Items), len(p2.Items))
	}
	if p1.Total != all.Total || p2.Total != all.Total {
		t.Fatalf("a page must say how many there are in all: %d, %d, want %d", p1.Total, p2.Total, all.Total)
	}
	want := itemIDs(all.Items)
	if fmt.Sprint(itemIDs(p1.Items)) != fmt.Sprint(want[:10]) || fmt.Sprint(itemIDs(p2.Items)) != fmt.Sprint(want[10:20]) {
		t.Fatal("pages are not consecutive slices of the same ordered list")
	}
	if len(last.Items) != 4 || last.Total != all.Total {
		t.Fatalf("the last page holds %d of %d", len(last.Items), last.Total)
	}
	beyond := getPage(t, h, token, url.Values{"view": {"waiting"}, "limit": {"10"}, "offset": {"9999"}})
	if len(beyond.Items) != 0 || beyond.Total != all.Total {
		t.Fatalf("past the end: %d items, total %d", len(beyond.Items), beyond.Total)
	}
	// Day counts cover the whole view, not just the page.
	sumAll, sumP1 := 0, 0
	for _, d := range all.Days {
		sumAll += d.Count
	}
	for _, d := range p1.Days {
		sumP1 += d.Count
	}
	if sumP1 != all.Total || sumAll != all.Total {
		t.Fatalf("day counts add up to %d / %d, want %d on every page", sumP1, sumAll, all.Total)
	}
}

func TestInboxPageDaysFollowTheCallersTimeZone(t *testing.T) {
	h, token, _ := seedPageServer(t)
	utc := getPage(t, h, token, url.Values{"view": {"waiting"}, "limit": {"500"}, "tz": {"0"}})
	ist := getPage(t, h, token, url.Values{"view": {"waiting"}, "limit": {"500"}, "tz": {"330"}})
	if fmt.Sprint(utc.Days) == fmt.Sprint(ist.Days) {
		t.Fatalf("the same days in UTC and at +05:30 (items sit at 20:30 UTC): %v", utc.Days)
	}
	if utc.Days[0].Day != "2026-10-28" || ist.Days[0].Day != "2026-10-29" {
		t.Fatalf("newest day: UTC %s, +05:30 %s", utc.Days[0].Day, ist.Days[0].Day)
	}
}

func TestInboxPageTabCountsAreOfTheWholeViewBeforeTheTab(t *testing.T) {
	h, token, whole := seedPageServer(t)
	plain := getPage(t, h, token, url.Values{"view": {"waiting"}, "limit": {"5"}})
	other := getPage(t, h, token, url.Values{"view": {"waiting"}, "limit": {"5"}, "tab": {"other"}})
	var want pageTabs
	want.Kinds = map[string]int{}
	var waiting []*store.InboxItem
	for i := range whole {
		if inboxInView(&whole[i], "waiting") {
			waiting = append(waiting, &whole[i])
		}
	}
	want = pageTabCounts(waiting)
	for name, got := range map[string]pageTabs{"all tab": plain.Tabs, "other tab": other.Tabs} {
		if got.All != want.All || got.You != want.You || got.Mentions != want.Mentions || got.ForYou != want.ForYou || got.Other != want.Other || fmt.Sprint(got.Kinds) != fmt.Sprint(want.Kinds) {
			t.Fatalf("%s: tab counts %+v, want %+v", name, got, want)
		}
		// The simple Inbox's For you is You and Mentions together, so the two tabs add up to everything waiting.
		if got.ForYou != got.You+got.Mentions || got.ForYou+got.Other != got.All {
			t.Fatalf("%s: forYou %d should be you %d + mentions %d, and forYou + other %d should be all %d", name, got.ForYou, got.You, got.Mentions, got.Other, got.All)
		}
	}
	foryou := getPage(t, h, token, url.Values{"view": {"waiting"}, "limit": {"5"}, "tab": {"foryou"}})
	if foryou.Total != want.ForYou {
		t.Fatalf("the For you tab holds %d, the count says %d", foryou.Total, want.ForYou)
	}
	if other.Total != want.Other {
		t.Fatalf("the Other tab holds %d, the count says %d", other.Total, want.Other)
	}
}

func TestInboxCountsMatchCountingTheWholeList(t *testing.T) {
	h, token, whole := seedPageServer(t)
	var out struct {
		Views map[string]*viewCount `json:"views"`
	}
	_ = json.Unmarshal(do(h, "GET", "/api/v1/inbox/counts", token, "").Body.Bytes(), &out)
	for _, v := range []string{"waiting", "done", "snoozed", "saved"} {
		total, unread := 0, 0
		perConn := map[string]int{}
		perFolder := map[string]int{}
		for i := range whole {
			it := &whole[i]
			if !inboxInView(it, v) {
				continue
			}
			total++
			if !it.Read {
				unread++
			}
			perConn[inboxConnOf(it)]++
			perFolder[inboxConnOf(it)+"|"+inboxFolderOf(it)]++
		}
		got := out.Views[v]
		if got == nil || got.Total != total || got.Unread != unread {
			t.Fatalf("%s: counted %+v, want %d (%d unread)", v, got, total, unread)
		}
		for conn, n := range perConn {
			if got.Conns[conn] == nil || got.Conns[conn].Total != n {
				t.Fatalf("%s %s: counted %v, want %d", v, conn, got.Conns[conn], n)
			}
		}
		for k, n := range perFolder {
			conn, folder, _ := strings.Cut(k, "|")
			if got.Conns[conn].Folders[folder].Total != n {
				t.Fatalf("%s %s %s: counted %d, want %d", v, conn, folder, got.Conns[conn].Folders[folder].Total, n)
			}
		}
	}
}

func TestInboxItemByID(t *testing.T) {
	h, token, _ := seedPageServer(t)
	res := do(h, "GET", "/api/v1/inbox/items/gmail-thread-b003~2", token, "")
	var it store.InboxItem
	_ = json.Unmarshal(res.Body.Bytes(), &it)
	if res.Code != http.StatusOK || it.ID != "gmail-thread-b003~2" || it.Kind == "" {
		t.Fatalf("%d %+v", res.Code, it)
	}
	if res := do(h, "GET", "/api/v1/inbox/items/nope", token, ""); res.Code != http.StatusNotFound {
		t.Fatalf("unknown item: %d", res.Code)
	}
}

// A caller cannot ask for a whole mailbox in one go: the limit has a ceiling, and no limit means a normal page.
func TestInboxPageLimitHasACeilingAndADefault(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	srv.Inbox.OAuth = &inbox.OAuth{Secrets: srv.Inbox.Secrets}
	h := srv.Routes(nil)
	token := adminToken(t, srv)
	var many []store.InboxItem
	for i := 0; i < pageMax+40; i++ {
		many = append(many, store.InboxItem{ID: fmt.Sprintf("gmail-thread-z%04d", i), Source: "gmail", Conn: "gmail", Title: "x", ExternalID: fmt.Sprint(i), SourceTime: time.Now().Add(-time.Duration(i) * time.Minute), Priority: "medium"})
	}
	_, _, _ = srv.Store.UpsertInboxItems(context.Background(), "gmail", many, true)
	big := getPage(t, h, token, url.Values{"view": {"waiting"}, "limit": {"100000"}})
	if len(big.Items) != pageMax || big.Limit != pageMax || big.Total != pageMax+40 {
		t.Fatalf("a huge limit gave %d items (limit %d, total %d), want %d", len(big.Items), big.Limit, big.Total, pageMax)
	}
	def := getPage(t, h, token, url.Values{"view": {"waiting"}})
	if len(def.Items) != pageDefault || def.Limit != pageDefault {
		t.Fatalf("no limit gave %d items, want %d", len(def.Items), pageDefault)
	}
}

// The state answer names the accounts and carries no message at all.
func TestInboxStateHasTheAccountsAndNoMessages(t *testing.T) {
	h, token, _ := seedPageServer(t)
	res := do(h, "GET", "/api/v1/inbox/state", token, "")
	var out map[string]json.RawMessage
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	if res.Code != http.StatusOK || string(out["available"]) != "true" {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	if _, has := out["items"]; has {
		t.Fatal("the state answer carries messages")
	}
	var sources []struct {
		Source, Conn string
		Connected    bool
	}
	_ = json.Unmarshal(out["sources"], &sources)
	found := map[string]bool{}
	for _, s := range sources {
		if s.Connected {
			found[s.Conn] = true
		}
	}
	if !found["gmail"] || !found["gmail~2"] {
		t.Fatalf("connected accounts: %v", found)
	}
	if res.Body.Len() > 20000 {
		t.Fatalf("the state answer is %d bytes", res.Body.Len())
	}
}

// The brief's three lists are what the web's buildDigest made of the whole list, now worked out on the server.
func TestInboxBriefListsWhatTheDigestHad(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	srv.Inbox.OAuth = &inbox.OAuth{Secrets: srv.Inbox.Secrets}
	h := srv.Routes(nil)
	token := adminToken(t, srv)
	ctx := context.Background()
	now := time.Now()
	old := now.Add(-72 * time.Hour)
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "slack", []store.InboxItem{
		{ID: "slack-new", Source: "slack", Conn: "slack", Title: "new", ExternalID: "1", SourceTime: now.Add(-time.Hour), Priority: "medium"},
		{ID: "slack-old", Source: "slack", Conn: "slack", Title: "old", ExternalID: "2", SourceTime: old, Priority: "medium"},
		{ID: "slack-hot", Source: "slack", Conn: "slack", Title: "hot", ExternalID: "3", SourceTime: old, Priority: "high"},
	}, true)
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{
		{ID: "gmail-thread-flag", Source: "gmail", Conn: "gmail", Title: "flagged by gmail", ExternalID: "4", SourceTime: old, Priority: "high"},
		// A sync that finds you wrote last keeps it as done, awaiting their reply, from that message's time.
		{ID: "gmail-thread-sent", Source: "gmail", Conn: "gmail", Title: "I wrote last", ExternalID: "5", SourceTime: old, Priority: "medium", Answered: true},
		// Wrote last only a day ago: not yet "waiting for 2+ days".
		{ID: "gmail-thread-fresh", Source: "gmail", Conn: "gmail", Title: "I wrote last, yesterday", ExternalID: "6", SourceTime: now.Add(-24 * time.Hour), Priority: "medium", Answered: true},
	}, true)
	var out struct {
		Overnight, Urgent, WaitingOnOthers []store.InboxItem
	}
	res := do(h, "GET", "/api/v1/inbox/brief?tz=0", token, "")
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	has := func(list []store.InboxItem, id string) bool {
		for _, i := range list {
			if i.ID == id {
				return true
			}
		}
		return false
	}
	if !has(out.Overnight, "slack-new") || has(out.Overnight, "slack-old") {
		t.Fatalf("overnight: %v", itemIDs(out.Overnight))
	}
	if !has(out.Urgent, "slack-hot") {
		t.Fatalf("urgent lacks a high-priority chat: %v", itemIDs(out.Urgent))
	}
	if has(out.Urgent, "gmail-thread-flag") {
		t.Fatalf("Gmail's own important flag alone must not make it urgent: %v", itemIDs(out.Urgent))
	}
	if !has(out.WaitingOnOthers, "gmail-thread-sent") || len(out.WaitingOnOthers) != 1 {
		t.Fatalf("waiting on others: %v", itemIDs(out.WaitingOnOthers))
	}
}

func TestInboxItemByTask(t *testing.T) {
	h, token, _ := seedPageServer(t)
	_, _ = do(h, "POST", "/api/v1/inbox/items/gmail-thread-b003~2/task", token, ""), 0
	var made struct {
		Task struct{ ID string } `json:"task"`
	}
	res := do(h, "POST", "/api/v1/inbox/items/gmail-thread-b004~2/task", token, "")
	_ = json.Unmarshal(res.Body.Bytes(), &made)
	if made.Task.ID == "" {
		t.Fatalf("no task made: %d %s", res.Code, res.Body.String())
	}
	got := do(h, "GET", "/api/v1/inbox/by-task/"+made.Task.ID, token, "")
	var it store.InboxItem
	_ = json.Unmarshal(got.Body.Bytes(), &it)
	if got.Code != http.StatusOK || it.ID != "gmail-thread-b004~2" {
		t.Fatalf("%d %s", got.Code, got.Body.String())
	}
	if res := do(h, "GET", "/api/v1/inbox/by-task/none", token, ""); res.Code != http.StatusNotFound {
		t.Fatalf("unknown task: %d", res.Code)
	}
}
