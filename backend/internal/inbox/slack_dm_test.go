package inbox

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSlackSendDMToAnyone(t *testing.T) {
	var opened, posted map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users.list":
			_, _ = w.Write([]byte(`{"ok":true,"members":[
				{"id":"U1","name":"saahil","profile":{"display_name":"Saahil","real_name":"Saahil Sinha","email":"saahil@moneyone.in"}},
				{"id":"U2","name":"saahil.k","profile":{"display_name":"Saahil K","real_name":"Saahil Kumar","email":"saahilk@moneyone.in"}},
				{"id":"U3","name":"harsh","profile":{"real_name":"Harsh Raj","email":"harsh@moneyone.in"}}]}`))
		case "/conversations.open":
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &opened)
			_, _ = w.Write([]byte(`{"ok":true,"channel":{"id":"D9"}}`))
		case "/chat.postMessage":
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &posted)
			_, _ = w.Write([]byte(`{"ok":true,"ts":"1.2"}`))
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	s := &Slack{Base: srv.URL, Token: func() (Tokens, error) { return Tokens{AccessToken: "x"}, nil }}
	// By email: exact, even though "saahil" alone is ambiguous.
	p, err := s.SendDM(context.Background(), "saahil@moneyone.in", "Anything needed from our side?")
	if err != nil || p.ID != "U1" || opened["users"] != "U1" || posted["channel"] != "D9" || posted["text"] != "Anything needed from our side?" {
		t.Fatalf("by email: %+v %v %v %v", p, err, opened, posted)
	}
	// A unique name works; an ambiguous one asks which.
	if p, err := s.SendDM(context.Background(), "Harsh", "hi"); err != nil || p.ID != "U3" {
		t.Fatalf("by name: %+v %v", p, err)
	}
	if _, err := s.SendDM(context.Background(), "Saahil", "hi"); err == nil || !strings.Contains(err.Error(), "several people") || !strings.Contains(err.Error(), "saahilk@moneyone.in") {
		t.Fatalf("ambiguous: %v", err)
	}
	if _, err := s.SendDM(context.Background(), "nobody", "hi"); err == nil {
		t.Fatal("unknown person accepted")
	}
}

func TestSlackReplyWithFiles(t *testing.T) {
	var calls []string
	var upload string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path)
		switch r.URL.Path {
		case "/files.getUploadURLExternal":
			fmt.Fprintf(w, `{"ok":true,"upload_url":"%s/up/F1","file_id":"F1"}`, "http://"+r.Host)
		case "/up/F1":
			b, _ := io.ReadAll(r.Body)
			upload = string(b)
		case "/files.completeUploadExternal":
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), `"thread_ts":"1.0"`) || !strings.Contains(string(b), `"initial_comment":"see"`) || !strings.Contains(string(b), `"F1"`) {
				t.Errorf("complete body %s", b)
			}
			fmt.Fprint(w, `{"ok":true}`)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	s := &Slack{Base: srv.URL, Token: func() (Tokens, error) { return Tokens{AccessToken: "x"}, nil }}
	if err := s.ReplyWithFiles(context.Background(), SlackTarget{Channel: "C1", ThreadTS: "1.0"}, "see", []SlackUpload{{Name: "a.txt", Data: []byte("hello")}}); err != nil {
		t.Fatal(err)
	}
	if upload != "hello" || len(calls) != 3 {
		t.Fatalf("calls %v upload %q", calls, upload)
	}
}

// A file sent to yourself: "me" is your own id (no directory lookup), the DM is
// opened with you, and the file goes through the three upload steps into it.
func TestSlackSendDMFilesToMyself(t *testing.T) {
	var opened map[string]any
	var complete, upload string
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path)
		switch r.URL.Path {
		case "/conversations.open":
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &opened)
			_, _ = w.Write([]byte(`{"ok":true,"channel":{"id":"DSELF"}}`))
		case "/files.getUploadURLExternal":
			fmt.Fprintf(w, `{"ok":true,"upload_url":"%s/up/F1","file_id":"F1"}`, "http://"+r.Host)
		case "/up/F1":
			b, _ := io.ReadAll(r.Body)
			upload = string(b)
		case "/files.completeUploadExternal":
			b, _ := io.ReadAll(r.Body)
			complete = string(b)
			fmt.Fprint(w, `{"ok":true}`)
		default:
			t.Errorf("unexpected %s (a lookup of people must not happen for \"me\")", r.URL.Path)
		}
	}))
	defer srv.Close()
	s := &Slack{Base: srv.URL, Token: func() (Tokens, error) { return Tokens{AccessToken: "x"}, nil }}
	p, err := s.SendDMFiles(context.Background(), "me", "the app", []SlackUpload{{Name: "app.apk", Data: []byte("apkbytes")}}, "UME")
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != "UME" || opened["users"] != "UME" {
		t.Fatalf("not sent to yourself: %+v %v", p, opened)
	}
	if upload != "apkbytes" || !strings.Contains(complete, `"channel_id":"DSELF"`) || !strings.Contains(complete, `"initial_comment":"the app"`) {
		t.Fatalf("upload %q complete %s", upload, complete)
	}
}
