package api

import "testing"

func TestParseGhPR(t *testing.T) {
	cases := []struct {
		name, in, state, checks string
	}{
		{"passing", `{"number":389,"title":"t","url":"u","state":"OPEN","isDraft":false,"statusCheckRollup":[{"status":"COMPLETED","conclusion":"SUCCESS"},{"status":"COMPLETED","conclusion":"SKIPPED"}]}`, "open", "passing"},
		{"failing wins", `{"number":1,"state":"OPEN","statusCheckRollup":[{"status":"IN_PROGRESS","conclusion":""},{"status":"COMPLETED","conclusion":"FAILURE"}]}`, "open", "failing"},
		{"pending", `{"number":1,"state":"OPEN","statusCheckRollup":[{"status":"QUEUED","conclusion":""}]}`, "open", "pending"},
		{"status context", `{"number":1,"state":"OPEN","statusCheckRollup":[{"state":"PENDING"}]}`, "open", "pending"},
		{"draft", `{"number":2,"state":"OPEN","isDraft":true,"statusCheckRollup":[]}`, "draft", ""},
		{"merged", `{"number":3,"state":"MERGED","statusCheckRollup":[]}`, "merged", ""},
	}
	for _, c := range cases {
		pr := parseGhPR([]byte(c.in))
		if pr == nil || pr.State != c.state || pr.Checks != c.checks {
			t.Errorf("%s: got %+v, want state=%s checks=%s", c.name, pr, c.state, c.checks)
		}
	}
	if parseGhPR([]byte(`not json`)) != nil || parseGhPR([]byte(`{}`)) != nil {
		t.Error("junk must parse to nothing")
	}
}
