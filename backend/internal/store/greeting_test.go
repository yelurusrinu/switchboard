package store

import (
	"context"
	"strings"
	"testing"
)

func TestParseGreetingFindsHowTheMessageOpens(t *testing.T) {
	cases := []struct {
		text, want string
		ok         bool
	}{
		{"Hi Lijesh Sir,\n\nPlease find the report.", "Hi Lijesh Sir", true},
		{"Hi,\n\nPlease find the report.", "Hi", true},
		{"Hi\n\nThanks for the call.", "Hi", true},
		{"Hi Senthil,\nCould you check?", "Senthil" /* placeholder replaced below */, true},
		{"hi ansu,\n\nok", "Hi ansu", true},
		{"Hello Team,\n\nPlease note", "Hello Team", true},
		{"Dear Sir,\n\nWith reference", "Dear Sir", true},
		{"Good morning Priya,\n\nQuick one", "Good morning Priya", true},
		{"\n\n  Hi   Lijesh   Sir  ,\n\nx", "Hi Lijesh Sir", true},
		{"Hi Lijesh Sir, thanks for the update.", "Hi Lijesh Sir", true},
		// Not greetings.
		{"Thanks for the update.\n\nRegards", "", false},
		{"The report is attached.", "", false},
		{"Hi, can you please send me the report for last month because the audit is due", "", false},
		{"", "", false},
		{"Hi 5 people were affected", "", false},
		// Few words, but a very long line: a pasted token or a path, not a greeting.
		{"Hi " + strings.Repeat("a", 90), "", false},
	}
	cases[3].want = "Hi Senthil"
	for _, c := range cases {
		got, ok := ParseGreeting(c.text)
		if ok != c.ok || got != c.want {
			t.Errorf("%q: got (%q, %v), want (%q, %v)", c.text, got, ok, c.want, c.ok)
		}
	}
}

func TestChosenGreetingNeedsARepeatedMajorityNotOneUse(t *testing.T) {
	if _, ok := ChosenGreeting(nil); ok {
		t.Fatal("nothing learned should choose nothing")
	}
	if _, ok := ChosenGreeting([]Greeting{{Form: "Hi Lijesh Sir", Uses: 1}}); ok {
		t.Fatal("one use is a hint, not a habit")
	}
	if f, ok := ChosenGreeting([]Greeting{{Form: "Hi Lijesh Sir", Uses: 5}, {Form: "Hi Lijesh", Uses: 1}}); !ok || f != "Hi Lijesh Sir" {
		t.Fatalf("%q %v", f, ok)
	}
	if _, ok := ChosenGreeting([]Greeting{{Form: "Hi", Uses: 3}, {Form: "Hi Ansu", Uses: 3}}); ok {
		t.Fatal("a person greeted two ways equally stays undecided")
	}
}

func TestRecipientGreetingsAreCountedOncePerMessageAndSealed(t *testing.T) {
	key, _ := NewContentKey()
	if err := SetContentKey(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = SetContentKey(nil) })
	s := openTestStore(t)
	ctx := context.Background()
	for i, m := range []string{"m1", "m2", "m3", "m3" /* the same message again */} {
		_ = i
		if _, err := s.RememberGreeting(ctx, "u", "Lijesh.J@hdfc.bank.in", "Hi Lijesh Sir", m); err != nil {
			t.Fatal(err)
		}
	}
	_, _ = s.RememberGreeting(ctx, "u", "lijesh.j@hdfc.bank.in", "Hi Lijesh", "m4")
	_, _ = s.RememberGreeting(ctx, "u", "ansu@x.in", "Hi", "m5")
	got, err := s.GreetingsFor(ctx, "u", "LIJESH.J@hdfc.bank.in")
	if err != nil || len(got) != 2 || got[0].Form != "Hi Lijesh Sir" || got[0].Uses != 3 || got[1].Uses != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if f, ok := ChosenGreeting(got); !ok || f != "Hi Lijesh Sir" {
		t.Fatalf("%q %v", f, ok)
	}
	// Another person's forms are separate, and another owner sees nothing.
	if g, _ := s.GreetingsFor(ctx, "u", "ansu@x.in"); len(g) != 1 || g[0].Form != "Hi" {
		t.Fatalf("%+v", g)
	}
	if g, _ := s.GreetingsFor(ctx, "someone-else", "ansu@x.in"); len(g) != 0 {
		t.Fatalf("%+v", g)
	}
	// Neither the address nor the greeting is readable in the database.
	rows, _ := s.db.Query(`SELECT recipient, form FROM recipient_greetings`)
	defer rows.Close()
	for rows.Next() {
		var r, f string
		_ = rows.Scan(&r, &f)
		if strings.Contains(r, "hdfc") || strings.Contains(r, "ansu") || !strings.HasPrefix(r, "bi1:") || !strings.HasPrefix(f, "enc1:") {
			t.Fatalf("stored readable: %q %q", r, f)
		}
	}
}

func TestForgetGreetingsForOnePersonOrEveryone(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	_, _ = s.RememberGreeting(ctx, "u", "a@x.in", "Hi A", "1")
	_, _ = s.RememberGreeting(ctx, "u", "b@x.in", "Hi B", "2")
	if err := s.ForgetGreetings(ctx, "u", "a@x.in"); err != nil {
		t.Fatal(err)
	}
	if g, _ := s.GreetingsFor(ctx, "u", "a@x.in"); len(g) != 0 {
		t.Fatal("a was not forgotten")
	}
	if g, _ := s.GreetingsFor(ctx, "u", "b@x.in"); len(g) != 1 {
		t.Fatal("b was forgotten too")
	}
	_ = s.ForgetGreetings(ctx, "u", "")
	if g, _ := s.GreetingsFor(ctx, "u", "b@x.in"); len(g) != 0 {
		t.Fatal("everything was not forgotten")
	}
	// Forgotten messages can be learned from again (they are not stuck as "seen").
	_, _ = s.RememberGreeting(ctx, "u", "b@x.in", "Hi B", "2")
	if g, _ := s.GreetingsFor(ctx, "u", "b@x.in"); len(g) != 1 {
		t.Fatal("a forgotten message could not be learned again")
	}
}
