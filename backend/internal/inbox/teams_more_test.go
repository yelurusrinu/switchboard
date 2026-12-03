package inbox

import (
	"strings"
	"testing"
)

func TestTeamsHTML(t *testing.T) {
	people := []TeamsMember{{ID: "u1", Name: "Usha Kiran"}, {ID: "u2", Name: "Not Mentioned"}}
	got, mentions := teamsHTML("Hi @Usha Kiran, see *this* and _that_ at https://x.example/a?b=1 <script>", people)
	for _, want := range []string{`<at id="0">Usha Kiran</at>`, "<b>this</b>", "<i>that</i>", `<a href="https://x.example/a?b=1">`, "&lt;script&gt;"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if len(mentions) != 1 || mentions[0]["mentionText"] != "Usha Kiran" {
		t.Fatalf("mentions %v", mentions)
	}
	if strings.Contains(got, "<script>") {
		t.Fatal("unescaped html")
	}
}

func TestTeamsHTMLLabelledLink(t *testing.T) {
	got, _ := teamsHTML("see <https://x.example/p?a=1&b=2|the doc> and https://y.example/q", nil)
	for _, want := range []string{`<a href="https://x.example/p?a=1&amp;b=2">the doc</a>`, `<a href="https://y.example/q">https://y.example/q</a>`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
}
