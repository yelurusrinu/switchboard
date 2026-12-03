package dispatchhome

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// CopyTree copies everything under src into dst without ever deleting or overwriting: a file that already exists
// in dst is left alone, so running it twice (or after the app has started writing to the new place) is harmless.
// The source is never touched. It returns how many files it copied. A missing src is not an error (nothing to do).
//
// This is how the pet's folder moves from ~/.jcode/assistant to ~/.dispatch/pet: a copy first, and the old folder
// stays until the person removes it, so a bad move can always be undone by pointing back at the old one.
func CopyTree(src, dst string) (int, error) {
	info, err := os.Stat(src)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	if !info.IsDir() {
		return 0, fmt.Errorf("%s is not a folder", src)
	}
	if absSrc, e1 := filepath.Abs(src); e1 == nil {
		if absDst, e2 := filepath.Abs(dst); e2 == nil && absSrc == absDst {
			return 0, nil
		}
	}
	copied := 0
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if !d.Type().IsRegular() { // symlinks and the like are not followed or recreated
			return nil
		}
		if _, err := os.Lstat(target); err == nil {
			return nil
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		mode := os.FileMode(0o600)
		if fi, err := d.Info(); err == nil {
			mode = fi.Mode().Perm()
		}
		out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			_ = os.Remove(target) // never leave half a file that the next run would treat as done
			return err
		}
		copied++
		return out.Close()
	})
	return copied, err
}
