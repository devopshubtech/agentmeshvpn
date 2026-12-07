package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const tunName = "agentmesh0"

func tunHint() string {
	return " (is the tun module available? try: sudo modprobe tun)"
}

func requireAdmin() error {
	if os.Geteuid() != 0 {
		return errors.New("run it with sudo (it changes network settings): sudo agentmesh-connect ...")
	}
	return nil
}

func isTerminalLaunch() bool { return true }

type netConfig struct {
	ifname   string
	bypass   []string
	gw, gwIf string
	resolved bool // DNS set through systemd-resolved (undone with the interface)
}

func resolvBackupPath() string { return filepath.Join(stateDir(), "resolv.conf.backup") }

// defaultGateway reads the main table's IPv4 default route.
func defaultGateway() (gw, ifc string, err error) {
	out, err := sh("ip", "-4", "route", "show", "default")
	if err != nil {
		return "", "", err
	}
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		for i := 0; i+1 < len(f); i++ {
			switch f[i] {
			case "via":
				gw = f[i+1]
			case "dev":
				ifc = f[i+1]
			}
		}
		if ifc != "" && ifc != tunName {
			return gw, ifc, nil
		}
		gw, ifc = "", ""
	}
	return "", "", errors.New("no default route (is this computer online?)")
}

func addBypass(ip, gw, ifc string) error {
	args := []string{"route", "replace", ip + "/32"}
	if gw != "" {
		args = append(args, "via", gw)
	}
	_, err := sh("ip", append(args, "dev", ifc)...)
	return err
}

func setupNetwork(ifname string, server []net.IP) (*netConfig, error) {
	c := &netConfig{ifname: ifname, bypass: bypassList(server, ifname)}
	if _, err := sh("ip", "addr", "replace", tunIPv4+"/24", "dev", ifname); err != nil {
		return c, err
	}
	if _, err := sh("ip", "link", "set", "dev", ifname, "mtu", fmt.Sprint(mtu), "up"); err != nil {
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
		if _, err := sh("ip", "route", "replace", r, "dev", ifname); err != nil {
			return c, err
		}
	}
	// IPv6 is refused at once (exit nodes carry IPv4), so apps use IPv4
	// right away and IPv6 cannot leak around the tunnel.
	for _, r := range splitV6 {
		if _, err := sh("ip", "-6", "route", "replace", "unreachable", r); err != nil {
			debugf("ipv6 route: %v", err)
		}
	}
	return c, c.setDNS()
}

func (c *netConfig) refresh() {
	gw, ifc, err := defaultGateway()
	if err != nil || (gw == c.gw && ifc == c.gwIf) {
		return
	}
	debugf("gateway changed: %s/%s -> %s/%s", c.gw, c.gwIf, gw, ifc)
	for _, ip := range c.bypass {
		_, _ = sh("ip", "route", "del", ip+"/32")
	}
	c.gw, c.gwIf = gw, ifc
	for _, ip := range c.bypass {
		_ = addBypass(ip, gw, ifc)
	}
}

func (c *netConfig) restore() {
	for _, ip := range c.bypass {
		_, _ = sh("ip", "route", "del", ip+"/32")
	}
	for _, r := range splitV6 {
		_, _ = sh("ip", "-6", "route", "del", "unreachable", r)
	}
	if !c.resolved {
		restoreResolvConf()
	}
}

// setDNS sends all DNS to 1.1.1.1 through the tunnel: with systemd-resolved
// on the tunnel interface (undone when it goes away), else by replacing
// /etc/resolv.conf (backed up first; restored on stop or the next start).
func (c *netConfig) setDNS() error {
	if _, err := exec.LookPath("resolvectl"); err == nil {
		if _, err := sh("resolvectl", append([]string{"dns", c.ifname}, dnsV4...)...); err == nil {
			_, _ = sh("resolvectl", "domain", c.ifname, "~.")
			_, _ = sh("resolvectl", "default-route", c.ifname, "yes")
			c.resolved = true
			return nil
		}
	}
	old, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		return err
	}
	if _, err := os.Stat(resolvBackupPath()); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(resolvBackupPath(), old, 0o600); err != nil {
			return err
		}
	}
	var b strings.Builder
	b.WriteString("# Set by agentmesh-connect while connected; restored when it stops.\n")
	for _, s := range dnsV4 {
		b.WriteString("nameserver " + s + "\n")
	}
	return os.WriteFile("/etc/resolv.conf", []byte(b.String()), 0o644)
}

func restoreResolvConf() {
	b, err := os.ReadFile(resolvBackupPath())
	if err != nil {
		return
	}
	if err := os.WriteFile("/etc/resolv.conf", b, 0o644); err == nil {
		_ = os.Remove(resolvBackupPath())
	}
}

func recoverStale() {
	if _, err := os.Stat(resolvBackupPath()); err == nil {
		fmt.Println("Restoring /etc/resolv.conf left by an earlier run ...")
		restoreResolvConf()
	}
}
