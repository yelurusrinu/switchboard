package api

import "testing"

func TestNewerVersion(t *testing.T) {
	cases := []struct {
		latest, installed string
		want              bool
	}{
		{"v0.90.0", "0.89.0", true},
		{"v0.89.0", "0.89.0", false},
		{"v0.89.1", "0.89.0 (abc)", true},
		{"v0.9.0", "0.10.0", false},
		{"v1.0", "0.99.9", true},
	}
	for _, c := range cases {
		if got := newerVersion(c.latest, c.installed); got != c.want {
			t.Errorf("newerVersion(%q, %q) = %v", c.latest, c.installed, got)
		}
	}
}
