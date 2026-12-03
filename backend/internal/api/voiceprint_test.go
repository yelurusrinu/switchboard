package api

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestWhoSpokeGroupsVoices(t *testing.T) {
	key := "t-" + time.Now().Format(time.RFC3339Nano)
	a := []float64{1, 0, 0}
	a2 := []float64{0.95, 0.1, 0}
	b := []float64{0, 1, 0}
	if got := whoSpoke(key, "Speaker", a); got != "Speaker 1" {
		t.Fatal(got)
	}
	if got := whoSpoke(key, "Speaker", b); got != "Speaker 2" {
		t.Fatal(got)
	}
	if got := whoSpoke(key, "Speaker", a2); got != "Speaker 1" {
		t.Fatalf("same voice: %s", got)
	}
	// Another recording starts again at 1.
	if got := whoSpoke(key+"x", "Them", b); got != "Them 1" {
		t.Fatal(got)
	}
}

// With the voiceprint server on this Mac and two macOS voices saying
// different sentences: each voice is one speaker. Skipped when the server
// or the samples are not here (CI).
func TestVoiceprintTellsRealVoicesApart(t *testing.T) {
	if _, err := http.Get(voiceprintURL + "/health"); err != nil {
		t.Skip("voiceprint server not running")
	}
	files := []string{"/tmp/v_Samantha.wav", "/tmp/v_Daniel.wav", "/tmp/w_Samantha.wav", "/tmp/w_Daniel.wav"}
	want := []string{"Speaker 1", "Speaker 2", "Speaker 1", "Speaker 2"}
	key := "real-" + time.Now().Format(time.RFC3339Nano)
	for i, f := range files {
		audio, err := os.ReadFile(f)
		if err != nil {
			t.Skip("samples not here")
		}
		emb, err := voiceprint(context.Background(), audio, f)
		if err != nil {
			t.Fatal(err)
		}
		if got := whoSpoke(key, "Speaker", emb); got != want[i] {
			t.Fatalf("%s: %s, want %s", f, got, want[i])
		}
	}
}
