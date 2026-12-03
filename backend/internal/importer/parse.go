package importer

/**
 * Reading a transcript exported by the Manager, to start a session from it.
 *
 * Two formats, both written by web/src/lib/exportTranscript.ts:
 *
 *  - JSON: {title, sessionId, workingDir?, model?, exportedAt, entries:[{kind, text, tool?, detail?}]}
 *  - Markdown: "# <title>", a "- Session/Directory/Model/Exported" list, then
 *    entries separated by "---", each headed "### You|Agent|Reasoning|System|
 *    Error|Notice" or "### Tool: `name` (status)".
 *
 * Only this app's own exports are accepted: anything else is refused with a
 * reason, rather than half-parsed into a conversation the agent then trusts.
 */

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Entry is one turn of an imported transcript.
type Entry struct {
	// Kind is user, assistant, reasoning, tool, system, error or notice.
	Kind string `json:"kind"`
	Text string `json:"text"`
	// Tool is set for kind "tool": its name and output, when exported.
	ToolName   string `json:"toolName,omitempty"`
	ToolOutput string `json:"toolOutput,omitempty"`
}

// Transcript is a parsed export.
type Transcript struct {
	Title      string  `json:"title"`
	SessionID  string  `json:"sessionId,omitempty"`
	WorkingDir string  `json:"workingDir,omitempty"`
	Model      string  `json:"model,omitempty"`
	Format     string  `json:"format"`
	Entries    []Entry `json:"entries"`
}

// ErrNotAnExport means the file is not a Manager transcript export.
var ErrNotAnExport = errors.New("this is not a transcript exported from Dispatch")

// Parse detects the format and reads the transcript.
func Parse(data []byte) (*Transcript, error) {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil, ErrNotAnExport
	}
	if strings.HasPrefix(trimmed, "{") {
		return parseJSON([]byte(trimmed))
	}
	return parseMarkdown(trimmed)
}

func parseJSON(data []byte) (*Transcript, error) {
	var raw struct {
		Title      string `json:"title"`
		SessionID  string `json:"sessionId"`
		WorkingDir string `json:"workingDir"`
		Model      string `json:"model"`
		Entries    []struct {
			Kind   string `json:"kind"`
			Text   string `json:"text"`
			Detail string `json:"detail"`
			Tool   *struct {
				Name   string `json:"name"`
				Output string `json:"output"`
				Error  string `json:"error"`
			} `json:"tool"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotAnExport, err)
	}
	if raw.Entries == nil {
		return nil, fmt.Errorf("%w: no entries", ErrNotAnExport)
	}
	t := &Transcript{Title: raw.Title, SessionID: raw.SessionID, WorkingDir: raw.WorkingDir, Model: raw.Model, Format: "json"}
	for _, e := range raw.Entries {
		entry := Entry{Kind: e.Kind, Text: e.Text}
		if e.Tool != nil {
			entry.ToolName = e.Tool.Name
			entry.ToolOutput = strings.TrimSpace(e.Tool.Output + "\n" + e.Tool.Error)
		}
		if e.Detail != "" && entry.Kind != "tool" {
			entry.Text = strings.TrimSpace(entry.Text + "\n\n" + e.Detail)
		}
		if knownKind(entry.Kind) {
			t.Entries = append(t.Entries, entry)
		}
	}
	return t, nil
}

var (
	headingKinds = map[string]string{
		"You": "user", "Agent": "assistant", "Reasoning": "reasoning",
		"System": "system", "Error": "error", "Notice": "notice",
	}
	toolHeading = regexp.MustCompile("^### Tool: `([^`]*)`")
	metaLine    = regexp.MustCompile("^- (Session|Directory|Model|Exported): ?(.*)$")
)

func knownKind(kind string) bool {
	switch kind {
	case "user", "assistant", "reasoning", "tool", "system", "error", "notice":
		return true
	}
	return false
}

/**
 * parseMarkdown walks the export line by line. Entries are split on "---"
 * lines outside code fences, so a "---" inside an agent's reply or a tool's
 * output (a YAML front matter, a diff) does not cut an entry in half.
 */
func parseMarkdown(text string) (*Transcript, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "# ") {
		return nil, fmt.Errorf("%w: it should start with the session title", ErrNotAnExport)
	}
	t := &Transcript{Title: strings.TrimSpace(strings.TrimPrefix(lines[0], "# ")), Format: "markdown"}

	var blocks [][]string
	var current []string
	fence := ""
	inHeader := true
	for _, line := range lines[1:] {
		if fence == "" && strings.TrimSpace(line) == "---" {
			if inHeader {
				inHeader = false
			} else {
				blocks = append(blocks, current)
			}
			current = nil
			continue
		}
		if inHeader {
			if m := metaLine.FindStringSubmatch(line); m != nil {
				value := strings.Trim(strings.TrimSpace(m[2]), "`")
				switch m[1] {
				case "Session":
					t.SessionID = value
				case "Directory":
					t.WorkingDir = value
				case "Model":
					t.Model = value
				}
			}
			continue
		}
		fence = trackFence(fence, line)
		current = append(current, line)
	}
	if !inHeader {
		blocks = append(blocks, current)
	}
	if inHeader || t.SessionID == "" {
		return nil, fmt.Errorf("%w: no session details or entries found", ErrNotAnExport)
	}

	/*
	 * A block with no "### " heading is not an entry: it is the rest of the
	 * previous one, split by a "---" the author typed outside a code fence
	 * (the exporter writes prompts verbatim). It is joined back on, with the
	 * divider restored.
	 */
	var merged [][]string
	for _, block := range blocks {
		if !startsWithHeading(block) && len(merged) > 0 {
			last := merged[len(merged)-1]
			merged[len(merged)-1] = append(append(last, "---"), block...)
			continue
		}
		merged = append(merged, block)
	}
	for _, block := range merged {
		if entry, ok := parseBlock(block); ok {
			t.Entries = append(t.Entries, entry)
		}
	}
	return t, nil
}

// trackFence reports the open code fence after this line ("" when closed).
func trackFence(open, line string) string {
	trimmed := strings.TrimSpace(line)
	ticks := 0
	for ticks < len(trimmed) && trimmed[ticks] == '`' {
		ticks++
	}
	if ticks < 3 {
		return open
	}
	marker := trimmed[:ticks]
	if open == "" {
		return marker
	}
	if marker == open && strings.TrimSpace(trimmed[ticks:]) == "" {
		return ""
	}
	return open
}

func startsWithHeading(block []string) bool {
	for _, line := range block {
		if strings.TrimSpace(line) == "" {
			continue
		}
		return strings.HasPrefix(line, "### ")
	}
	return false
}

func parseBlock(block []string) (Entry, bool) {
	// First non-blank line is the heading.
	i := 0
	for i < len(block) && strings.TrimSpace(block[i]) == "" {
		i++
	}
	if i == len(block) || !strings.HasPrefix(block[i], "### ") {
		return Entry{}, false
	}
	heading := block[i]
	body := strings.TrimSpace(strings.Join(block[i+1:], "\n"))

	if m := toolHeading.FindStringSubmatch(heading); m != nil {
		input, output := splitToolBody(body)
		return Entry{Kind: "tool", ToolName: m[1], Text: input, ToolOutput: output}, true
	}
	name := strings.TrimSpace(strings.TrimPrefix(heading, "### "))
	name = strings.TrimSuffix(name, " (in progress)")
	kind, ok := headingKinds[name]
	if !ok {
		return Entry{}, false
	}
	if kind == "reasoning" {
		body = unfence(body)
	}
	return Entry{Kind: kind, Text: body}, true
}

// splitToolBody separates a tool's input fence from its "Output:"/"Error:"
// sections, which the exporter writes as their own labelled fences.
func splitToolBody(body string) (input, output string) {
	var in, out []string
	target := &in
	for _, line := range strings.Split(body, "\n") {
		switch strings.TrimSpace(line) {
		case "Output:", "Error:":
			target = &out
			continue
		}
		*target = append(*target, line)
	}
	return unfence(strings.Join(in, "\n")), unfenceAll(strings.Join(out, "\n"))
}

// unfenceAll strips the fences around each of several fenced sections.
func unfenceAll(text string) string {
	var kept []string
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

// unfence strips one surrounding code fence, if the text is exactly one.
func unfence(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) >= 2 && strings.HasPrefix(lines[0], "```") && strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "```") {
		return strings.Join(lines[1:len(lines)-1], "\n")
	}
	return strings.TrimSpace(text)
}
