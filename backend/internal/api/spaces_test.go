package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

type spacesBody struct {
	Spaces []spaceGroup `json:"spaces"`
}

func TestInboxSpacesFiledByTriageAndSort(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	handler := srv.Routes(nil)
	token := adminToken(t, srv)
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail"})
	now := time.Now()
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{
		{ID: "gmail-thread-a", Title: "RH153308 kit error", Sender: "Rajvi", ExternalID: "m1", FullContent: "kit fails", SourceTime: now},
		{ID: "gmail-thread-b", Title: "Re: RH153308 kit error", Sender: "Ops", ExternalID: "m2", FullContent: "still failing", SourceTime: now.Add(-time.Hour)},
		{ID: "gmail-thread-c", Title: "Weekly digest", Sender: "News", ExternalID: "n1", FullContent: "news", SourceTime: now.Add(-2 * time.Hour)},
	}, true)
	var prompts []string
	old := runAssistant
	runAssistant = func(_ context.Context, _ string, p string) (assistantRun, error) {
		prompts = append(prompts, p)
		if strings.Contains(p, "You sort a busy") {
			// The filing pass: only what has no space yet.
			return assistantRun{Model: "m", Text: `[{"id":"gmail-thread-c","space":" Other ","issue":"Newsletters."}]`}, nil
		}
		return assistantRun{Model: "m", Text: `[
			{"id":"gmail-thread-a","ask":"kit fails","urgency":"high","suggestion":"reply","reason":"client","space":"HDFC","issue":"RH153308 onboarding kit error"},
			{"id":"gmail-thread-b","ask":"still","urgency":"normal","suggestion":"wait","reason":"x","space":"HDFC","issue":"RH153308 onboarding kit error"}
		]`}, nil
	}
	defer func() { runAssistant = old }()

	res := do(handler, "POST", "/api/v1/inbox/triage", token, `{"ids":["gmail-thread-a","gmail-thread-b"]}`)
	if res.Code != http.StatusOK {
		t.Fatalf("triage: %d %s", res.Code, res.Body.String())
	}
	if !strings.Contains(prompts[0], "- space:") || !strings.Contains(prompts[0], `"issue":"..."`) {
		t.Errorf("triage prompt does not ask for space and issue")
	}
	// Not read yet: c is in "Not sorted yet", which comes last.
	var got spacesBody
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox/spaces", token, "").Body.Bytes(), &got)
	if len(got.Spaces) != 2 || got.Spaces[0].Name != "HDFC" || got.Spaces[1].Name != "Not sorted yet" {
		t.Fatalf("spaces: %+v", got.Spaces)
	}
	h := got.Spaces[0]
	if len(h.Issues) != 1 || h.Issues[0].Name != "RH153308 onboarding kit error" || h.Waiting != 2 || h.Urgent != 1 || len(h.Issues[0].Items) != 2 {
		t.Fatalf("HDFC: %+v", h)
	}
	if h.Issues[0].Items[0].ID != "gmail-thread-a" || h.Issues[0].Items[0].Ask != "kit fails" {
		t.Errorf("newest waiting first, with the ask: %+v", h.Issues[0].Items)
	}

	// Sort files the rest, told the names in use, tidied.
	res = do(handler, "POST", "/api/v1/inbox/spaces/sort", token, `{}`)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"filed":1`) {
		t.Fatalf("sort: %d %s", res.Code, res.Body.String())
	}
	last := prompts[len(prompts)-1]
	if !strings.Contains(last, "HDFC: RH153308 onboarding kit error") || strings.Contains(last, "=== id: gmail-thread-a") || !strings.Contains(last, "=== id: gmail-thread-c") {
		t.Errorf("filing prompt:\n%s", last)
	}
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox/spaces", token, "").Body.Bytes(), &got)
	if len(got.Spaces) != 2 || got.Spaces[1].Name != "Other" || got.Spaces[1].Issues[0].Name != "Newsletters" {
		t.Fatalf("after sort: %+v", got.Spaces)
	}
	// Nothing left: no model call.
	n := len(prompts)
	do(handler, "POST", "/api/v1/inbox/spaces/sort", token, `{}`)
	if len(prompts) != n {
		t.Errorf("sorted again with nothing to file")
	}

	// The person moves b; a later read does not undo it.
	if r := do(handler, "PUT", "/api/v1/inbox/items/gmail-thread-b/space", token, `{"space":"RippleHire","issue":"Kit"}`); r.Code != http.StatusOK {
		t.Fatalf("move: %d %s", r.Code, r.Body.String())
	}
	_ = srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: "gmail-thread-b", Space: "HDFC", Issue: "x"})
	filed, _ := srv.Store.InboxSpacesAll(ctx)
	if f := filed["gmail-thread-b"]; f == nil || f.Space != "RippleHire" || !f.ByPerson {
		t.Fatalf("the person's filing was overwritten: %+v", f)
	}
	if r := do(handler, "PUT", "/api/v1/inbox/items/nope/space", token, `{"space":"X"}`); r.Code != http.StatusNotFound {
		t.Errorf("unknown item: %d", r.Code)
	}

	// Rename a space everywhere.
	res = do(handler, "PUT", "/api/v1/inbox/spaces/rename", token, `{"space":"HDFC","name":"HDFC Bank"}`)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"renamed":1`) {
		t.Fatalf("rename: %d %s", res.Code, res.Body.String())
	}
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox/spaces", token, "").Body.Bytes(), &got)
	names := []string{}
	for _, g := range got.Spaces {
		names = append(names, g.Name)
	}
	if strings.Join(names, ",") != "HDFC Bank,RippleHire,Other" {
		t.Errorf("order after rename/move: %v", names)
	}

	// Taken out of its group: under "No group", attached to the item, and a
	// later read does not put it back.
	if r := do(handler, "PUT", "/api/v1/inbox/items/gmail-thread-b/space", token, `{"space":""}`); r.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", r.Code, r.Body.String())
	}
	_ = srv.Store.PutInboxSpace(ctx, store.InboxSpace{ItemID: "gmail-thread-b", Space: "HDFC", Issue: "x"})
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox/spaces", token, "").Body.Bytes(), &got)
	names = names[:0]
	for _, g := range got.Spaces {
		names = append(names, g.Name)
	}
	if strings.Join(names, ",") != "HDFC Bank,Other,No group" {
		t.Errorf("after remove: %v", names)
	}
	var list struct{ Items []store.InboxItem }
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox", token, "").Body.Bytes(), &list)
	for _, it := range list.Items {
		if it.ID == "gmail-thread-a" && (it.Space == nil || it.Space.Space != "HDFC Bank") {
			t.Errorf("item a carries its group: %+v", it.Space)
		}
		if it.ID == "gmail-thread-b" && (it.Space == nil || it.Space.Space != "" || !it.Space.ByPerson) {
			t.Errorf("item b removed by the person: %+v", it.Space)
		}
	}
	// Filed again: back in a group.
	do(handler, "PUT", "/api/v1/inbox/items/gmail-thread-b/space", token, `{"space":"RippleHire","issue":"Kit"}`)
	_ = json.Unmarshal(do(handler, "GET", "/api/v1/inbox/spaces", token, "").Body.Bytes(), &got)
	if got.Spaces[1].Name != "RippleHire" {
		t.Errorf("refiled: %+v", got.Spaces)
	}
}

func TestInboxSpacesHideOldDoneAndAINoItems(t *testing.T) {
	srv, _ := newTestServer(t)
	srv.Inbox = &inbox.Service{Store: srv.Store, Secrets: inbox.NewMemorySecrets(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	handler := srv.Routes(nil)
	token := adminToken(t, srv)
	ctx := context.Background()
	_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: "gmail"})
	_ = srv.Store.PutInboxSettings(ctx, "gmail", store.InboxSettings{NoAI: true})
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "gmail", []store.InboxItem{
		{ID: "gmail-thread-p", Title: "Private", Sender: "X", ExternalID: "p1", FullContent: "secret", SourceTime: time.Now()},
	}, true)
	called := false
	old := runAssistant
	runAssistant = func(context.Context, string, string) (assistantRun, error) {
		called = true
		return assistantRun{}, nil
	}
	defer func() { runAssistant = old }()
	do(handler, "POST", "/api/v1/inbox/spaces/sort", token, `{}`)
	if called {
		t.Fatal("an account with AI off was sent to the model for filing")
	}
	if r := do(handler, "GET", "/api/v1/inbox/spaces", token, ""); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "Not sorted yet") {
		t.Errorf("spaces: %d %s", r.Code, r.Body.String())
	}
}

func TestSpaceNamesMostUsedFirst(t *testing.T) {
	got := spaceNames(map[string]*store.InboxSpace{
		"1": {Space: "A", Issue: "x"}, "2": {Space: "B", Issue: "y"}, "3": {Space: "B", Issue: "y"}, "4": {Space: "B", Issue: "z"},
	}, 10)
	if strings.Join(got, "|") != "B: y; z|A: x" {
		t.Errorf("%v", got)
	}
	if tidyName("  \"Hello\n  world.\" ", 40) != "Hello world" {
		t.Errorf("tidy: %q", tidyName("  \"Hello\n  world.\" ", 40))
	}
	_ = http.StatusOK
}
