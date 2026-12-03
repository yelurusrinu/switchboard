package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

// Bridge relays MCP over stdio to the app's HTTP endpoint, for clients that
// start a command (jcode, Codex, Claude Desktop). One JSON-RPC message per
// line in, one per line out.
func Bridge(ctx context.Context, endpoint, token string, in io.Reader, out io.Writer) error {
	return BridgeWith(ctx, endpoint, token, nil, in, out)
}

// BridgeWith is Bridge with a way to get a fresh token. The app replaces its
// agent token whenever it is restarted or the client is re-allowed, and a
// bridge that was started earlier (jcode keeps one running for days) still
// holds the old one, so every call failed with "a Dispatch MCP token is
// required" until someone restarted the client. When the app refuses the token,
// refresh asks for the current one and the request is tried once more.
func BridgeWith(ctx context.Context, endpoint, token string, refresh func() string, in io.Reader, out io.Writer) error {
	client := &http.Client{Timeout: 60 * time.Second}
	// endpoint may list several addresses, comma separated. The app listens on
	// 7777 in the desktop shell and 7788 elsewhere, so a bridge configured once
	// (jcode's mcp.json carries no address) tries each until one answers, and
	// keeps using the one that did.
	endpoints := splitEndpoints(endpoint)
	current := 0
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	w := bufio.NewWriter(out)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		post := func(tok string) (*http.Response, error) {
			var lastErr error
			for i := 0; i < len(endpoints); i++ {
				idx := (current + i) % len(endpoints)
				req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoints[idx], bytes.NewReader(line))
				if err != nil {
					return nil, err
				}
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Accept", "application/json")
				req.Header.Set("Authorization", "Bearer "+tok)
				res, err := client.Do(req)
				if err == nil {
					current = idx
					return res, nil
				}
				lastErr = err
			}
			return nil, lastErr
		}
		res, err := post(token)
		if err != nil {
			writeBridgeError(w, line, "Dispatch is not running (open the Dispatch app): "+err.Error())
			continue
		}
		if res.StatusCode == http.StatusUnauthorized && refresh != nil {
			// The token may have been replaced since this bridge started.
			if fresh := strings.TrimSpace(refresh()); fresh != "" && fresh != token {
				res.Body.Close()
				token = fresh
				if res, err = post(token); err != nil {
					writeBridgeError(w, line, "Dispatch is not running (open the Dispatch app): "+err.Error())
					continue
				}
			}
		}
		body, _ := io.ReadAll(io.LimitReader(res.Body, 16<<20))
		res.Body.Close()
		switch {
		case res.StatusCode == http.StatusAccepted || len(bytes.TrimSpace(body)) == 0:
			// A notification: nothing to send back.
		case res.StatusCode >= 300:
			writeBridgeError(w, line, strings.TrimSpace(string(body)))
		default:
			_, _ = w.Write(bytes.TrimSpace(body))
			_ = w.WriteByte('\n')
		}
		if err := w.Flush(); err != nil {
			return err
		}
	}
	return sc.Err()
}

func splitEndpoints(s string) []string {
	var out []string
	for _, e := range strings.Split(s, ",") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		out = []string{s}
	}
	return out
}

// DefaultEndpoints are the addresses the app is known to listen on.
const DefaultEndpoints = "http://127.0.0.1:7788/mcp,http://127.0.0.1:7777/mcp"

func writeBridgeError(w *bufio.Writer, line []byte, msg string) {
	var req struct {
		ID json.RawMessage `json:"id"`
	}
	if json.Unmarshal(line, &req) != nil || len(req.ID) == 0 || string(req.ID) == "null" {
		return // a notification: nobody is waiting for an answer
	}
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32000, "message": msg}})
	_, _ = w.Write(b)
	_ = w.WriteByte('\n')
	_ = w.Flush()
}
