package insights

import "testing"

// Values produced by real rustc (DefaultHasher over std::path::Path), which
// are also the names of real jcode memory stores.
func TestRustPathHashMatchesRustc(t *testing.T) {
	cases := map[string]string{
		"/": "bd60acb658c79e45",
		"/Users/bhargava/Data/Projects/jcode-manager":   "e4e58a0cd0495f7c",
		"/Users/bhargava/Data/Projects/equal-work-core": "524978d8dd3044de",
	}
	for path, want := range cases {
		if got := rustPathHash(path); got != want {
			t.Errorf("rustPathHash(%q) = %s, want %s", path, got, want)
		}
	}
}
