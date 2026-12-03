package store

import (
	"context"
	"testing"
)

// A recording's write-up decides it was a note: the kind is kept, the Inbox
// item moves to Notes, and speaker labels become names.
func TestMeetingKindAndSpeakersAreKept(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	m, err := s.StartMeeting(ctx, "", "meeting", "auto", "test", nil)
	if err != nil || m.Title[:9] != "Recording" {
		t.Fatalf("%v %q", err, m.Title)
	}
	if _, err := s.AppendMeeting(ctx, m.ID, []MeetingLine{{Who: "Them 1", Text: "hi"}, {Who: "Me", Text: "hello"}}, 5); err != nil {
		t.Fatal(err)
	}
	note := "note"
	if _, err := s.PatchMeeting(ctx, m.ID, MeetingPatch{Kind: &note, Speakers: map[string]string{"Them 1": "Priya", "Me": "Not me"}}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Meeting(ctx, m.ID)
	if got.Kind != "note" {
		t.Fatalf("kind %q", got.Kind)
	}
	if got.Transcript[0].Who != "Priya" || got.Transcript[1].Who != "Me" {
		t.Fatalf("speakers %+v", got.Transcript)
	}
	it, err := s.InboxItem(ctx, m.ItemID)
	if err != nil || it.Folder != "Notes" {
		t.Fatalf("item folder %v %q", err, it.Folder)
	}
}
