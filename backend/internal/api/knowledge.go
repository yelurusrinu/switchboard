package api

import (
	"context"
	"github.com/bhargava/equal-work-manager/backend/internal/brand"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

/**
 * Knowledge for the live copilot (docs/MEETINGS_PLAN.md, M3): your own
 * policies and documents, searched when someone in a meeting asks a question
 * ("what are your RTO and RPO?").
 *
 * Files live in a folder on this Mac (Application Support/Dispatch/Knowledge,
 * or DISPATCH_KNOWLEDGE_DIR): Markdown and text as they are, PDFs through
 * pdftotext, Word and RTF through macOS textutil. They are cut into ~1,000
 * character passages and searched with BM25; the index is rebuilt when a
 * file changes. Nothing is uploaded: only the few passages that match go to
 * the AI with the question, as for any other AI feature.
 */

type passage struct {
	File  string
	Title string
	Text  string
	terms map[string]int
	n     int
}

type knowledgeIndex struct {
	mu     sync.Mutex
	dir    string
	stamp  string
	built  time.Time
	docs   []passage
	df     map[string]int
	avgLen float64
}

var knowledge = &knowledgeIndex{}

// KnowledgeDir is where the copilot's documents are.
func KnowledgeDir() string {
	if d := strings.TrimSpace(os.Getenv("DISPATCH_KNOWLEDGE_DIR")); d != "" {
		return d
	}
	if runtime.GOOS == "windows" {
		if cfg, err := os.UserConfigDir(); err == nil {
			return filepath.Join(cfg, brand.Name, "Knowledge")
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Application Support", "Dispatch", "Knowledge")
}

var wordRe = regexp.MustCompile(`[\p{L}\p{N}]+`)

var stop = map[string]bool{"the": true, "a": true, "an": true, "and": true, "or": true, "of": true, "to": true, "in": true, "is": true, "are": true, "what": true,
	"your": true, "our": true, "we": true, "you": true, "for": true, "on": true, "it": true, "be": true, "do": true, "does": true, "how": true, "can": true, "with": true,
	"that": true, "this": true, "is it": true, "as": true, "at": true, "by": true, "from": true, "have": true, "has": true, "will": true, "would": true, "could": true, "please": true, "tell": true, "me": true, "us": true}

func tokens(s string) []string {
	var out []string
	for _, w := range wordRe.FindAllString(strings.ToLower(s), -1) {
		if !stop[w] && len(w) > 1 {
			out = append(out, w)
		}
	}
	return out
}

// readDoc is a file's text, or "" for what cannot be read.
func readDoc(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".txt", ".markdown", ".csv", ".json", ".yaml", ".yml":
		b, err := os.ReadFile(path)
		if err != nil || len(b) > 5<<20 {
			return ""
		}
		return string(b)
	case ".pdf":
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "pdftotext", "-layout", path, "-").Output()
		if err != nil {
			return ""
		}
		return string(out)
	case ".docx", ".doc", ".rtf", ".odt", ".pages":
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "/usr/bin/textutil", "-convert", "txt", "-stdout", path).Output()
		if err != nil {
			return ""
		}
		return string(out)
	}
	return ""
}

// chunk cuts text into ~1,000 character passages on paragraph boundaries.
func chunk(text string) []string {
	paras := regexp.MustCompile(`\n\s*\n`).Split(text, -1)
	var out []string
	var cur strings.Builder
	for _, p := range paras {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if cur.Len() > 0 && cur.Len()+len(p) > 1000 {
			out = append(out, cur.String())
			cur.Reset()
		}
		for len(p) > 1600 {
			out = append(out, p[:1600])
			p = p[1600:]
		}
		if cur.Len() > 0 {
			cur.WriteString("\n\n")
		}
		cur.WriteString(p)
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// files lists the documents and a stamp that changes when any does.
func knowledgeFiles(dir string) ([]string, string) {
	var files []string
	var stamp strings.Builder
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		if info, err := d.Info(); err == nil && info.Size() < 50<<20 {
			files = append(files, p)
			stamp.WriteString(p + info.ModTime().String())
		}
		return nil
	})
	sort.Strings(files)
	return files, stamp.String()
}

// load (re)builds the index if the folder changed.
func (k *knowledgeIndex) load() {
	dir := KnowledgeDir()
	files, stamp := knowledgeFiles(dir)
	k.mu.Lock()
	defer k.mu.Unlock()
	if dir == k.dir && stamp == k.stamp {
		return
	}
	var docs []passage
	df := map[string]int{}
	total := 0
	for _, f := range files {
		title := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
		for _, c := range chunk(readDoc(f)) {
			p := passage{File: f, Title: title, Text: c, terms: map[string]int{}}
			// The file's name counts as part of every passage.
			for _, t := range append(tokens(c), tokens(title)...) {
				p.terms[t]++
				p.n++
			}
			for t := range p.terms {
				df[t]++
			}
			total += p.n
			docs = append(docs, p)
		}
	}
	k.dir, k.stamp, k.docs, k.df, k.built = dir, stamp, docs, df, time.Now()
	k.avgLen = 1
	if len(docs) > 0 {
		k.avgLen = float64(total) / float64(len(docs))
	}
}

// Search returns the best passages for a question (BM25).
func (k *knowledgeIndex) Search(q string, limit int) []passage {
	k.load()
	k.mu.Lock()
	defer k.mu.Unlock()
	qt := tokens(q)
	if len(qt) == 0 || len(k.docs) == 0 {
		return nil
	}
	type scored struct {
		i int
		s float64
	}
	var hits []scored
	N := float64(len(k.docs))
	for i, d := range k.docs {
		s := 0.0
		for _, t := range qt {
			f := float64(d.terms[t])
			if f == 0 {
				continue
			}
			idf := math.Log(1 + (N-float64(k.df[t])+0.5)/(float64(k.df[t])+0.5))
			s += idf * f * 2.2 / (f + 1.2*(0.25+0.75*float64(d.n)/k.avgLen))
		}
		if s > 0 {
			hits = append(hits, scored{i, s})
		}
	}
	sort.Slice(hits, func(a, b int) bool { return hits[a].s > hits[b].s })
	var out []passage
	for _, h := range hits {
		if len(out) == limit {
			break
		}
		out = append(out, k.docs[h.i])
	}
	return out
}

// Stats for Preferences: where, how many files and passages.
func (k *knowledgeIndex) Stats() (dir string, files int, passages int) {
	k.load()
	k.mu.Lock()
	defer k.mu.Unlock()
	seen := map[string]bool{}
	for _, d := range k.docs {
		seen[d.File] = true
	}
	return k.dir, len(seen), len(k.docs)
}

// questionRe: what looks like a question someone asked (heard text has no
// question marks, so the opening words matter as much).
var questionRe = regexp.MustCompile(`(?i)(\?\s*$|^(what|what's|whats|how|when|where|which|who|why|can you|could you|do you|does your|is there|are there|is your|are your|have you|tell me|can we|could we)\b)`)

// LooksLikeQuestion says whether a heard line is worth answering.
func LooksLikeQuestion(s string) bool {
	s = strings.TrimSpace(s)
	return len(tokens(s)) >= 2 && questionRe.MatchString(s)
}
