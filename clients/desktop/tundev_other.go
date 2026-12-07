//go:build !windows

package main

import (
	"github.com/xjasonlyu/tun2socks/v2/core/device"
	"github.com/xjasonlyu/tun2socks/v2/core/device/tun"
)

// openDevice creates the tunnel interface (utunN on macOS, agentmesh0 on Linux).
// IPv6 is kept out of it with reject routes (see netcfg_*.go).
func openDevice() (device.Device, error) { return tun.Open(tunName, mtu) }
