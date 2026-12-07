//go:build !android && !ios

package tunnel

import (
	"context"
	"net"

	"github.com/xjasonlyu/tun2socks/v2/core/device"
)

// Desktop client hooks (clients/desktop). Kept out of the Android and iOS
// builds, so gomobile never sees these non-mobile types.

// StartDevice is Start for a TUN device the caller has already opened (a
// desktop utun / wintun / Linux tun interface). The engine closes dev on Stop.
func (e *Engine) StartDevice(dev device.Device, relayURL, ticket, caPEM string) error {
	return e.start(func() (device.Device, error) { return dev, nil }, relayURL, ticket, caPEM)
}

// SetDialer makes the relay connection use dial, so it can be pinned to the
// server's addresses and kept outside the tunnel. Call before Start.
func SetDialer(dial func(ctx context.Context, network, addr string) (net.Conn, error)) {
	dialContext = dial
}

// SetUserAgent sets the User-Agent of the relay connection.
func SetUserAgent(ua string) { userAgent = ua }
