package oidc

import "testing"

/**
 * The allowlist is the whole of "only Equal logins".
 *
 * Cognito's Google provider authenticates anyone with a Google account, so a
 * perfectly valid token proves identity and says nothing about employment.
 * Everything that keeps this Manager internal is in the function below, which
 * is why these cases are mostly attacks rather than examples.
 */

func TestEmailAllowed(t *testing.T) {
	domains := []string{"equal.in"}

	cases := []struct {
		name     string
		email    string
		verified bool
		domains  []string
		want     bool
	}{
		{"an ordinary colleague", "person@equal.in", true, domains, true},
		{"case is not identity", "Person@Equal.IN", true, domains, true},
		{"surrounding whitespace", "  person@equal.in  ", true, domains, true},

		// The provider verified nothing, so the address is a string the account
		// holder typed. Without this check anyone could set their Google profile
		// email to an equal.in address and be admitted by a valid token.
		{"unverified address", "person@equal.in", false, domains, false},

		{"another company", "person@example.com", true, domains, false},

		// Suffix matching is the classic hole. Every one of these ends with the
		// allowed domain as a substring, and none of them is that domain.
		{"a domain ending in ours", "person@notequal.in", true, domains, false},
		{"our domain as a prefix", "person@equal.in.attacker.com", true, domains, false},
		{"our domain as a subdomain label", "person@sub.equal.in", true, domains, false},

		// Two @ signs: a naive LastIndex read of the domain yields "b@equal.in"
		// and a suffix comparison would then admit it.
		{"two at signs", "a@b@equal.in", true, domains, false},

		{"no domain part", "person@", true, domains, false},
		{"no local part", "@equal.in", true, domains, false},
		{"not an address at all", "person", true, domains, false},
		{"empty", "", true, domains, false},

		// An empty allowlist must mean nobody. If it meant everybody, a config
		// key that failed to load would open the instance to the internet.
		{"no allowlist configured", "person@equal.in", true, nil, false},
		{"an allowlist of empty strings", "person@equal.in", true, []string{"", "  "}, false},

		// Written with a leading @, which is how a person naturally writes a
		// domain restriction, and how it will end up in a config file.
		{"allowlist written with an @", "person@equal.in", true, []string{"@equal.in"}, true},
		{"several allowed domains", "person@equal.co", true, []string{"equal.in", "equal.co"}, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := EmailAllowed(tc.email, tc.verified, tc.domains)
			if got != tc.want {
				t.Fatalf("EmailAllowed(%q, verified=%v, %v) = %v (%s), want %v",
					tc.email, tc.verified, tc.domains, got, reason, tc.want)
			}
			// A refusal must say why, for the log. A silent false is a support
			// call that cannot be answered.
			if !got && reason == "" {
				t.Fatal("a refusal must carry a reason")
			}
		})
	}
}
