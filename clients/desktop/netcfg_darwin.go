package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
)

// "utun" lets macOS pick the next free utunN.
const tunName = "utun"

func tunHint() string { return "" }

func requireAdmin() error {
	if os.Geteuid() != 0 {
		return errors.New("run it with sudo (it changes network settings): sudo agentmesh-connect ...")
	}
	return nil
}

func isTerminalLaunch() bool { return true }

type netConfig struct {
	ifname string
	bypass []string // server IPs routed around the tunnel
	gw     string   // gateway the bypass routes use
	gwIf   string
}

func dnsBackupPath() string { return filepath.Join(stateDir(), "dns-backup.json") }

// defaultGateway reads the real default route from the routing table (not
// via a lookup, which our 0/1 + 128/1 routes would answer).
func defaultGateway() (gw, ifc string, err error) {
	out, err := sh("netstat", "-rn", "-f", "inet")
	if err != nil {
		return "", "", err
	}
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		if len(f) < 4 || f[0] != "default" || strings.HasPrefix(f[3], "utun") {
			continue
		}
		return f[1], f[3], nil // gateway may be "link#N" for an interface route
	}
	return "", "", errors.New("no default route (is this computer online?)")
}

func addBypass(ip, gw, ifc string) error {
	_, _ = sh("route", "-q", "-n", "delete", "-inet", "-host", ip)
	if net.ParseIP(gw) != nil {
		_, err := sh("route", "-q", "-n", "add", "-inet", "-host", ip, gw)
		return err
	}
	_, err := sh("route", "-q", "-n", "add", "-inet", "-host", ip, "-interface", ifc)
	return err
}

func setupNetwork(ifname string, server []net.IP) (*netConfig, error) {
	c := &netConfig{ifname: ifname, bypass: bypassList(server, ifname)}
	if _, err := sh("ifconfig", ifname, "inet", tunIPv4, tunPeer, "netmask", "255.255.255.255", "mtu", fmt.Sprint(mtu), "up"); err != nil {
		return c, err
	}
	var err error
	if c.gw, c.gwIf, err = defaultGateway(); err != nil {
		return c, err
	}
	for _, ip := range c.bypass {
		if err := addBypass(ip, c.gw, c.gwIf); err != nil {
			return c, err
		}
	}
	for _, r := range splitV4 {
		if _, err := sh("route", "-q", "-n", "add", "-inet", r, "-interface", ifname); err != nil {
			return c, err
		}
	}
	// IPv6 is refused at once (exit nodes carry IPv4), so apps use IPv4
	// right away and IPv6 cannot leak around the tunnel.
	for _, r := range splitV6 {
		if _, err := sh("route", "-q", "-n", "add", "-inet6", r, "::1", "-reject"); err != nil {
			debugf("ipv6 route: %v", err)
		}
	}
	return c, setDNS()
}

// refresh moves the bypass routes to a new gateway (another Wi-Fi network).
func (c *netConfig) refresh() {
	gw, ifc, err := defaultGateway()
	if err != nil || (gw == c.gw && ifc == c.gwIf) {
		return
	}
	debugf("gateway changed: %s/%s -> %s/%s", c.gw, c.gwIf, gw, ifc)
	c.gw, c.gwIf = gw, ifc
	for _, ip := range c.bypass {
		_ = addBypass(ip, gw, ifc)
	}
	_ = setDNS() // a new network may have pushed its own DNS
}

func (c *netConfig) restore() {
	for _, ip := range c.bypass {
		_, _ = sh("route", "-q", "-n", "delete", "-inet", "-host", ip)
	}
	for _, r := range splitV4 {
		_, _ = sh("route", "-q", "-n", "delete", "-inet", r, "-interface", c.ifname)
	}
	for _, r := range splitV6 {
		_, _ = sh("route", "-q", "-n", "delete", "-inet6", r, "::1")
	}
	restoreDNS()
}

// ---- DNS: every network service uses 1.1.1.1 (routed through the tunnel)
// while connected; the previous settings are saved to disk first, so even a
// crash is undone on the next start (recoverStale).

func networkServices() []string {
	out, err := sh("networksetup", "-listallnetworkservices")
	if err != nil {
		return nil
	}
	var s []string
	for i, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if i == 0 || l == "" || strings.HasPrefix(l, "*") { // header line; * = disabled
			continue
		}
		s = append(s, l)
	}
	return s
}

func setDNS() error {
	backup := map[string][]string{}
	if b, err := os.ReadFile(dnsBackupPath()); err == nil {
		_ = json.Unmarshal(b, &backup) // keep the original settings, not ours
	}
	for _, svc := range networkServices() {
		if _, ok := backup[svc]; !ok {
			out, err := sh("networksetup", "-getdnsservers", svc)
			if err != nil {
				continue
			}
			var cur []string
			for _, l := range strings.Split(out, "\n") {
				if net.ParseIP(strings.TrimSpace(l)) != nil {
					cur = append(cur, strings.TrimSpace(l))
				}
			}
			backup[svc] = cur
		}
	}
	b, _ := json.Marshal(backup)
	if err := os.WriteFile(dnsBackupPath(), b, 0o600); err != nil {
		return err
	}
	for svc := range backup {
		if _, err := sh("networksetup", append([]string{"-setdnsservers", svc}, dnsV4...)...); err != nil {
			debugf("dns %s: %v", svc, err)
		}
	}
	return nil
}

func restoreDNS() {
	b, err := os.ReadFile(dnsBackupPath())
	if err != nil {
		return
	}
	backup := map[string][]string{}
	_ = json.Unmarshal(b, &backup)
	for svc, servers := range backup {
		if len(servers) == 0 {
			servers = []string{"empty"} // back to the DNS the network provides
		}
		_, _ = sh("networksetup", append([]string{"-setdnsservers", svc}, servers...)...)
	}
	_ = os.Remove(dnsBackupPath())
}

func recoverStale() {
	if _, err := os.Stat(dnsBackupPath()); err == nil {
		fmt.Println("Restoring DNS settings left by an earlier run ...")
		restoreDNS()
	}
}
