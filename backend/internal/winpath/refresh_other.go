//go:build !windows

package winpath

// Refresh is a Windows concern: the Mac app widens PATH for its server itself, and nothing else changes it.
func Refresh() {}
