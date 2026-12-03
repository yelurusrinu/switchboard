package api

import (
	"encoding/base64"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/mcp"
)

// Files named in a tool call, read from this Mac and ready to send.

// maxAttachBytes is what one Slack message may carry: 50 MB, which is what Slack itself takes. The DM route's body limit
// (slackMessageLimit) counts the base64 form, a third larger than the file, so it is set to fit exactly this.
const maxAttachBytes = 50 << 20

type attachedFile struct {
	Name     string `json:"name"`
	Mimetype string `json:"mimetype"`
	Data     string `json:"data"`
}

// attachableFiles reads the files a call names. Only regular files the person
// could read themselves: a folder, a missing path or an over-large total is an
// error that says which.
func attachableFiles(a map[string]any) ([]attachedFile, error) {
	var out []attachedFile
	total := 0
	for _, p := range mcp.List(a, "files") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				p = filepath.Join(home, p[2:])
			}
		}
		st, err := os.Stat(p)
		if err != nil {
			return nil, fmt.Errorf("cannot find %s", p)
		}
		if !st.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a file", p)
		}
		total += int(st.Size())
		if total > maxAttachBytes {
			return nil, fmt.Errorf("the files are too large to send together (50 MB at most)")
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("cannot read %s", p)
		}
		out = append(out, attachedFile{
			Name:     filepath.Base(p),
			Mimetype: mime.TypeByExtension(strings.ToLower(filepath.Ext(p))),
			Data:     base64.StdEncoding.EncodeToString(data),
		})
	}
	return out, nil
}

// attachedNote is " (+2 files)" for the approval summary, so the person sees
// that files go with the message before they approve it.
func attachedNote(a map[string]any) string {
	var names []string
	for _, p := range mcp.List(a, "files") {
		if p = strings.TrimSpace(p); p != "" {
			names = append(names, filepath.Base(p))
		}
	}
	if len(names) == 0 {
		return ""
	}
	return " (with " + strings.Join(names, ", ") + ")"
}
