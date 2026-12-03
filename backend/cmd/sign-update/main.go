// Command sign-update signs a Work Manager update package (Ed25519), the way
// equal-focus's release signs its Tauri bundle.
//
//	go run ./cmd/sign-update -keygen            # once: writes the key pair
//	go run ./cmd/sign-update Work.Manager.app.tar.gz   # prints the signature
//
// The private key lives in ~/.config/work-manager/update-signing.key and never
// in the repo; the public key is internal/update/pubkey.go.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/update"
)

func keyPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "work-manager", "update-signing.key")
}

func main() {
	keygen := flag.Bool("keygen", false, "create the signing key pair")
	ui := flag.String("ui", "", "sign the phone UI in this directory (writes phone-ui.json); needs -version")
	version := flag.String("version", "", "version for -ui")
	minShell := flag.Int("min-shell", 1, "oldest phone app shell that can run this UI, for -ui")
	flag.Parse()
	if *keygen {
		if _, err := os.Stat(keyPath()); err == nil {
			fmt.Fprintln(os.Stderr, "a key already exists at", keyPath())
			os.Exit(1)
		}
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			panic(err)
		}
		_ = os.MkdirAll(filepath.Dir(keyPath()), 0o700)
		if err := os.WriteFile(keyPath(), []byte(base64.StdEncoding.EncodeToString(priv.Seed())+"\n"), 0o600); err != nil {
			panic(err)
		}
		fmt.Println(base64.StdEncoding.EncodeToString(pub))
		return
	}
	if flag.NArg() != 1 && *ui == "" {
		fmt.Fprintln(os.Stderr, "usage: sign-update <file> | -keygen | -ui <dir> -version <v>")
		os.Exit(2)
	}
	raw, err := os.ReadFile(keyPath())
	if err != nil {
		fmt.Fprintln(os.Stderr, "no signing key at", keyPath())
		os.Exit(1)
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(seed) != ed25519.SeedSize {
		fmt.Fprintln(os.Stderr, "the signing key is not valid")
		os.Exit(1)
	}
	if *ui != "" {
		priv := ed25519.NewKeyFromSeed(seed)
		err := update.WritePhoneUI(*ui, *version, *minShell, func(b []byte) string {
			return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, b))
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "phone UI:", err)
			os.Exit(1)
		}
		fmt.Println("signed", *ui+"/"+update.PhoneUIFile)
		return
	}
	data, err := os.ReadFile(flag.Arg(0))
	if err != nil {
		panic(err)
	}
	fmt.Println(base64.StdEncoding.EncodeToString(ed25519.Sign(ed25519.NewKeyFromSeed(seed), data)))
}
