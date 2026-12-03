//go:build windows

package inbox

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// dpapiSecrets is the Windows stand-in for the macOS keychain. Each value is
// encrypted with DPAPI (CryptProtectData), which ties it to the signed-in
// Windows user: the file is useless to another account or another machine.
// The ciphertexts live in one JSON file in the user's config folder.
type dpapiSecrets struct {
	mu   sync.Mutex
	path string
}

func newDPAPISecrets() Secrets {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return nil
	}
	return &dpapiSecrets{path: filepath.Join(dir, "WorkManager", "secrets.json")}
}

func (*dpapiSecrets) Durable() bool { return true }

func (d *dpapiSecrets) load() map[string]string {
	m := map[string]string{}
	if raw, err := os.ReadFile(d.path); err == nil {
		_ = json.Unmarshal(raw, &m)
	}
	return m
}

func (d *dpapiSecrets) save(m map[string]string) error {
	if err := os.MkdirAll(filepath.Dir(d.path), 0o700); err != nil {
		return err
	}
	raw, _ := json.Marshal(m)
	tmp := d.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, d.path)
}

func (d *dpapiSecrets) Get(key string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	enc, ok := d.load()[keychainService+"/"+key]
	if !ok {
		return "", ErrNoSecret
	}
	blob, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return "", ErrNoSecret
	}
	plain, err := dpapi(blob, false)
	if err != nil {
		return "", ErrNoSecret
	}
	return string(plain), nil
}

func (d *dpapiSecrets) Set(key, value string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	blob, err := dpapi([]byte(value), true)
	if err != nil {
		return err
	}
	m := d.load()
	m[keychainService+"/"+key] = base64.StdEncoding.EncodeToString(blob)
	return d.save(m)
}

func (d *dpapiSecrets) Delete(key string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	m := d.load()
	delete(m, keychainService+"/"+key)
	return d.save(m)
}

func dpapi(in []byte, protect bool) ([]byte, error) {
	if len(in) == 0 {
		in = []byte{0}
		if !protect {
			return nil, errors.New("empty blob")
		}
	}
	src := windows.DataBlob{Size: uint32(len(in)), Data: &in[0]}
	var out windows.DataBlob
	var err error
	if protect {
		err = windows.CryptProtectData(&src, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&src, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}
