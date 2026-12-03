package api

import (
	"errors"
	"testing"
)

/**
 * The refusal message a user actually sees when compaction is declined.
 *
 * jcode answers a refused `compact` with a markdown context report, and the one
 * line that matters is at the bottom. Verified against the live bridge: the
 * string in the first case is exactly what jcode returned for a 7-message
 * session on this machine.
 */
func TestCompactRefusal(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "live refusal, verbatim from the bridge",
			err: errors.New("harness invalid_request: **Context Status:**\n" +
				"• Messages: 7 (active), 7 (total history)\n" +
				"• Token usage: ~35k (estimate ~18k) / 1000k (3.5%)\n" +
				"• Has summary: no\n" +
				"• Compacting: no\n\n" +
				"⚠ **Cannot compact:** Not enough messages to compact (need more than 10, have 7)"),
			// The status block is dropped and the finding is kept, because the
			// finding is the part someone can act on.
			want: "jcode cannot compact this session yet: Not enough messages to compact (need more than 10, have 7).",
		},
		{
			name: "already ends in a full stop",
			err:  errors.New("**Cannot compact:** Already compacting."),
			want: "jcode cannot compact this session yet: Already compacting.",
		},
		{
			name: "trailing lines after the finding are not included",
			err:  errors.New("⚠ **Cannot compact:** Busy\nsome trailing note"),
			want: "jcode cannot compact this session yet: Busy.",
		},
		{
			// Anything not of this shape must fall through to the ordinary
			// mapping rather than be forced into a compaction sentence.
			name: "unrelated error is not claimed",
			err:  errors.New("harness timeout: no reply in 20s"),
			want: "",
		},
		{
			name: "marker with no reason after it",
			err:  errors.New("**Cannot compact:**   "),
			want: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := compactRefusal(tc.err); got != tc.want {
				t.Errorf("compactRefusal()\n got: %q\nwant: %q", got, tc.want)
			}
		})
	}
}
