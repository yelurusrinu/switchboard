package api

import "testing"

func TestParseLearn(t *testing.T) {
	obs, qs := parseLearn("Sure:\n```json\n{\"observations\":[\"removed greeting\",\" \"],\"questions\":[{\"q\":\"Always?\",\"options\":[{\"label\":\"Always\",\"rule\":\"No greeting\",\"source\":\"slack\"},{\"label\":\"Once\",\"rule\":\"\"}]},{\"q\":\"\",\"options\":[]}]}\n```")
	if len(obs) != 1 || obs[0] != "removed greeting" {
		t.Fatalf("obs %v", obs)
	}
	if len(qs) != 1 || qs[0].Options[0].Rule != "No greeting" || qs[0].Options[0].Source != "slack" {
		t.Fatalf("qs %+v", qs)
	}
	if o, q := parseLearn("no json"); len(o) != 0 || len(q) != 0 {
		t.Fatal("expected empty")
	}
}
