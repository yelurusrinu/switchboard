package inbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

/**
 * Sending files in a Slack reply, the way Slack now wants it (files.upload is
 * retired): for each file ask for an upload URL (files.getUploadURLExternal),
 * send the bytes there, then complete them all at once into the conversation
 * (files.completeUploadExternal) with the text as the message that carries
 * them, in the thread when it is one. Needs files:write; without it Slack
 * says missing_scope and the reply says to reconnect.
 */
type SlackUpload struct {
	Name, Mimetype string
	Data           []byte
}

const maxSlackUpload = 50 << 20

// ReplyWithFiles posts text and files as you in the DM or thread.
func (s *Slack) ReplyWithFiles(ctx context.Context, t SlackTarget, text string, files []SlackUpload) error {
	if len(files) == 0 {
		_, err := s.Reply(ctx, t, text)
		return err
	}
	toks, err := s.Token()
	if err != nil {
		return err
	}
	total := 0
	type done struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	var ids []done
	for _, f := range files {
		total += len(f.Data)
		if total > maxSlackUpload {
			return errors.New("the files are too large to send together (50 MB at most)")
		}
		var up struct {
			UploadURL string `json:"upload_url"`
			FileID    string `json:"file_id"`
		}
		if err := s.call(ctx, toks.AccessToken, "files.getUploadURLExternal", url.Values{"filename": {f.Name}, "length": {strconv.Itoa(len(f.Data))}}, &up); err != nil {
			return err
		}
		if up.UploadURL == "" {
			return errors.New("Slack gave no upload address")
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, up.UploadURL, bytes.NewReader(f.Data))
		req.Header.Set("Content-Type", mimeOr(f.Mimetype))
		hc := s.HTTP
		if hc == nil {
			hc = &http.Client{Timeout: 2 * time.Minute}
		}
		res, err := hc.Do(req)
		if err != nil {
			return fmt.Errorf("uploading %s: %w", f.Name, err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("uploading %s: HTTP %d", f.Name, res.StatusCode)
		}
		ids = append(ids, done{ID: up.FileID, Title: f.Name})
	}
	body := map[string]any{"files": ids, "channel_id": t.Channel}
	if text != "" {
		body["initial_comment"] = s.slackText(ctx, toks.AccessToken, text)
	}
	if t.ThreadTS != "" {
		body["thread_ts"] = t.ThreadTS
	}
	return s.post(ctx, toks.AccessToken, "files.completeUploadExternal", body, nil)
}
