package api

import (
	"regexp"
	"strings"
)

// Whisper, given silence, a fan or music, does not return nothing: it returns what it saw most often in its training
// captions. In this app's own recordings that was "Thank you." (about a third of all lines), "-", ".", "*outro music*",
// "*gunshot*", "you you you" and "I'm going to go to the next video."
//
// The speech engine is started with a voice-activity model so most of this never gets written (speechsetup.engineArgs).
// This is the second layer, for an engine that has no such model or is not Dispatch's own.

// soundLabel is a description of a sound, not speech: "*gunshot*", "[Music]", "(silence)", "♪".
var soundLabel = regexp.MustCompile(`^(\*[^*]{1,40}\*|\[[^\]]{1,40}\]|\([^)]{1,40}\)|[♪♫\s]+)$`)

// alwaysNoise is text no one dictated into a meeting: stray punctuation, a lone "you", and the video-caption endings
// Whisper learned from subtitles.
var alwaysNoise = regexp.MustCompile(`(?i)^(?:[-–—.,!?\s]*|(?:you[\s.,]*){1,6}|thanks for watching[.!\s]*|thank you for watching[.!\s]*|please subscribe[^.]*[.!\s]*|(?:i'?m going to (?:go|get) (?:back )?to (?:the next (?:video|one)|the end of the (?:day|video))\.?\s*)+|subtitles? by[^.]*\.?|bye[-\s]?bye[.!\s]*)$`)

// politeFiller is what Whisper writes over silence that a person could also really say. Dropped only when the engine has
// no voice-activity model, because with one a spoken "Thank you." is heard and a made-up one is never written.
var politeFiller = regexp.MustCompile(`(?i)^(?:thank you[.!\s]*|thanks[.!\s]*|bye[.!\s]*|okay[.!\s]*|oh[.!\s]*|um+[.!\s]*|hmm+[.!\s]*)$`)

// isNoiseText says whether a transcribed piece is only what Whisper makes up for no speech. Each line of the piece is
// judged on its own, and the piece is noise only when every line is.
func isNoiseText(text string, voiceModel bool) bool {
	lines := strings.Split(text, "\n")
	seen := 0
	for _, l := range lines {
		l = strings.TrimSpace(l)
		l = strings.TrimLeft(l, "-– ")
		if l == "" {
			continue
		}
		seen++
		switch {
		case soundLabel.MatchString(l), alwaysNoise.MatchString(l):
		case !voiceModel && politeFiller.MatchString(l):
		default:
			return false
		}
	}
	// Only stray punctuation (every line trimmed away) is noise too.
	return seen > 0 || strings.TrimSpace(text) != ""
}
