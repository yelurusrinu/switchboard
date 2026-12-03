package insights

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

/**
 * What an agent has been doing lately, from the end of its transcript (ROADMAP
 * A2, Fleet): the last few tool calls (name and a short what), its last words,
 * and when. Read from jcode's session file, so it works for every running
 * session, including ones in a terminal the Manager has never attached to
 * (attaching would take them over). Only the tail is read, and the result is
 * cached until the file changes.
 */
type RecentStep struct {
	Tool   string    `json:"tool"`
	What   string    `json:"what,omitempty"`
	At     time.Time `json:"at,omitempty"`
	Failed bool      `json:"failed,omitempty"`
}

type Recent struct {
	Steps    []RecentStep `json:"steps"`
	LastText string       `json:"lastText,omitempty"`
	LastAt   time.Time    `json:"lastAt,omitempty"`
	// Asked is the latest prompt from the person (what the agent is on).
	Asked string `json:"asked,omitempty"`
}

const recentTailBytes = 384 * 1024

var recentCache = struct {
	mu sync.Mutex
	m  map[string]struct {
		mod  time.Time
		size int64
		r    *Recent
	}
}{m: map[string]struct {
	mod  time.Time
	size int64
	r    *Recent
}{}}

// A message object as jcode writes it; the tail is cut, so messages are found
// by their opening and decoded one by one.
var messageStart = regexp.MustCompile(`\{"id":"[^"]*","role":"(user|assistant)"`)

func (r Root) Recent(sessionID string, steps int) *Recent {
	if r.Dir == "" || !safeID(sessionID) {
		return nil
	}
	path := filepath.Join(r.Dir, "sessions", sessionID+".json")
	st, err := os.Stat(path)
	if err != nil {
		return nil
	}
	recentCache.mu.Lock()
	if e, ok := recentCache.m[path]; ok && e.mod.Equal(st.ModTime()) && e.size == st.Size() {
		recentCache.mu.Unlock()
		return e.r
	}
	recentCache.mu.Unlock()
	out := readRecent(path, st.Size(), steps)
	recentCache.mu.Lock()
	recentCache.m[path] = struct {
		mod  time.Time
		size int64
		r    *Recent
	}{st.ModTime(), st.Size(), out}
	recentCache.mu.Unlock()
	return out
}

type tailMessage struct {
	Role      string          `json:"role"`
	Content   json.RawMessage `json:"content"`
	Timestamp time.Time       `json:"timestamp"`
}

type tailBlock struct {
	Type    string          `json:"type"`
	Text    string          `json:"text"`
	Name    string          `json:"name"`
	Input   json.RawMessage `json:"input"`
	IsError bool            `json:"is_error"`
	ToolID  string          `json:"tool_use_id"`
	ID      string          `json:"id"`
}

func readRecent(path string, size int64, steps int) *Recent {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	off := int64(0)
	n := size
	if size > recentTailBytes {
		off, n = size-recentTailBytes, recentTailBytes
	}
	buf := make([]byte, n)
	if _, err := f.ReadAt(buf, off); err != nil {
		return nil
	}
	var msgs []tailMessage
	locs := messageStart.FindAllIndex(buf, -1)
	for _, l := range locs {
		dec := json.NewDecoder(strings.NewReader(string(buf[l[0]:])))
		var m tailMessage
		if dec.Decode(&m) == nil {
			msgs = append(msgs, m)
		}
	}
	out := &Recent{Steps: []RecentStep{}}
	failed := map[string]bool{}
	for _, m := range msgs {
		var blocks []tailBlock
		if json.Unmarshal(m.Content, &blocks) != nil {
			var s string
			if json.Unmarshal(m.Content, &s) == nil {
				blocks = []tailBlock{{Type: "text", Text: s}}
			}
		}
		for _, b := range blocks {
			if b.Type == "tool_result" && b.IsError {
				failed[b.ToolID] = true
			}
		}
	}
	var all []RecentStep
	var ids []string
	for _, m := range msgs {
		var blocks []tailBlock
		_ = json.Unmarshal(m.Content, &blocks)
		if len(blocks) == 0 {
			var s string
			if json.Unmarshal(m.Content, &s) == nil {
				blocks = []tailBlock{{Type: "text", Text: s}}
			}
		}
		for _, b := range blocks {
			switch {
			case m.Role == "assistant" && b.Type == "tool_use":
				all = append(all, RecentStep{Tool: b.Name, What: stepWhat(b.Name, b.Input), At: m.Timestamp})
				ids = append(ids, b.ID)
			case m.Role == "assistant" && b.Type == "text" && strings.TrimSpace(b.Text) != "":
				out.LastText = strings.TrimSpace(b.Text)
			case m.Role == "user" && b.Type == "text" && strings.TrimSpace(b.Text) != "" && !strings.HasPrefix(strings.TrimSpace(b.Text), "<"):
				out.Asked = strings.TrimSpace(b.Text)
			}
		}
		if !m.Timestamp.IsZero() {
			out.LastAt = m.Timestamp
		}
	}
	for i := range all {
		all[i].Failed = failed[ids[i]]
	}
	if len(all) > steps {
		all = all[len(all)-steps:]
	}
	out.Steps = all
	if len(out.LastText) > 600 {
		out.LastText = out.LastText[len(out.LastText)-600:]
	}
	if len(out.Asked) > 300 {
		out.Asked = out.Asked[:300]
	}
	return out
}

// stepWhat is a few words on what a tool call was about: the command, the
// file, the query.
func stepWhat(tool string, input json.RawMessage) string {
	var in map[string]any
	if json.Unmarshal(input, &in) != nil {
		return ""
	}
	for _, k := range []string{"intent", "description", "command", "file_path", "path", "query", "pattern", "url", "prompt"} {
		if v, ok := in[k].(string); ok && strings.TrimSpace(v) != "" {
			v = strings.Join(strings.Fields(v), " ")
			if k == "file_path" || k == "path" {
				v = filepath.Base(v)
			}
			if len(v) > 90 {
				v = v[:90] + "…"
			}
			return v
		}
	}
	return ""
}
