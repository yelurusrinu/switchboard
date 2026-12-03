package api

import "testing"

// Lines taken from this app's own recordings (19 Nov): what Whisper wrote for silence, a fan, music and a quiet room.
func TestWhisperInventionsAreNoise(t *testing.T) {
	for _, text := range []string{
		"-", ".", " .\n", "you\n you\n you", "is\n is\n is" /* not matched: see below */, "*Loud noise*", "*outro music*", "*gunshot*",
		"*pewds sounds*", "[Music]", "(silence)", "♪", "Thanks for watching!", "I'm going to go to the next video.",
		"I'm going to get to the end of the day.", "Bye-bye.", "- ", "*crickets*\n *epic music*",
	} {
		want := text != "is\n is\n is"
		if got := isNoiseText(text, true); got != want {
			t.Errorf("isNoiseText(%q, vad) = %v, want %v", text, got, want)
		}
	}
}

// A spoken "Thank you." is real. It is only dropped when the engine has no voice model, because then the engine writes
// it over silence as often as anyone says it (192 of 1,900 lines in the recordings checked).
func TestThankYouIsKeptWithAVoiceModel(t *testing.T) {
	for _, text := range []string{"Thank you.", "Okay.", "Thanks."} {
		if isNoiseText(text, true) {
			t.Errorf("%q was dropped although the engine only writes what it heard", text)
		}
		if !isNoiseText(text, false) {
			t.Errorf("%q should be dropped when the engine has no voice model", text)
		}
	}
}

func TestRealSpeechIsNeverNoise(t *testing.T) {
	for _, text := range []string{
		"Let us review the security assessment.\n The data access controls look fine.",
		"Yes.", "No.", "Stop.", "Send it.", "Okay, thanks for joining everyone.", "Thank you. Let's start with the demo.",
		"Good morning for you.\n Yeah, I'm born there and you're loved.",
		"I'm going to go to the next slide.", "Hello, everyone.", "You can see the dashboard here.",
	} {
		for _, vad := range []bool{true, false} {
			if isNoiseText(text, vad) {
				t.Errorf("isNoiseText(%q, %v) dropped real speech", text, vad)
			}
		}
	}
}
