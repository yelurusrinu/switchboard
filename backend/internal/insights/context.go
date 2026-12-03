package insights

// Context window sizes.
//
// docs/HARNESS_API_MAPPING.md records that protocol v1 has no context limit:
// `token_usage` reports counts with no denominator. That remains true.
//
// A first attempt at this file hardcoded published limits per model family, and
// it was wrong within an hour of being written. Sessions on this machine reached
// 804,324 tokens on claude-sonnet-5 and 477,355 on claude-opus-5, against a table
// that claimed 200,000 for both: the panel would have reported "402% full" for a
// session that was working perfectly. jcode also exposes `model[1m]` variants of
// the same model, so the name does not even identify the window.
//
// The lesson is the one the mapping document already states. A denominator that
// is not observed is a guess, and a guess rendered as a percentage is worse than
// no percentage, because a user will act on it. So the window is inferred from
// evidence instead: the largest context this session has actually reached, which
// is a real lower bound on its capacity. Below that bound nothing is claimed.

// ContextWindow describes what is known about a session's context capacity.
type ContextWindow struct {
	// Tokens is the window size. Zero means unknown, and the UI must then show
	// counts without a percentage.
	Tokens int64 `json:"tokens"`
	// Source explains where the number came from, so the UI can qualify it:
	// "observed" is a lower bound measured from this session's own history.
	Source string `json:"source,omitempty"`
}

// WindowFor previously mapped a model name to a published limit. It now reports
// an unknown window for every model, because the model name was shown not to
// determine the limit. It is kept so the honest answer is stated in one place
// rather than implied by a missing call.
func WindowFor(model string) ContextWindow {
	return ContextWindow{}
}
