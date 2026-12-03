package api

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// Outlook files, through the real routes with a fake Graph: the reader's full-message list carries them,
// the download route serves them with the same safe handling as Gmail's, and "Download all" zips them.
// A second Outlook account must be asked only for its own mail.
func outlookRoutes(t *testing.T) (h http.Handler, calls func() []string) {
	t.Helper()
	var mu sync.Mutex
	var log []string
	// Which token (account) each call carried says which mailbox was asked.
	gm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		mu.Lock()
		log = append(log, auth+" "+r.URL.Path)
		mu.Unlock()
		p := r.URL.Path
		switch {
		case strings.HasSuffix(p, "/me/messages") && r.URL.Query().Get("$filter") != "":
			_ = json.NewEncoder(w).Encode(map[string]any{"value": []map[string]any{{
				"id": "mm1", "receivedDateTime": time.Now().Format(time.RFC3339), "hasAttachments": true,
				"from": map[string]any{"emailAddress": map[string]string{"name": "Charan", "address": "c@moneyone.in"}},
				"body": map[string]string{"contentType": "text", "content": "see attached"},
			}}})
		case strings.HasSuffix(p, "/me/messages/mm1/attachments"):
			_ = json.NewEncoder(w).Encode(map[string]any{"value": []map[string]any{
				{"@odata.type": "#microsoft.graph.fileAttachment", "id": "f1", "name": "Assessment.pdf", "contentType": "application/pdf", "size": 9},
				{"@odata.type": "#microsoft.graph.fileAttachment", "id": "f2", "name": "page.html", "contentType": "text/html", "size": 20},
			}})
		case strings.HasSuffix(p, "/me/messages/mm1/attachments/f1"):
			// Only the second Outlook account owns this message; the first answers "not found".
			if auth != "Bearer second" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"contentBytes": base64.StdEncoding.EncodeToString([]byte("%PDF-real"))})
		case strings.HasSuffix(p, "/me/messages/mm1/attachments/f2"):
			if auth != "Bearer second" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"contentBytes": base64.StdEncoding.EncodeToString([]byte("<script>alert(1)</script>"))})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(gm.Close)
	inbox.SetGraphBaseForTest(gm.URL)
	t.Cleanup(func() { inbox.SetGraphBaseForTest("") })

	srv, handler := mcpTestServer(t)
	ctx := t.Context()
	exp := time.Now().Add(time.Hour).Format(time.RFC3339)
	for _, c := range []struct{ src, acct, tok string }{{"outlook", "one@x.in", "first"}, {"outlook~2", "two@x.in", "second"}} {
		_ = srv.Store.PutInboxIntegration(ctx, store.InboxIntegration{Source: c.src, Account: c.acct})
		_ = inbox.SaveTokens(srv.Inbox.Secrets, "microsoft"+store.ConnSuffix(c.src), inbox.Tokens{AccessToken: c.tok, RefreshToken: "r", ExpiresAt: exp})
	}
	_, _, _ = srv.Store.UpsertInboxItems(ctx, "outlook~2", []store.InboxItem{{ID: "outlook-conv-C1~2", Title: "Cloud Security Assessment", Sender: "Charan", ExternalID: "mm1", SourceTime: time.Now()}}, true)
	return handler, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), log...) }
}

func TestOutlookFullListsItsFilesAndDownloadsThemSafely(t *testing.T) {
	h, _ := outlookRoutes(t)
	res := do(h, "GET", "/api/v1/inbox/items/outlook-conv-C1~2/full", "", "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"name":"Assessment.pdf"`) || !strings.Contains(res.Body.String(), `"id":"f1"`) {
		t.Fatalf("the reader's message list has no files: %d %s", res.Code, res.Body.String())
	}
	// The PDF is shown inline, in a sandbox, from the right account.
	dl := do(h, "GET", "/api/v1/inbox/gmail-attachment?conn=outlook~2&message=mm1&id=f1&name=Assessment.pdf&type=application/pdf", "", "")
	if dl.Code != http.StatusOK || dl.Body.String() != "%PDF-real" || dl.Header().Get("Content-Type") != "application/pdf" {
		t.Fatalf("%d %q %q", dl.Code, dl.Body.String(), dl.Header().Get("Content-Type"))
	}
	if !strings.Contains(dl.Header().Get("Content-Security-Policy"), "sandbox") || dl.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("an Outlook file lost the safe headers: %v", dl.Header())
	}
	// An HTML file is never served as a page of this app: it downloads.
	html := do(h, "GET", "/api/v1/inbox/gmail-attachment?conn=outlook~2&message=mm1&id=f2&name=page.html&type=text/html", "", "")
	if html.Header().Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(html.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("an HTML attachment would run as a page: %v", html.Header())
	}
	// The wrong account says so plainly and sends nothing.
	if bad := do(h, "GET", "/api/v1/inbox/gmail-attachment?conn=outlook&message=mm1&id=f1&name=a.pdf&type=application/pdf", "", ""); bad.Code != http.StatusBadGateway || !strings.Contains(bad.Body.String(), "from Outlook") {
		t.Fatalf("%d %s", bad.Code, bad.Body.String())
	}
}

func TestDownloadAllZipsAnOutlookConversationsFilesFromItsAccount(t *testing.T) {
	h, calls := outlookRoutes(t)
	res := do(h, "GET", "/api/v1/inbox/items/outlook-conv-C1~2/attachments.zip", "", "")
	if res.Code != http.StatusOK || res.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("%d %s", res.Code, res.Body.String())
	}
	zr, err := zip.NewReader(bytes.NewReader(res.Body.Bytes()), int64(res.Body.Len()))
	if err != nil || len(zr.File) != 2 {
		t.Fatalf("%v %d files", err, len(zr.File))
	}
	got := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		var b bytes.Buffer
		_, _ = b.ReadFrom(rc)
		_ = rc.Close()
		got[f.Name] = b.String()
	}
	if got["Assessment.pdf"] != "%PDF-real" {
		t.Fatalf("%v", got)
	}
	// Every call that fetched a file used the second account's token, never the first's.
	for _, c := range calls() {
		if strings.Contains(c, "attachments/f") && !strings.HasPrefix(c, "Bearer second") {
			t.Fatalf("asked the wrong mailbox for a file: %s", c)
		}
	}
}
