package inbox

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A fake Microsoft Graph with one conversation: m1 has two files and a signature picture, m2 has none
// (it says so, and must not cost a call), m3 says it has files but Graph fails listing them.
func fakeGraphWithFiles(t *testing.T, listed *[]string) *Microsoft {
	t.Helper()
	var mu sync.Mutex // the files are listed side by side now
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case strings.HasSuffix(p, "/me/messages") && r.URL.Query().Get("$filter") != "":
			// Like Graph: a property comes back only if $select names it. Forgetting to ask for
			// hasAttachments is exactly how files never showed up.
			asked := strings.Contains(r.URL.Query().Get("$select"), "hasAttachments")
			msg := func(id string, has bool) map[string]any {
				m := map[string]any{"id": id, "receivedDateTime": time.Now().Format(time.RFC3339),
					"from": map[string]any{"emailAddress": map[string]string{"name": "Charan", "address": "c@moneyone.in"}},
					"body": map[string]string{"contentType": "text", "content": "see attached"}}
				if asked {
					m["hasAttachments"] = has
				}
				return m
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"value": []map[string]any{msg("m1", true), msg("m2", false), msg("m3", true)}})
		case strings.HasSuffix(p, "/me/messages/m1/attachments"):
			// Like real Graph: with no $select every file's bytes come in the list (100 MB for a long
			// thread, slow and throttled); a bare contentId is refused with a 400 (only files have it);
			// naming it through the file type is the form that works.
			sel := r.URL.Query().Get("$select")
			if sel == "" || strings.Contains(sel, "contentBytes") {
				t.Errorf("the file list must ask only for the small properties, got $select=%q", sel)
			}
			for _, f := range strings.Split(sel, ",") {
				if f == "contentId" {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
			}
			mu.Lock()
			*listed = append(*listed, "m1")
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"value": []map[string]any{
				{"@odata.type": "#microsoft.graph.fileAttachment", "id": "a1", "name": "Cloud Security Assessment.pdf", "contentType": "application/pdf", "size": 120000, "isInline": false},
				{"@odata.type": "#microsoft.graph.fileAttachment", "id": "a2", "name": "findings.xlsx", "contentType": "application/vnd.ms-excel", "size": 4000, "isInline": false},
				{"@odata.type": "#microsoft.graph.fileAttachment", "id": "a3", "name": "logo.png", "contentType": "image/png", "size": 900, "isInline": true, "contentId": "<logo@x>"},
				{"@odata.type": "#microsoft.graph.itemAttachment", "id": "a4", "name": "an attached email", "contentType": "message/rfc822", "size": 100},
				{"@odata.type": "#microsoft.graph.referenceAttachment", "id": "a5", "name": "shared.docx (a link)", "size": 0},
			}})
		case strings.HasSuffix(p, "/me/messages/m3/attachments"):
			mu.Lock()
			*listed = append(*listed, "m3")
			mu.Unlock()
			w.WriteHeader(http.StatusInternalServerError)
		case strings.HasSuffix(p, "/me/messages/m1/attachments/a1"):
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "a1", "contentBytes": base64.StdEncoding.EncodeToString([]byte("%PDF-fake"))})
		case strings.HasSuffix(p, "/me/messages/m1/attachments/bad"):
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "bad", "contentBytes": "!!!not base64!!!"})
		default:
			t.Errorf("unexpected Graph call: %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return &Microsoft{Base: srv.URL, Me: "me@x.com", Token: func(context.Context) (string, error) { return "t", nil }}
}

func TestOutlookConversationCarriesEachMessagesFiles(t *testing.T) {
	var listed []string
	m := fakeGraphWithFiles(t, &listed)
	msgs, err := m.OutlookConversation(context.Background(), "A")
	if err != nil || len(msgs) != 3 {
		t.Fatalf("%v %d", err, len(msgs))
	}
	names := func(a []GmailAttachment) string {
		var n []string
		for _, x := range a {
			n = append(n, x.Name)
		}
		return strings.Join(n, "|")
	}
	// Real files only: the attached email and the cloud link are left out (they cannot be downloaded here).
	if got := names(msgs[0].Attachments); got != "Cloud Security Assessment.pdf|findings.xlsx|logo.png" {
		t.Fatalf("files: %q", got)
	}
	pdf := msgs[0].Attachments[0]
	if pdf.ID != "a1" || pdf.Mimetype != "application/pdf" || pdf.Size != 120000 || pdf.Inline {
		t.Fatalf("%+v", pdf)
	}
	logo := msgs[0].Attachments[2]
	if !logo.Inline || logo.ContentID != "logo@x" {
		t.Fatalf("the signature picture should be inline with its content id trimmed: %+v", logo)
	}
	// A message that says it has no files costs no call; one whose listing fails still shows its text.
	if len(msgs[1].Attachments) != 0 || len(msgs[2].Attachments) != 0 || msgs[2].Text != "see attached" {
		t.Fatalf("%+v %+v", msgs[1], msgs[2])
	}
	sort.Strings(listed)
	if strings.Join(listed, ",") != "m1,m3" {
		t.Fatalf("Graph was asked about files for %v (only the messages that have them)", listed)
	}
}

func TestOutlookAttachmentDownloadsTheBytesAndRefusesBadData(t *testing.T) {
	var listed []string
	m := fakeGraphWithFiles(t, &listed)
	b, err := m.OutlookAttachment(context.Background(), "m1", "a1")
	if err != nil || string(b) != "%PDF-fake" {
		t.Fatalf("%q %v", b, err)
	}
	if _, err := m.OutlookAttachment(context.Background(), "m1", "bad"); err == nil {
		t.Fatal("garbled content should be an error, not empty bytes")
	}
}

// A long thread has many messages with files. Listing them one after another made a 25-message thread
// take about 50 seconds; side by side it is a few round trips. Each message must still get its own files.
func TestOutlookConversationListsFilesSideBySideAndKeepsThemWithTheirMessage(t *testing.T) {
	const n = 18
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if strings.HasSuffix(p, "/me/messages") {
			var vs []map[string]any
			for i := 0; i < n; i++ {
				vs = append(vs, map[string]any{"id": fmt.Sprintf("m%02d", i), "hasAttachments": true,
					"receivedDateTime": time.Date(2026, 1, 1, 0, i, 0, 0, time.UTC).Format(time.RFC3339),
					"from":             map[string]any{"emailAddress": map[string]string{"address": "c@x.in"}},
					"body":             map[string]string{"contentType": "text", "content": "hi"}})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"value": vs})
			return
		}
		time.Sleep(150 * time.Millisecond) // one round trip to Graph
		id := strings.TrimSuffix(strings.TrimPrefix(p[strings.Index(p, "/me/messages/")+len("/me/messages/"):], ""), "/attachments")
		_ = json.NewEncoder(w).Encode(map[string]any{"value": []map[string]any{
			{"@odata.type": "#microsoft.graph.fileAttachment", "id": "f-" + id, "name": id + ".pdf", "contentType": "application/pdf", "size": 1}}})
	}))
	defer srv.Close()
	m := &Microsoft{Base: srv.URL, Me: "me@x.com", Token: func(context.Context) (string, error) { return "t", nil }}
	start := time.Now()
	msgs, err := m.OutlookConversation(context.Background(), "A")
	took := time.Since(start)
	if err != nil || len(msgs) != n {
		t.Fatalf("%v %d", err, len(msgs))
	}
	for _, g := range msgs {
		if len(g.Attachments) != 1 || g.Attachments[0].Name != g.ID+".pdf" {
			t.Fatalf("message %s got %+v", g.ID, g.Attachments)
		}
	}
	// One after another would be 18 x 150 ms = 2.7 s. Six at a time is three rounds, about 0.5 s.
	if took > 1500*time.Millisecond {
		t.Fatalf("took %v: the file lists are not being fetched side by side", took)
	}
}

// Graph throttles a burst (429 with Retry-After). The message must still get its files after the wait,
// not be shown without them (which is how files went missing on a long thread).
func TestOutlookFilesSurviveGraphThrottling(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/me/messages") {
			_ = json.NewEncoder(w).Encode(map[string]any{"value": []map[string]any{{"id": "m1", "hasAttachments": true,
				"receivedDateTime": time.Now().Format(time.RFC3339),
				"from":             map[string]any{"emailAddress": map[string]string{"address": "c@x.in"}},
				"body":             map[string]string{"contentType": "text", "content": "hi"}}}})
			return
		}
		if atomic.AddInt32(&calls, 1) <= 2 { // the first two tries are throttled
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"value": []map[string]any{
			{"@odata.type": "#microsoft.graph.fileAttachment", "id": "f1", "name": "a.pdf", "contentType": "application/pdf", "size": 1}}})
	}))
	defer srv.Close()
	m := &Microsoft{Base: srv.URL, Me: "me@x.com", Token: func(context.Context) (string, error) { return "t", nil }}
	msgs, err := m.OutlookConversation(context.Background(), "A")
	if err != nil || len(msgs) != 1 || len(msgs[0].Attachments) != 1 || msgs[0].Attachments[0].Name != "a.pdf" {
		t.Fatalf("%v %+v", err, msgs)
	}
	if atomic.LoadInt32(&calls) != 3 {
		t.Fatalf("expected two throttled tries then one that works, got %d calls", calls)
	}
}
