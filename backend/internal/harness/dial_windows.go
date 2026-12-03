//go:build windows

package harness

import (
	"context"
	"net"

	"github.com/Microsoft/go-winio"
)

// dialBridge connects to the bridge's named pipe, whose name TransportEndpoint
// derives from the socket path.
func dialBridge(ctx context.Context, socketPath string) (net.Conn, error) {
	return winio.DialPipeContext(ctx, TransportEndpoint(socketPath))
}
