package main

import (
	"sync"

	"github.com/xjasonlyu/tun2socks/v2/core/device"
	"github.com/xjasonlyu/tun2socks/v2/core/device/iobased"
	wgtun "golang.zx2c4.com/wireguard/tun"
)

// openDevice creates the Wintun adapter. IPv6 is routed into it, so it cannot
// leak around the exit node, and dropped here: exit nodes carry IPv4, and a
// dropped IPv6 attempt makes apps fall back to IPv4 at once (Windows has no
// reject routes, and the tunnel stack would otherwise accept IPv6 connections
// it cannot complete).
func openDevice() (device.Device, error) {
	nt, err := wgtun.CreateTUN(tunName, mtu)
	if err != nil {
		return nil, err
	}
	rw := &ipv4Only{nt: nt, bufs: make([][]byte, 1), sizes: make([]int, 1)}
	ep, err := iobased.New(rw, mtu, 0)
	if err != nil {
		_ = nt.Close()
		return nil, err
	}
	return &winDevice{Endpoint: ep, nt: nt}, nil
}

type ipv4Only struct {
	nt    wgtun.Device
	rmu   sync.Mutex
	wmu   sync.Mutex
	bufs  [][]byte
	sizes []int
}

func (r *ipv4Only) Read(p []byte) (int, error) {
	r.rmu.Lock()
	defer r.rmu.Unlock()
	for {
		r.bufs[0] = p
		if _, err := r.nt.Read(r.bufs, r.sizes, 0); err != nil {
			return 0, err
		}
		n := r.sizes[0]
		if n > 0 && p[0]>>4 == 4 {
			return n, nil
		}
	}
}

func (r *ipv4Only) Write(p []byte) (int, error) {
	r.wmu.Lock()
	defer r.wmu.Unlock()
	if _, err := r.nt.Write([][]byte{p}, 0); err != nil {
		return 0, err
	}
	return len(p), nil
}

type winDevice struct {
	*iobased.Endpoint
	nt wgtun.Device
}

func (d *winDevice) Name() string {
	n, _ := d.nt.Name()
	return n
}

func (d *winDevice) Type() string { return "wintun" }

func (d *winDevice) Close() {
	_ = d.nt.Close()
	d.Endpoint.Close()
}
