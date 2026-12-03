package api

import (
	"context"
	"runtime"
	"testing"
)

func TestVoiceNameRefusesAnythingThatIsNotAVoice(t *testing.T) {
	for _, ok := range []string{"Samantha", "Aman (English (India))", "Eddy (English (US))"} {
		if !voiceName.MatchString(ok) {
			t.Errorf("%q should be allowed", ok)
		}
	}
	for _, bad := range []string{"-f /etc/passwd;", "a\nb", "$(id)", "x`y`", ""} {
		if voiceName.MatchString(bad) {
			t.Errorf("%q should be refused", bad)
		}
	}
}

func TestRenderSpeechMakesAudioAndNeverTreatsTextAsAnOption(t *testing.T) {
	if !canSpeak() {
		t.Skip("needs macOS say")
	}
	if runtime.GOOS != "darwin" {
		t.Skip()
	}
	// Text that looks like a flag must be spoken, not parsed.
	audio, err := renderSpeech(context.Background(), "-v nonsense. Hello there.", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(audio) < 2000 {
		t.Fatalf("expected real audio, got %d bytes", len(audio))
	}
	if string(audio[4:8]) != "ftyp" {
		t.Fatalf("not an mp4 audio file: %q", audio[4:8])
	}
}
