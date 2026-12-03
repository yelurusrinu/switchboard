//go:build !windows

package update

import "errors"

func startDetached(string) error { return errors.New("not on Windows") }
