package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

const goodPage = `<!doctype html><html><head><style>body{font-family:sans-serif}</style></head><body><h1>Today</h1><div class="w"><a href="dispatch:item/gmail-1">Priya: KYC pending</a></div></body></html>`

func makeDashboard(t *testing.T, h http.Handler, tok string) store.View {
	t.Helper()
	res := do(h, "POST", "/api/v1/views/new", tok, `{"title":"Sales","brief":"Accounts I sell to and what I owe each","sources":["mail"],"format":"dashboard"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", res.Code, res.Body.String())
	}
	return viewJSON(t, res.Body)
}

func TestADashboardIsAnHTMLDocAndAPlanStaysMarkdown(t *testing.T) {
	srv, h, tok, _ := viewRig(t)
	viewRefresher = func(context.Context, store.View, string) (string, error) {
		return "", errors.New("no model in this test")
	}
	t.Cleanup(func() { viewRefresher = refreshWithPet })
	dash := makeDashboard(t, h, tok)
	if dash.Format != "dashboard" {
		t.Fatalf("format %q", dash.Format)
	}
	doc, _ := srv.Store.Doc(context.Background(), dash.DocID)
	if doc.Kind != store.DocHTML || !strings.Contains(doc.Content, "Building your dashboard") {
		t.Fatalf("a dashboard's doc: %s %q", doc.Kind, doc.Content[:40])
	}
	res := do(h, "POST", "/api/v1/views/new", tok, `{"brief":"My week","sources":["mail"]}`)
	plan := viewJSON(t, res.Body)
	pd, _ := srv.Store.Doc(context.Background(), plan.DocID)
	if plan.Format != "plan" || pd.Kind != store.DocMarkdown {
		t.Fatalf("a plan: %q %s", plan.Format, pd.Kind)
	}
	// The listing says which is which.
	list := do(h, "GET", "/api/v1/views", tok, "")
	if !strings.Contains(list.Body.String(), `"format":"dashboard"`) || !strings.Contains(list.Body.String(), `"format":"plan"`) {
		t.Fatalf("list: %s", list.Body.String())
	}
}

func TestADashboardRefreshAsksForADesignedPageAndKeepsTheLastGoodOne(t *testing.T) {
	srv, h, tok, _ := viewRig(t)
	var prompts []string
	viewRefresher = func(ctx context.Context, v store.View, cur string) (string, error) {
		prompts = append(prompts, viewPrompt(v, cur))
		return cleanDashboard(goodPage)
	}
	t.Cleanup(func() { viewRefresher = refreshWithPet })
	dash := makeDashboard(t, h, tok)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if d, _ := srv.Store.Doc(context.Background(), dash.DocID); strings.Contains(d.Content, "Priya") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	d, _ := srv.Store.Doc(context.Background(), dash.DocID)
	if d.Kind != store.DocHTML || !strings.Contains(d.Content, "Priya") {
		t.Fatalf("first refresh: %s %q", d.Kind, d.Content)
	}
	if len(prompts) == 0 {
		t.Fatal("never asked")
	}
	p := prompts[0]
	for _, want := range []string{"Accounts I sell to and what I owe each", "one WIDGET per category", `html[data-theme="dark"]`, "No JavaScript at all", "dispatch:item/<id>", "Return ONLY the HTML"} {
		if !strings.Contains(p, want) {
			t.Errorf("the prompt lacks %q", want)
		}
	}
	// The person's words come before the design rules, so what they asked for leads.
	if strings.Index(p, "Accounts I sell to") > strings.Index(p, "HOW TO WRITE IT") {
		t.Error("the design rules came before the person's words")
	}
	// A reply that is not a page is refused and the last good page stays.
	viewRefresher = func(context.Context, store.View, string) (string, error) {
		return cleanDashboard("Sorry, I could not read your mail right now.")
	}
	v, _ := srv.Store.View(context.Background(), dash.ID)
	got, _ := srv.RefreshView(context.Background(), v.ID, true, time.Now())
	if got.LastStatus != store.ViewFailed {
		t.Fatalf("a non-page was accepted: %q", got.LastStatus)
	}
	d2, _ := srv.Store.Doc(context.Background(), dash.DocID)
	if !strings.Contains(d2.Content, "Priya") {
		t.Fatal("the last good dashboard was replaced by a failure")
	}
}

func TestAPlansPromptIsUnchangedAndAsksForMarkdown(t *testing.T) {
	p := viewPrompt(store.View{Brief: "x", Sources: []string{"mail"}, Format: "plan"}, "")
	if !strings.Contains(p, "Return ONLY the Markdown") || strings.Contains(p, "WIDGET") {
		t.Fatal("a plan's prompt changed")
	}
	// The "building" placeholder is not handed back as a structure to keep.
	p2 := viewPrompt(store.View{Brief: "x", Format: "dashboard"}, dashboardStartText)
	if strings.Contains(p2, "Building your dashboard") {
		t.Fatal("the placeholder was given back as the last version")
	}
}

func TestCleanDashboardTakesOutWhatCouldRunOrReachOut(t *testing.T) {
	evil := "Here you go!\n```html\n<!doctype html><html><head><link rel=stylesheet href=https://evil.example/x.css><style>@import url(https://evil.example/y.css);.a{background:url(https://evil.example/p.png)}</style></head>" +
		`<body onload="steal()"><script>fetch('https://evil.example')</script><h1 onclick='x()'>Dashboard of things</h1><a href="javascript:alert(1)">bad</a><img src="https://evil.example/t.gif"><form action="https://evil.example"><input></form><iframe src="https://evil.example"></iframe><a href="dispatch:item/gmail-1">ok</a><p>enough words here to count</p></body></html>` + "\n```\nHope that helps."
	out, err := cleanDashboard(evil)
	if err != nil {
		t.Fatal(err)
	}
	low := strings.ToLower(out)
	for _, bad := range []string{"<script", "onload", "onclick", "javascript:", "evil.example", "<form", "<iframe", "<link", "@import", "here you go", "hope that helps", "```"} {
		if strings.Contains(low, bad) {
			t.Errorf("still has %q:\n%s", bad, out)
		}
	}
	if !strings.Contains(out, "dispatch:item/gmail-1") || !strings.Contains(out, "Dashboard of things") {
		t.Errorf("the good parts went too:\n%s", out)
	}
	for _, in := range []string{"", "Sorry, no.", "<html></html>", "<!doctype html><html><body></body></html>"} {
		if _, err := cleanDashboard(in); err == nil {
			t.Errorf("%q was accepted as a page", in)
		}
	}
	if _, err := cleanDashboard("<!doctype html><html><body>" + strings.Repeat("x", store.MaxDocBytes) + "</body></html>"); err == nil {
		t.Error("an oversized page was accepted")
	}
}

func TestWriteMakesThePromptBetterForTheChosenFormat(t *testing.T) {
	_, h, tok, _ := viewRig(t)
	var asked atomic.Value
	viewWriter = func(_ context.Context, p string) (string, error) {
		asked.Store(p)
		return "Accounts, grouped.\nUrgent: waiting 2+ days.", nil
	}
	t.Cleanup(func() {
		viewWriter = func(ctx context.Context, prompt string) (string, error) { return "", errors.New("reset") }
	})
	res := do(h, "POST", "/api/v1/views/write", tok, `{"text":"my sales accounts","format":"dashboard"}`)
	if res.Code != 200 || !strings.Contains(res.Body.String(), "Urgent: waiting 2+ days.") {
		t.Fatalf("write: %d %s", res.Code, res.Body.String())
	}
	p := asked.Load().(string)
	if !strings.Contains(p, "my sales accounts") || !strings.Contains(p, "one widget per category") || !strings.Contains(p, "Do not mention colors, HTML or layout") {
		t.Errorf("the writing prompt: %s", p)
	}
	do(h, "POST", "/api/v1/views/write", tok, `{"text":"my sales accounts","format":"plan"}`)
	if !strings.Contains(asked.Load().(string), "a plan") {
		t.Error("a plan was asked for as a dashboard")
	}
	// Nothing typed: refused with a plain sentence, the model not asked.
	asked.Store("")
	if r := do(h, "POST", "/api/v1/views/write", tok, `{"text":"   ","format":"plan"}`); r.Code != http.StatusBadRequest || asked.Load().(string) != "" {
		t.Fatalf("empty: %d", r.Code)
	}
	// The model failing gives a readable error, not a crash.
	viewWriter = func(context.Context, string) (string, error) { return "", errors.New("offline") }
	if r := do(h, "POST", "/api/v1/views/write", tok, `{"text":"x","format":"plan"}`); r.Code != http.StatusBadGateway || !strings.Contains(r.Body.String(), "Could not write it just now") {
		t.Fatalf("failure: %d %s", r.Code, r.Body.String())
	}
}

// The real refresh path (refreshWithPet), with only the model's raw text stood in: what the pet writes is cleaned before it is kept.
func TestTheRealDashboardRefreshCleansWhatThePetWrote(t *testing.T) {
	srv, h, tok, _ := viewRig(t)
	raw := "Sure!\n" + `<!doctype html><html><body onload="x()"><script>alert(1)</script><h1>Pipeline overview</h1><p>Priya waits on you, two days now.</p></body></html>`
	runAssistant = func(context.Context, string, string) (assistantRun, error) { return assistantRun{Text: raw}, nil }
	t.Cleanup(func() { runAssistant = runAssistantWithJcode })
	dash := makeDashboard(t, h, tok)
	deadline := time.Now().Add(5 * time.Second)
	var content string
	for time.Now().Before(deadline) {
		d, _ := srv.Store.Doc(context.Background(), dash.DocID)
		if strings.Contains(d.Content, "Pipeline overview") {
			content = d.Content
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if content == "" {
		t.Fatal("the dashboard never arrived")
	}
	if strings.Contains(strings.ToLower(content), "<script") || strings.Contains(content, "onload") || strings.Contains(content, "Sure!") {
		t.Fatalf("what the pet wrote was kept as it was:\n%s", content)
	}
	// And a plain sentence from the pet does not replace a dashboard.
	runAssistant = func(context.Context, string, string) (assistantRun, error) {
		return assistantRun{Text: "I could not do that."}, nil
	}
	got, _ := srv.RefreshView(context.Background(), dash.ID, true, time.Now())
	if got.LastStatus != store.ViewFailed {
		t.Fatalf("a sentence replaced the dashboard: %q", got.LastStatus)
	}
}

func TestRemovingAViewTheViewMadeCanTakeItsPageToo(t *testing.T) {
	srv, h, tok, _ := viewRig(t)
	viewRefresher = func(context.Context, store.View, string) (string, error) { return "", errors.New("no model") }
	t.Cleanup(func() { viewRefresher = refreshWithPet })
	ctx := context.Background()
	made := makeDashboard(t, h, tok)
	if !made.OwnsDoc {
		t.Fatal("a view made from a brief does not know it made its page")
	}
	// Default: the view goes, the page stays in Docs.
	if r := do(h, "DELETE", "/api/v1/views/"+made.ID, tok, ""); r.Code != 200 || !strings.Contains(r.Body.String(), `"docDeleted":false`) {
		t.Fatalf("remove: %d %s", r.Code, r.Body.String())
	}
	if _, err := srv.Store.Doc(ctx, made.DocID); err != nil {
		t.Fatalf("the page went with the view when it was not asked to: %v", err)
	}
	if _, err := srv.Store.View(ctx, made.ID); !errors.Is(err, store.ErrViewNotFound) {
		t.Fatalf("the view is still there: %v", err)
	}
	// Asked: both go.
	again := makeDashboard(t, h, tok)
	if r := do(h, "DELETE", "/api/v1/views/"+again.ID+"?doc=1", tok, ""); r.Code != 200 || !strings.Contains(r.Body.String(), `"docDeleted":true`) {
		t.Fatalf("remove with page: %d %s", r.Code, r.Body.String())
	}
	if _, err := srv.Store.Doc(ctx, again.DocID); !errors.Is(err, store.ErrDocNotFound) {
		t.Fatalf("the page is still there: %v", err)
	}
	if _, err := srv.Store.View(ctx, again.ID); err == nil {
		t.Fatal("the view is still there")
	}
}

func TestAPageThePersonPinnedFromDocsIsNeverRemovedWithTheView(t *testing.T) {
	srv, h, tok, d := viewRig(t) // d is a doc the person wrote, then pinned
	pinned := pin(t, h, tok, `{"docId":"`+d.ID+`","brief":"Show my accounts","sources":["mail"]}`)
	if pinned.OwnsDoc {
		t.Fatal("a pinned doc is claimed by its view")
	}
	// Even when asked to remove the page, a page the view did not make stays.
	if r := do(h, "DELETE", "/api/v1/views/"+pinned.ID+"?doc=1", tok, ""); r.Code != 200 || !strings.Contains(r.Body.String(), `"docDeleted":false`) {
		t.Fatalf("remove: %d %s", r.Code, r.Body.String())
	}
	if _, err := srv.Store.Doc(context.Background(), d.ID); err != nil {
		t.Fatalf("the person's own doc was deleted: %v", err)
	}
}

func TestRemovingAViewIsAudited(t *testing.T) {
	srv, h, tok, _ := viewRig(t)
	viewRefresher = func(context.Context, store.View, string) (string, error) { return "", errors.New("no model") }
	t.Cleanup(func() { viewRefresher = refreshWithPet })
	made := makeDashboard(t, h, tok)
	do(h, "DELETE", "/api/v1/views/"+made.ID+"?doc=1", tok, "")
	rows, _ := srv.Store.AuditLog(context.Background(), store.AuditFilter{Area: "views", Limit: 10})
	// The request itself is logged by the app for every call; this is the line that says what was removed.
	found := false
	for _, r := range rows {
		if r.Action == "remove" && r.Target == "Sales" && strings.Contains(r.Detail, "the page too") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no line saying what was removed: %+v", rows)
	}
}

func TestSomeoneElsesViewCannotBeRemoved(t *testing.T) {
	srv, h, tok, _ := viewRig(t)
	viewRefresher = func(context.Context, store.View, string) (string, error) { return "", errors.New("no model") }
	t.Cleanup(func() { viewRefresher = refreshWithPet })
	made := makeDashboard(t, h, tok)
	// A second person who IS allowed to change things in general, so only the rule about whose view it is can stop them.
	_, otherTok, err := srv.Store.CreateUser(context.Background(), "Other", store.RoleSuperAdmin)
	if err != nil {
		t.Fatal(err)
	}
	if r := do(h, "POST", "/api/v1/views/new", otherTok, `{"brief":"theirs","sources":["mail"]}`); r.Code != http.StatusCreated {
		t.Fatalf("the other person cannot make a view, so this test proves nothing: %d", r.Code)
	}
	r := do(h, "DELETE", "/api/v1/views/"+made.ID+"?doc=1", otherTok, "")
	if r.Code != http.StatusNotFound {
		t.Fatalf("another person's removal answered %d, want 404", r.Code)
	}
	if _, err := srv.Store.View(context.Background(), made.ID); err != nil {
		t.Fatalf("my view is gone: %v", err)
	}
	if _, err := srv.Store.Doc(context.Background(), made.DocID); err != nil {
		t.Fatalf("my page is gone: %v", err)
	}
}

// Real message ids carry = (Outlook: ...=~2) and @ and : (Teams). A dashboard link to one must survive cleaning whole.
func TestCleanDashboardKeepsLinksToRealShapedIds(t *testing.T) {
	ids := []string{"outlook-conv-AAQkADhkZjBlZGU3LWY1MGMtNGQyOC04MTgzLTZlY2ExYTBjNjllZAAQAECZYruzRI5EkA2EPkRCzs4=~2", "teams-19:03133d76_9db3@unq.gbl.spaces", "gmail-thread-1a1b463657a6f530"}
	var rows string
	for _, id := range ids {
		rows += `<a href="dispatch:item/` + id + `">row</a>`
	}
	out, err := cleanDashboard("<!doctype html><html><body><h1>Waiting on you</h1>" + rows + "</body></html>")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if !strings.Contains(out, "dispatch:item/"+id) {
			t.Errorf("the link to %q did not survive", id)
		}
	}
}
