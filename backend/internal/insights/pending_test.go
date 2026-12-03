package insights

import "testing"

func TestParsePendingPageReadsStatesOnlyFromMarkers(t *testing.T) {
	page := `# Pending — HDFC

## Open now
- [ ] Prod DRY RUN unexplained @B
      Windows 29 Aug 10:35
- [ ] (waiting) Vendor NOC @Sid
- [ ] (blocked) Payload recovery
- [ ] Fields absent by 4 Sep

## Done
- [x] PR #350 merged
- shipped thing under a Done heading

| # | Item | Owner | State |
|---|---|---|---|
| 1 | Table task | A | waiting for vendor |
`
	items := ParsePendingPage("p1", page)
	want := map[string]string{
		"Prod DRY RUN unexplained":           "open",
		"Vendor NOC":                         "waiting",
		"Payload recovery":                   "blocked",
		"Fields absent by 4 Sep":             "open", // "absent" contains "sent": must not be done
		"PR #350 merged":                     "done",
		"shipped thing under a Done heading": "done",
		"Table task":                         "waiting",
	}
	got := map[string]PendingItem{}
	for _, it := range items {
		got[it.Text] = it
	}
	for text, state := range want {
		if got[text].State != state {
			t.Errorf("%q: state %q, want %q", text, got[text].State, state)
		}
	}
	if got["Prod DRY RUN unexplained"].Owner != "B" || got["Prod DRY RUN unexplained"].Detail != "Windows 29 Aug 10:35" {
		t.Errorf("owner/detail not read: %+v", got["Prod DRY RUN unexplained"])
	}
	// Keys are stable across re-reads.
	again := ParsePendingPage("p1", page)
	if again[0].Key != items[0].Key {
		t.Error("keys changed between identical reads")
	}
}

func TestIsTrackerPageIgnoresNotes(t *testing.T) {
	cases := map[string]bool{
		"**72 of 72 seats used**\n\n## Organization members (67)\n\n- abhi001100\n- aldefy\n":   false,
		"# Security review of data\n\n## Findings\n\n- Missing HSTS header\n- Open port 8080\n": false,
		"# Pending — HDFC\n\n## Open now\n- Prod DRY RUN\n":                                     true,
		"# Notes\n\n- [ ] Rotate the key\n- [x] Check TLS\n":                                    true,
		"": false,
	}
	for page, want := range cases {
		if got := IsTrackerPage(page); got != want {
			t.Errorf("IsTrackerPage(%q) = %v, want %v", page, got, want)
		}
	}
}
