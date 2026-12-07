package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
)

// Addresses of this end of the tunnel; the engine terminates every flow
// itself, so they only need to be private and unused.
const (
	tunIPv4 = "10.111.0.2"
	tunPeer = "10.111.0.1"
	tunIPv6 = "fd00:a6e5:6d65::2" // Windows only: IPv6 goes into the adapter and is dropped there
)

// Two halves of the address space: more specific than the default route, so
// they win without deleting it, and less specific than the local network,
// which therefore stays direct (printers, NAS, a LAN AgentMesh server).
var (
	splitV4 = []string{"0.0.0.0/1", "128.0.0.0/1"}
	// IPv6 is refused (reject routes; dropped in the adapter on Windows), so
	// it cannot leak around the tunnel and apps fall back to IPv4.
	splitV6 = []string{"::/1", "8000::/1"}
	dnsV4   = []string{"1.1.1.1", "1.0.0.1"}
)

// sh runs a system command and returns its output; the error includes it.
func sh(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	s := strings.TrimSpace(string(out))
	if err != nil {
		if s != "" {
			return s, fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), s)
		}
		return s, fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return s, nil
}

func debugf(format string, a ...any) {
	if os.Getenv("AGENTMESH_TUNNEL_DEBUG") != "" {
		fmt.Fprintf(os.Stderr, "debug: "+format+"\n", a...)
	}
}

// bypassList returns the server addresses that need a bypass route.
func bypassList(ips []net.IP, tunIf string) []string {
	var out []string
	for _, ip := range ips {
		if ip.To4() == nil || onLink(ip, tunIf) {
			continue
		}
		out = append(out, ip.String())
	}
	return out
}
