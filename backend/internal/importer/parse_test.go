package importer

import (
	"os"
	"strings"
	"testing"
)

// Fixtures are written by the app's own exporter
// (web/scripts/gen-import-fixtures.mjs), so these tests pin the parser to
// exactly what Export produces.
func checkFixture(t *testing.T, tr *Transcript, format string) {
	t.Helper()
	if tr.Format != format || tr.Title != "Health check" || tr.SessionID != "session_fox_1_abc" ||
		tr.WorkingDir != "/work/api" || tr.Model != "claude-opus-5" {
		t.Fatalf("header: %+v", tr)
	}
	kinds := []string{}
	for _, e := range tr.Entries {
		kinds = append(kinds, e.Kind)
	}
	if strings.Join(kinds, ",") != "user,reasoning,tool,assistant,error" {
		t.Fatalf("entries: %v", kinds)
	}
	if !strings.Contains(tr.Entries[0].Text, "with a divider in my prompt") {
		t.Fatalf("a --- inside the prompt split it: %q", tr.Entries[0].Text)
	}
	if tr.Entries[1].Text != "Look at the router first." {
		t.Fatalf("reasoning: %q", tr.Entries[1].Text)
	}
	tool := tr.Entries[2]
	if tool.ToolName != "bash" || tool.Text != `{"command":"ls"}` || !strings.Contains(tool.ToolOutput, "router.go") {
		t.Fatalf("tool: %+v", tool)
	}
	if !strings.Contains(tr.Entries[3].Text, "func health()") {
		t.Fatalf("assistant code fence lost: %q", tr.Entries[3].Text)
	}
	if !strings.Contains(tr.Entries[4].Text, "retry in 5s") {
		t.Fatalf("error detail lost: %q", tr.Entries[4].Text)
	}
}

func TestParseMarkdownExport(t *testing.T) {
	data, _ := os.ReadFile("testdata/export.md")
	tr, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	checkFixture(t, tr, "markdown")
}

func TestParseJSONExport(t *testing.T) {
	data, _ := os.ReadFile("testdata/export.json")
	tr, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	checkFixture(t, tr, "json")
}

func TestParseRefusesOtherFiles(t *testing.T) {
	for _, in := range []string{"", "hello world", "# Title only\n\nno meta", `{"foo":1}`, "[1,2]"} {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("accepted %q", in)
		}
	}
}

func TestContextFramesHistoryAndDropsReasoning(t *testing.T) {
	data, _ := os.ReadFile("testdata/export.md")
	tr, _ := Parse(data)
	ctx := tr.Context()
	for _, want := range []string{"Imported conversation: \"Health check\"", "=== User ===", "Add a /health endpoint.", "=== Tool call: bash ===", "=== Assistant ===", "End of imported conversation"} {
		if !strings.Contains(ctx, want) {
			t.Errorf("context missing %q", want)
		}
	}
	if strings.Contains(ctx, "Look at the router first.") {
		t.Error("reasoning must not be carried over")
	}
	if m, tools := tr.Summary(); m != 2 || tools != 1 {
		t.Errorf("summary %d %d", m, tools)
	}
	long := &Transcript{Title: "x", Entries: []Entry{{Kind: "tool", ToolName: "cat", ToolOutput: strings.Repeat("a", 5000)}}}
	if c := long.Context(); !strings.Contains(c, "3000 more characters trimmed") {
		t.Error("long tool output not trimmed")
	}
}
