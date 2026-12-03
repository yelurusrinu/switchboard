package inbox

import "testing"

func TestParseSlackChannelItemID(t *testing.T) {
	got, ok := ParseSlackItemID("slack-ch-C0123ABC")
	if !ok || got.Channel != "C0123ABC" || got.ThreadTS != "" {
		t.Fatalf("%+v %v", got, ok)
	}
	// A thread id is still a thread.
	got, ok = ParseSlackItemID("slack-1700000000.000100-C0123ABC")
	if !ok || got.Channel != "C0123ABC" || got.ThreadTS != "1700000000.000100" {
		t.Fatalf("%+v %v", got, ok)
	}
}

func TestAttachmentText(t *testing.T) {
	atts := []slackAttachment{{Fallback: "[no preview available]"}}
	atts[0].Blocks = append(atts[0].Blocks, struct {
		Text *struct {
			Text string `json:"text"`
		} `json:"text"`
		Fields []struct {
			Text string `json:"text"`
		} `json:"fields"`
	}{Text: &struct {
		Text string `json:"text"`
	}{Text: "*Alarm*"}})
	if got := attachmentText(atts); got != "*Alarm*" {
		t.Fatalf("%q", got)
	}
	if got := attachmentText([]slackAttachment{{Fallback: "[no preview available]"}}); got != "" {
		t.Fatalf("placeholder kept: %q", got)
	}
}
