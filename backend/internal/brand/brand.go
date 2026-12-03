// Package brand is the one place the app's name is written down.
//
// Change Name and everything that is named after the app follows: the folders under %LOCALAPPDATA% and %APPDATA% on
// Windows, the Windows installer's product name, window title and log folder (scripts/build-app.sh reads this through
// `go run ./cmd/brand`), the managed jcode folder, the pet and settings homes. A release can also set it without
// editing code: go build -ldflags "-X github.com/bhargava/equal-work-manager/backend/internal/brand.Name=Acme".
//
// What deliberately does NOT follow it, because renaming would strand existing users' data or break a contract:
//   - On macOS and Linux the database folder stays "jcode-manager" (see LegacyDataDir) and pasted images stay in
//     ".jcode-manager": existing installs keep their groups, tags, tokens and notes.
//   - The web UI's own page title and manifest (web/index.html, web/public/manifest.webmanifest) are static files.
//   - Wire identifiers sent to jcode (ClientName "jcode-manager/...") and the Go module path.
package brand

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Name is the product name people see.
var Name = "Dispatch"

// Slug is Name as a lower-case, folder-safe word ("dispatch"), for dot folders and identifiers.
func Slug() string {
	var b strings.Builder
	for _, r := range strings.ToLower(Name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "app"
	}
	return b.String()
}

// Identifier is the reverse-DNS app id the Windows installer registers.
func Identifier() string { return "work.equal." + Slug() }

// LegacyDataDir is where the Manager's database lived before the app had a name of its own. Kept on macOS and Linux so
// an upgrade finds its data.
const LegacyDataDir = "jcode-manager"

// DataDir is the folder under base (the user's config dir) that holds the database and the app's private files.
// On Windows it is the app's name, unless an earlier build already made the legacy folder and nothing is in the new one:
// then the legacy one is kept, so a test install is not orphaned.
func DataDir(base string) string {
	name := DataDirName()
	if runtime.GOOS == "windows" {
		if _, err := os.Stat(filepath.Join(base, name)); err != nil {
			if _, err := os.Stat(filepath.Join(base, LegacyDataDir)); err == nil {
				return filepath.Join(base, LegacyDataDir)
			}
		}
	}
	return filepath.Join(base, name)
}

// DataDirName is the folder (under the user's config dir) that holds the database: the app's name on Windows, which has
// no older installs, and the legacy name everywhere else.
func DataDirName() string {
	if runtime.GOOS == "windows" {
		return Name
	}
	return LegacyDataDir
}

// ProjectDirName is the hidden folder the app makes inside a project (pasted images): ".dispatch" on Windows, the old
// ".jcode-manager" elsewhere so existing projects keep working.
func ProjectDirName() string {
	if runtime.GOOS == "windows" {
		return "." + Slug()
	}
	return ".jcode-manager"
}
