// Command brand prints the app's name for the build scripts, so the Windows installer's product name, window title and
// identifier come from internal/brand and not from a second copy.
package main

import (
	"encoding/json"
	"os"

	"github.com/bhargava/equal-work-manager/backend/internal/brand"
)

func main() {
	_ = json.NewEncoder(os.Stdout).Encode(map[string]string{
		"name": brand.Name, "slug": brand.Slug(), "identifier": brand.Identifier(),
	})
}
