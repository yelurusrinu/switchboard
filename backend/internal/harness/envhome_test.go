package harness

import "testing"

func TestWithHomeFillsAMissingHome(t *testing.T) {
	got := withHome([]string{"A=1"}, `C:\Users\x`)
	if len(got) != 2 || got[1] != `HOME=C:\Users\x` {
		t.Fatalf("got %v", got)
	}
}

func TestWithHomeKeepsAnExistingHome(t *testing.T) {
	got := withHome([]string{"HOME=/h", "A=1"}, `C:\Users\x`)
	if len(got) != 2 || got[0] != "HOME=/h" {
		t.Fatalf("got %v", got)
	}
}

func TestWithHomeReplacesAnEmptyHome(t *testing.T) {
	got := withHome([]string{"HOME=", "A=1"}, `C:\Users\x`)
	if len(got) != 2 || got[1] != `HOME=C:\Users\x` {
		t.Fatalf("got %v", got)
	}
}
