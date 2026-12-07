package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/xjasonlyu/tun2socks/v2/core/device"

	"github.com/enfec/agentmesh/mobile/tunnel"
)

const (
	mtu = 1500
	// Give up when the exit node stays unreachable this long.
	giveUpAfter = 10 * time.Minute
	// Approval by the owner may take a while.
	approvalWait = 15 * time.Minute
)

var retryDelays = []time.Duration{time.Second, 2 * time.Second, 5 * time.Second, 10 * time.Second, 15 * time.Second, 30 * time.Second}

func connect(st *Store, p *Profile) error {
	if c := pendingCA[p.Key]; c != "" && p.CAPEM == "" {
		p.CAPEM = c
	}
	recoverStale() // settings left behind by a run that did not stop cleanly

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	stop := make(chan struct{}) // closed on Ctrl+C; every wait below watches it
	go func() { <-sig; close(stop) }()

	// 1. Find and trust the server (before any route changes).
	fmt.Printf("Connecting to %s ...\n", p.ServerURL)
	if err := ensureTrust(p.ServerURL, &p.CAPEM); err != nil {
		fresh := ""
		if p.Rendezvous != "" {
			fresh = resolveRendezvous(p.Rendezvous)
		}
		if fresh == "" || fresh == p.ServerURL {
			return err
		}
		fmt.Printf("The server moved to %s\n", fresh)
		p.ServerURL = fresh
		if err := ensureTrust(p.ServerURL, &p.CAPEM); err != nil {
			return err
		}
	}
	serverIPs, err := pin(hostOf(p.ServerURL))
	if err != nil {
		return err
	}

	// 2. Session (waits while the owner approves this computer).
	g, err := openWithApproval(st, p, false, stop)
	if err != nil {
		return err
	}
	p.DeviceName = g.DeviceName
	p.LastConnected = time.Now()
	if err := st.upsert(p); err != nil {
		return err
	}

	// 3. Network interface, routes and DNS, then the engine.
	tunnel.SetDialer(dial)
	tunnel.SetUserAgent(userAgentString())
	dev, err := openDevice()
	if err != nil {
		return fmt.Errorf("create the network interface: %w%s", err, tunHint())
	}
	ifname := dev.Name()
	nc, err := setupNetwork(ifname, serverIPs)
	if err != nil {
		dev.Close()
		if nc != nil {
			nc.restore()
		}
		return fmt.Errorf("configure the network: %w", err)
	}
	eng := tunnel.NewEngine()
	if err := startEngine(eng, dev, g, p.CAPEM); err != nil {
		nc.restore()
		return err
	}
	defer func() {
		eng.Stop()
		nc.restore()
		fmt.Println("Disconnected; network settings restored.")
	}()

	fmt.Printf("\nConnected to exit node %q through %s (interface %s).\n", g.DeviceName, hostOf(p.ServerURL), ifname)
	go func() {
		if ip, err := eng.PublicIP(); err == nil {
			fmt.Printf("Your public IP is now %s. Press Ctrl+C to disconnect.\n", ip)
		} else {
			fmt.Println("Connected. Press Ctrl+C to disconnect.")
		}
	}()

	// 4. Keep it up: swap in a new relay link when it drops.
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	lastRefresh, lastReport := time.Now(), time.Now()
	for {
		select {
		case <-stop:
			fmt.Println("\nDisconnecting ...")
			return nil
		case <-tick.C:
		}
		if !eng.IsRunning() {
			return errors.New("the tunnel closed: " + eng.LastError())
		}
		if time.Since(lastRefresh) > 5*time.Second {
			nc.refresh() // follows a new Wi-Fi / gateway
			lastRefresh = time.Now()
		}
		if !eng.RelayUp() {
			if err := recoverRelay(st, p, eng, stop, nc); err != nil {
				return err
			}
			continue
		}
		if time.Since(lastReport) > time.Minute {
			fmt.Printf("[%s] up %s, down %s, %d connections\n", time.Now().Format("15:04:05"),
				size(eng.BytesUp()), size(eng.BytesDown()), eng.Flows())
			lastReport = time.Now()
		}
	}
}

func startEngine(eng *tunnel.Engine, dev device.Device, g *Grant, ca string) error {
	if err := eng.StartDevice(dev, g.RelayURL, g.Ticket, ca); err != nil {
		if eng.IsRunning() {
			eng.Stop()
		} else {
			dev.Close()
		}
		return fmt.Errorf("start the tunnel: %w", err)
	}
	return nil
}

// openWithApproval opens a session, waiting while the owner has not approved
// this computer yet.
func openWithApproval(st *Store, p *Profile, reconnect bool, stop <-chan struct{}) (*Grant, error) {
	deadline := time.Now().Add(approvalWait)
	told := false
	for {
		g, err := openSession(p, st.ClientID, reconnect)
		if !errors.Is(err, errPending) {
			return g, err
		}
		if !told {
			fmt.Println("Waiting for the owner to approve this computer in the AgentMesh dashboard ...")
			told = true
		}
		if time.Now().After(deadline) {
			return nil, errors.New("the owner did not approve this computer in time; try again later")
		}
		select {
		case <-stop:
			return nil, errors.New("cancelled")
		case <-time.After(3 * time.Second):
		}
	}
}

func recoverRelay(st *Store, p *Profile, eng *tunnel.Engine, stop <-chan struct{}, nc *netConfig) error {
	why := eng.LastError()
	fmt.Printf("Connection to the exit node dropped (%s); reconnecting ...\n", why)
	deadline := time.Now().Add(giveUpAfter)
	for attempt := 0; ; attempt++ {
		nc.refresh()
		g, err := openWithApproval(st, p, true, stop)
		if err == nil {
			if err = eng.Reconnect(g.RelayURL, g.Ticket, p.CAPEM); err == nil {
				if g.DeviceName != p.DeviceName {
					fmt.Printf("Now using exit node %q.\n", g.DeviceName)
					p.DeviceName = g.DeviceName
					_ = st.save()
				}
				fmt.Println("Reconnected.")
				return nil
			}
		}
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Status >= 400 && apiErr.Status < 500 {
			return err // the server said no for good (link revoked or expired)
		}
		if isClosed(stop) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("lost the connection to the exit node: %v", err)
		}
		d := retryDelays[min(attempt, len(retryDelays)-1)]
		select {
		case <-stop:
			return nil
		case <-time.After(d):
		}
	}
}

func size(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	default:
		return fmt.Sprintf("%d KB", n>>10)
	}
}

// onLink reports whether ip is on a directly connected network (or this
// computer): it needs no bypass route, the connected route already wins.
func onLink(ip net.IP, skipIf string) bool {
	if ip.IsLoopback() {
		return true
	}
	ifs, _ := net.Interfaces()
	for _, ifc := range ifs {
		if ifc.Name == skipIf || ifc.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.Contains(ip) {
				return true
			}
		}
	}
	return false
}

func isClosed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}
