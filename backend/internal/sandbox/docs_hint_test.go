package sandbox

import (
	"strings"
	"testing"
)

func TestDocsHintCarriesTheSessionAndStaysShort(t *testing.T) {
	h := DocsHint("session_abc")
	for _, want := range []string{"doc_save", `session_id "session_abc"`, "doc_id"} {
		if !strings.Contains(h, want) {
			t.Fatalf("hint lacks %q: %s", want, h)
		}
	}
	if len(h) > 700 {
		t.Fatalf("the hint grew to %d bytes; it is paid for on every first turn", len(h))
	}
	if DocsHint("  ") != "" {
		t.Fatal("a hint with no session id would file docs in the wrong place")
	}
}

func TestWithDocsHintPutsItFirstAndLeavesEmptyAlone(t *testing.T) {
	out := WithDocsHint("do the thing", "s1")
	if !strings.HasPrefix(out, "Dispatch note:") || !strings.HasSuffix(out, "\n\ndo the thing") {
		t.Fatalf("the user's words must stay last: %q", out)
	}
	if WithDocsHint("do the thing", "") != "do the thing" || WithDocsHint("", "s1") != "" {
		t.Fatal("an empty hint or prompt changed the prompt")
	}
}
