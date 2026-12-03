// Package harness is the only code in this repository that speaks the jcode
// harness API. It mirrors the wire contract of the official protocol v1
// (crates/jcode-harness-api, as published in @1jehuang/jcode-sdk) and makes no
// use of jcode internals, TUI output, or undocumented state files.
package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// RuntimeDir mirrors the SDK's runtimeDir(): the directory holding jcode's
// sockets. The bridge and every client must resolve the same directory or
// nothing can connect, so these rules follow the upstream module exactly.
func RuntimeDir() string {
	if explicit := os.Getenv("JCODE_RUNTIME_DIR"); explicit != "" {
		return explicit
	}
	if xdg := os.Getenv("XDG_RUNTIME_DIR"); xdg != "" {
		return xdg
	}
	if runtime.GOOS == "darwin" {
		if tmp := os.Getenv("TMPDIR"); tmp != "" {
			return tmp
		}
	}
	return filepath.Join(os.TempDir(), "jcode-"+userDiscriminator())
}

func userDiscriminator() string {
	var raw string
	if runtime.GOOS == "windows" {
		raw = firstNonEmpty(os.Getenv("USERNAME"), os.Getenv("USER"))
	} else {
		raw = firstNonEmpty(os.Getenv("UID"), os.Getenv("USER"))
	}
	if raw == "" {
		raw = "user"
	}
	return sanitize(raw)
}

func sanitize(raw string) string {
	var b strings.Builder
	for _, ch := range raw {
		if ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_' {
			b.WriteRune(ch)
		}
		if b.Len() >= 64 {
			break
		}
	}
	if b.Len() == 0 {
		return "user"
	}
	return b.String()
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// APISocketPath is the path of the versioned harness API socket.
// JCODE_API_SOCKET overrides it.
func APISocketPath() string {
	if explicit := os.Getenv("JCODE_API_SOCKET"); explicit != "" {
		return explicit
	}
	return filepath.Join(RuntimeDir(), "jcode-api.sock")
}

// TransportEndpoint is the address a client dials for a socket path. On Unix
// that is the path itself; on Windows the bridge publishes a named pipe whose
// name is derived from the path.
func TransportEndpoint(socketPath string) string {
	if runtime.GOOS != "windows" {
		return socketPath
	}
	stem := sanitize(strings.TrimSuffix(filepath.Base(socketPath), filepath.Ext(socketPath)))
	if len(stem) > 32 {
		stem = stem[:32]
	}
	if stem == "user" || stem == "" {
		stem = "jcode"
	}
	normalized := strings.ToLower(strings.ReplaceAll(socketPath, `\`, "/"))
	sum := sha256.Sum256([]byte(normalized))
	return `\\.\pipe\` + stem + "-" + hex.EncodeToString(sum[:])[:16]
}
