package update

// The phone app's own update (option 1 of "can the mobile app auto upgrade?").
//
// Almost everything in the Android app is the web UI, which is the part that
// changes. The phone cannot replace its own APK silently, but it can fetch
// new screens from the Mac it is paired with and use them from the next start.
//
// The Mac already serves its embedded web UI to paired phones without a login
// (it carries no data). At build time WritePhoneUI adds two files to that UI:
//
//	phone-ui.zip   every file of the UI, zipped (about a quarter of the size)
//	phone-ui.json  the signed list: the zip's hash, and every file's hash
//
// The list is signed with the same Ed25519 key that signs Mac updates. The
// phone's native code checks the signature against a key built into the APK,
// then the zip, then every file against its hash, before it will run any of
// it. A Mac, a relay or a network in the middle can refuse to serve it, but
// cannot change it, and cannot serve an older one (the phone only moves up).

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// The two files the phone asks the Mac for, next to the UI.
const (
	PhoneUIFile  = "phone-ui.json"
	PhoneZipFile = "phone-ui.zip"
)

// PhoneFile is one file of the bundle.
type PhoneFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// PhoneManifest is what gets signed. It is signed as the exact string inside
// PhoneUI.Manifest, so no one has to agree on how to print JSON.
type PhoneManifest struct {
	Version string `json:"version"`
	// MinShell is the oldest native app that can run this UI. A bundle that
	// needs a newer shell than the phone has is not installed (the phone says
	// it needs a new APK instead).
	MinShell  int         `json:"minShell"`
	ZipSHA256 string      `json:"zipSha256"`
	ZipSize   int64       `json:"zipSize"`
	Files     []PhoneFile `json:"files"`
}

// PhoneUI is the phone-ui.json file.
type PhoneUI struct {
	Manifest  string `json:"manifest"`
	Signature string `json:"signature"`
}

func skipPhone(rel string) bool {
	return rel == PhoneUIFile || rel == PhoneZipFile || strings.HasPrefix(filepath.Base(rel), ".")
}

// BuildPhoneBundle lists every file under dir, sorted so the same tree always
// gives the same bytes, and zips them in that order with a fixed time.
func BuildPhoneBundle(dir, version string, minShell int) (manifest []byte, zipped []byte, err error) {
	if strings.TrimSpace(version) == "" {
		return nil, nil, errors.New("a version is required")
	}
	if minShell < 1 {
		minShell = 1
	}
	type entry struct {
		rel string
		raw []byte
	}
	var entries []entry
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if skipPhone(rel) {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		entries = append(entries, entry{rel, raw})
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	hasIndex := false
	for _, e := range entries {
		if e.rel == "index.html" {
			hasIndex = true
		}
	}
	if !hasIndex {
		return nil, nil, errors.New("the UI has no index.html: build the web app first")
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].rel < entries[j].rel })

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := make([]PhoneFile, 0, len(entries))
	for _, e := range entries {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: e.rel, Method: zip.Deflate, Modified: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			return nil, nil, err
		}
		if _, err := w.Write(e.raw); err != nil {
			return nil, nil, err
		}
		files = append(files, PhoneFile{Path: e.rel, SHA256: sha256Hex(e.raw), Size: int64(len(e.raw))})
	}
	if err := zw.Close(); err != nil {
		return nil, nil, err
	}
	manifest, err = json.Marshal(PhoneManifest{
		Version: version, MinShell: minShell,
		ZipSHA256: sha256Hex(buf.Bytes()), ZipSize: int64(buf.Len()), Files: files,
	})
	return manifest, buf.Bytes(), err
}

// WritePhoneUI writes dir/phone-ui.zip and dir/phone-ui.json. sign turns the
// manifest bytes into a base64 Ed25519 signature (cmd/sign-update holds the key).
func WritePhoneUI(dir, version string, minShell int, sign func([]byte) string) error {
	m, z, err := BuildPhoneBundle(dir, version, minShell)
	if err != nil {
		return err
	}
	out, err := json.Marshal(PhoneUI{Manifest: string(m), Signature: sign(m)})
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, PhoneZipFile), z, 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, PhoneUIFile), out, 0o644)
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
