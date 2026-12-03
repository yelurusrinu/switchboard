//go:build !windows

package inbox

// newDPAPISecrets is the Windows secret store; nothing else has one.
func newDPAPISecrets() Secrets { return nil }
