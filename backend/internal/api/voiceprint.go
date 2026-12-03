package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"time"
)

/**
 * Telling speakers apart by voice (docs/MEETINGS_PLAN.md: "who said what"
 * without asking). Each piece of a recording is turned into a voiceprint by
 * the voiceprint server on this Mac (127.0.0.1:2023, a 3D-Speaker model run
 * with sherpa-onnx; Library/Application Support/Dispatch/voice) and matched
 * to the speakers already heard in that recording: close enough is the same
 * person, else a new "Speaker n". Only the numbers are kept, in memory, for
 * the length of the recording; no audio is stored.
 *
 * When the voiceprint server is not running, pieces keep their track's
 * label (Me / Them) as before.
 */

var voiceprintURL = func() string {
	if u := os.Getenv("DISPATCH_VOICEPRINT_URL"); u != "" {
		return u
	}
	return "http://127.0.0.1:2023"
}()

// sameVoice: cosine similarity above which two pieces are one person. The
// model puts one voice at 0.85-0.95 and different voices under 0.3, with
// clean audio; calls are noisier, so the bar sits in between.
const sameVoice = 0.55

type voiceBook struct {
	mu       sync.Mutex
	speakers []voiceSpeaker
	used     time.Time
}

type voiceSpeaker struct {
	label string
	mean  []float64
	n     int
}

var voiceBooks sync.Map // key ("<meeting>:<track>") → *voiceBook

// whoSpoke returns the speaker label for an embedding within a recording
// track, adding a speaker when the voice is new. prefix names new ones
// ("Speaker" → "Speaker 1", "Speaker 2").
func whoSpoke(key, prefix string, emb []float64) string {
	v, _ := voiceBooks.LoadOrStore(key, &voiceBook{})
	b := v.(*voiceBook)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.used = time.Now()
	best, score := -1, -1.0
	for i, s := range b.speakers {
		if c := cosine(s.mean, emb); c > score {
			best, score = i, c
		}
	}
	if best >= 0 && score >= sameVoice {
		s := &b.speakers[best]
		// A running mean: the voiceprint settles as more is heard.
		for i := range s.mean {
			s.mean[i] = (s.mean[i]*float64(s.n) + emb[i]) / float64(s.n+1)
		}
		s.n++
		return s.label
	}
	label := fmt.Sprintf("%s %d", prefix, len(b.speakers)+1)
	b.speakers = append(b.speakers, voiceSpeaker{label: label, mean: append([]float64(nil), emb...), n: 1})
	return label
}

func cosine(a, b []float64) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return -1
	}
	var d, na, nb float64
	for i := range a {
		d += a[i] * b[i]
		na += a[i] * a[i]
		nb += b[i] * b[i]
	}
	if na == 0 || nb == 0 {
		return -1
	}
	return d / math.Sqrt(na*nb)
}

// forgetOldVoices drops voiceprints of recordings idle for 3 hours.
func forgetOldVoices() {
	voiceBooks.Range(func(k, v any) bool {
		b := v.(*voiceBook)
		b.mu.Lock()
		old := time.Since(b.used) > 3*time.Hour
		b.mu.Unlock()
		if old {
			voiceBooks.Delete(k)
		}
		return true
	})
}

// voiceprint asks the local voiceprint server for an embedding of a piece
// of audio (any format ffmpeg reads; WAV is sent as is).
func voiceprint(ctx context.Context, audio []byte, filename string) ([]float64, error) {
	wav := audio
	if !bytes.HasPrefix(audio, []byte("RIFF")) {
		ff, err := exec.LookPath("ffmpeg")
		if err != nil {
			return nil, fmt.Errorf("ffmpeg is needed to read %s", filename)
		}
		cmd := exec.CommandContext(ctx, ff, "-hide_banner", "-loglevel", "error", "-i", "pipe:0", "-ac", "1", "-ar", "16000", "-f", "wav", "pipe:1")
		cmd.Stdin = bytes.NewReader(audio)
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("could not read the audio: %w", err)
		}
		wav = out
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, voiceprintURL+"/embed", bytes.NewReader(wav))
	req.Header.Set("Content-Type", "audio/wav")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out struct {
		Embedding []float64 `json:"embedding"`
		Error     string    `json:"error"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK || len(out.Embedding) == 0 {
		return nil, fmt.Errorf("voiceprint: %s", out.Error)
	}
	return out.Embedding, nil
}
