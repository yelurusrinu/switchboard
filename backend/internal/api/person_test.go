package api

import (
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func TestPersonMatches(t *testing.T) {
	mail := &store.InboxItem{Source: "gmail", Sender: "Someone Else", FullContent: "--- x ---\nFrom: Usha Kiran <usha@acme.in>\nTo: me@x.in\n\nhello usha@acme.in"}
	dm := &store.InboxItem{Source: "slack", Sender: "Usha Kiran", Channel: "Direct message"}
	group := &store.InboxItem{Source: "teams", Sender: "Vishnu", Channel: "Group: Usha Kiran, Vishnu"}
	other := &store.InboxItem{Source: "gmail", Sender: "Bob", FullContent: "From: bob@x.in\n\nUsha Kiran said hi"}
	if !personMatches(mail, "usha kiran", "usha@acme.in") || !personMatches(dm, "usha kiran", "") || !personMatches(group, "usha kiran", "") {
		t.Fatal("missed a match")
	}
	if personMatches(other, "usha kiran", "usha@acme.in") {
		t.Fatal("a body mention is not the person")
	}
	if personMatches(&store.InboxItem{Source: "slack", Channel: "Group: al, bo"}, "al", "") {
		t.Fatal("a short name matched a group")
	}
}
