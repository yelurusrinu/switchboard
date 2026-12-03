//go:build !windows

package harness

import (
	"context"
	"net"
)

// dialBridge connects to the bridge's Unix socket.
func dialBridge(ctx context.Context, socketPath string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "unix", TransportEndpoint(socketPath))
}
