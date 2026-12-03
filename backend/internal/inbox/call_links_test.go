package inbox

import "testing"

func TestFindCallLinks(t *testing.T) {
	got := FindCallLinks("Join https://us02web.zoom.us/j/8123?pwd=a. or https://meet.google.com/abc-defg-hij; see https://zoom.us/pricing")
	if len(got) != 2 || got[0].Service != "Zoom" || got[0].URL != "https://us02web.zoom.us/j/8123?pwd=a" || got[1].Service != "Google Meet" {
		t.Fatalf("%+v", got)
	}
	if len(FindCallLinks("http://meet.google.com/abc-defg-hij https://example.com")) != 0 {
		t.Fatal("matched a non-call link")
	}
}
