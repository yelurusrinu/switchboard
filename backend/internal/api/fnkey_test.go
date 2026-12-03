package api

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"strings"
	"testing"
)

func fakeDefaults(t *testing.T, value string, set *[]string) {
	t.Helper()
	old := fnRunner
	t.Cleanup(func() { fnRunner = old })
	fnRunner = func(_ context.Context, args ...string) (string, error) {
		switch args[0] {
		case "read":
			if value == "" {
				return "", errors.New("does not exist")
			}
			return value, nil
		case "write":
			*set = append(*set, strings.Join(args, " "))
			value = args[len(args)-1]
		case "delete":
			*set = append(*set, strings.Join(args, " "))
			value = ""
		}
		return "", nil
	}
}

func TestFnKeyState(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	for value, want := range map[string]bool{"": true, "2": true, "1": true, "3": true, "0": false} {
		var set []string
		fakeDefaults(t, value, &set)
		st := readFn(context.Background())
		if st.Conflict != want {
			t.Errorf("value %q: conflict=%v want %v (%s)", value, st.Conflict, want, st.Action)
		}
	}
}

func TestFnKeyCanOnlyBeSetToNothingOrReset(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	var set []string
	fakeDefaults(t, "", &set)
	srv, _ := newTestServer(t)
	srv.LocalTrust = true
	h := srv.Routes(nil)

	if rec := do(h, "POST", "/api/v1/speech/fn", "", `{"usage":0}`); rec.Code != 200 {
		t.Fatalf("set 0: %d %s", rec.Code, rec.Body)
	} else {
		var st fnState
		_ = json.Unmarshal(rec.Body.Bytes(), &st)
		if st.Conflict || st.Usage != 0 {
			t.Fatalf("after setting: %+v", st)
		}
	}
	if len(set) != 1 || set[0] != "write com.apple.HIToolbox AppleFnUsageType -int 0" {
		t.Fatalf("wrote %v", set)
	}
	// Anything else is refused and writes nothing.
	for _, body := range []string{`{"usage":3}`, `{"usage":2}`, `{"usage":99}`} {
		if rec := do(h, "POST", "/api/v1/speech/fn", "", body); rec.Code != 400 {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}
	if len(set) != 1 {
		t.Fatalf("a refused request still wrote: %v", set)
	}
	// Back to the macOS default.
	if rec := do(h, "POST", "/api/v1/speech/fn", "", `{}`); rec.Code != 200 {
		t.Fatalf("reset: %d", rec.Code)
	}
	if set[len(set)-1] != "delete com.apple.HIToolbox AppleFnUsageType" {
		t.Fatalf("reset ran %v", set)
	}
}

func TestFnKeyNotOnAHostedServer(t *testing.T) {
	_, h := newTestServer(t)
	for _, m := range []string{"GET", "POST"} {
		if rec := do(h, m, "/api/v1/speech/fn", "", `{"usage":0}`); rec.Code == 200 {
			t.Fatalf("%s answered on a hosted server", m)
		}
	}
}
