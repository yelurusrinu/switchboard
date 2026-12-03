package api

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strings"
	"time"
)

func (s *Server) shiftReport(ctx context.Context, day string) (string, error) {
	lines, acts, err := s.Store.VoiceDay(ctx, day)
	if err != nil {
		return "", err
	}
	m, _ := s.Store.VoiceMetricsSummary(ctx)
	var b strings.Builder
	fmt.Fprintf(&b, "# Shift report: %s\n\n", day)
	questions := 0
	for _, l := range lines {
		if l.Role == "user" {
			questions++
		}
	}
	done, cancelled, pending := 0, 0, 0
	for _, a := range acts {
		switch a.Status {
		case "done":
			done++
		case "cancelled":
			cancelled++
		case "pending":
			pending++
		}
	}
	fmt.Fprintf(&b, "**%d** questions · **%d** records changed · **%d** cancelled · **%d** awaiting confirmation\n\n", questions, done, cancelled, pending)

	b.WriteString("## Records created or changed\n\n")
	if done == 0 {
		b.WriteString("None.\n\n")
	}
	for _, a := range acts {
		if a.Status != "done" {
			continue
		}
		fmt.Fprintf(&b, "- **%s** %s %s\n", recordID(a.Result), a.Readback, evidenceText(a.Evidence))
	}
	b.WriteString("\n")

	var tips []string
	for _, a := range acts {
		if a.Kind == "capture_knowledge" && a.Status == "done" {
			tips = append(tips, a.Readback)
		}
	}
	if len(tips) > 0 {
		b.WriteString("## Knowledge captured\n\n")
		for _, t := range tips {
			fmt.Fprintf(&b, "- %s\n", t)
		}
		b.WriteString("\n")
	}

	if pending > 0 {
		b.WriteString("## Still awaiting confirmation\n\n")
		for _, a := range acts {
			if a.Status == "pending" {
				fmt.Fprintf(&b, "- %s (%s)\n", a.Readback, a.ID)
			}
		}
		b.WriteString("\n")
	}

	b.WriteString("## Conversation\n\n")
	if len(lines) == 0 {
		b.WriteString("No conversation recorded today.\n\n")
	}
	for _, l := range lines {
		who := "Assistant"
		if l.Role == "user" {
			who = "Technician"
		}
		t := l.CreatedAt
		if len(t) >= 16 {
			t = t[11:16]
		}
		fmt.Fprintf(&b, "- `%s` **%s:** %s\n", t, who, l.Text)
	}
	fmt.Fprintf(&b, "\n## Voice quality\n\n- Turns: %d\n- First-audio latency p50 / p90: %d ms / %d ms\n- Languages: %s\n", m.Turns, m.P50FirstAudio, m.P90FirstAudio, or(strings.Join(m.Languages, ", "), "none yet"))
	return b.String(), nil
}

func recordID(result string) string {
	var r struct {
		ID  string `json:"id"`
		SKU string `json:"sku"`
	}
	_ = json.Unmarshal([]byte(result), &r)
	return or(or(r.ID, r.SKU), "done")
}

func evidenceText(ev json.RawMessage) string {
	var ids []string
	_ = json.Unmarshal(ev, &ids)
	if len(ids) == 0 {
		return ""
	}
	return "(based on " + strings.Join(ids, ", ") + ")"
}

func (s *Server) handleVoiceReport(w http.ResponseWriter, r *http.Request) {
	day := r.URL.Query().Get("day")
	if day == "" {
		day = time.Now().UTC().Format("2006-01-02")
	}
	md, err := s.shiftReport(r.Context(), day)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if r.URL.Query().Get("format") == "html" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="shift-report-%s.html"`, day))
		fmt.Fprint(w, reportHTML(day, md))
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"day": day, "markdown": md})
}

func (s *Server) handleCaptured(w http.ResponseWriter, r *http.Request) {
	docs, err := s.Store.CapturedDocs(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"tips": docs})
}

var (
	mdBold = regexp.MustCompile(`\*\*(.+?)\*\*`)
	mdCode = regexp.MustCompile("`(.+?)`")
)

func reportHTML(day, md string) string {
	var body strings.Builder
	inList := false
	for _, line := range strings.Split(md, "\n") {
		esc := html.EscapeString(line)
		esc = mdBold.ReplaceAllString(esc, "<b>$1</b>")
		esc = mdCode.ReplaceAllString(esc, "<code>$1</code>")
		isItem := strings.HasPrefix(line, "- ")
		if inList && !isItem {
			body.WriteString("</ul>")
			inList = false
		}
		switch {
		case strings.HasPrefix(line, "# "):
			body.WriteString("<h1>" + esc[2:] + "</h1>")
		case strings.HasPrefix(line, "## "):
			body.WriteString("<h2>" + esc[3:] + "</h2>")
		case isItem:
			if !inList {
				body.WriteString("<ul>")
				inList = true
			}
			body.WriteString("<li>" + esc[2:] + "</li>")
		case strings.TrimSpace(line) != "":
			body.WriteString("<p>" + esc + "</p>")
		}
	}
	if inList {
		body.WriteString("</ul>")
	}
	return `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Shift report ` + day + `</title>
<style>*{box-sizing:border-box;margin:0}body{font:15px/1.55 system-ui,sans-serif;color:#1c2430;background:#fff;max-width:760px;margin:0 auto;padding:32px 16px}h1{font-size:24px;margin-bottom:12px}h2{font-size:17px;margin:24px 0 8px}p{margin:8px 0}ul{padding-left:20px}li{margin:4px 0}code{background:#eef1f5;padding:1px 4px;border-radius:4px;font-size:13px}</style></head><body>` + body.String() + `</body></html>`
}
