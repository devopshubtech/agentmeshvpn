package main

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Name of the Wintun adapter (needs wintun.dll next to the program).
const tunName = "AgentMesh"

func tunHint() string {
	return " (wintun.dll must be in the same folder as agentmesh-connect.exe)"
}

func requireAdmin() error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New(`run it as administrator: right-click PowerShell or Command Prompt, choose "Run as administrator", then run agentmesh-connect again`)
	}
	return nil
}

// isTerminalLaunch is false when the program was double-clicked (its console
// is its own), so errors stay on screen until Enter is pressed.
func isTerminalLaunch() bool {
	var procs [2]uint32
	n, _, _ := procGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&procs[0])), uintptr(len(procs)))
	return n != 1 // 1 = only this program uses the console (double-clicked)
}

var procGetConsoleProcessList = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleProcessList")

type netConfig struct {
	ifname   string
	bypass   []string
	gw, gwIf string // next hop and interface index of the real default route
}

// defaultGateway returns the IPv4 default route with the lowest total metric,
// ignoring our adapter.
func defaultGateway() (gw, ifIndex string, err error) {
	out, err := sh("powershell", "-NoProfile", "-NonInteractive", "-Command",
		`Get-NetRoute -AddressFamily IPv4 -DestinationPrefix '0.0.0.0/0' -ErrorAction SilentlyContinue | `+
			`Where-Object { $_.InterfaceAlias -ne '`+tunName+`' } | `+
			`Sort-Object { $_.RouteMetric + (Get-NetIPInterface -InterfaceIndex $_.ifIndex -AddressFamily IPv4).InterfaceMetric } | `+
			`Select-Object -First 1 | ForEach-Object { "$($_.NextHop) $($_.ifIndex)" }`)
	if err != nil {
		return "", "", err
	}
	f := strings.Fields(out)
	if len(f) != 2 {
		return "", "", errors.New("no default route (is this computer online?)")
	}
	return f[0], f[1], nil
}

func netsh(args ...string) error {
	_, err := sh("netsh", args...)
	return err
}

func addBypass(ip, gw, ifIndex string) error {
	_ = netsh("interface", "ipv4", "delete", "route", "prefix="+ip+"/32", "interface="+ifIndex, "store=active")
	return netsh("interface", "ipv4", "add", "route", "prefix="+ip+"/32", "interface="+ifIndex, "nexthop="+gw, "metric=1", "store=active")
}

func setupNetwork(ifname string, server []net.IP) (*netConfig, error) {
	c := &netConfig{ifname: ifname, bypass: bypassList(server, ifname)}
	// The adapter can take a moment to appear to netsh after it is created.
	var err error
	for i := 0; i < 10; i++ {
		if err = netsh("interface", "ipv4", "set", "address", "name="+ifname, "source=static", "address="+tunIPv4, "mask=255.255.255.0"); err == nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if err != nil {
		return c, err
	}
	_ = netsh("interface", "ipv4", "set", "subinterface", ifname, fmt.Sprintf("mtu=%d", mtu), "store=active")
	// Lowest metric: Windows then prefers this adapter for DNS too.
	_ = netsh("interface", "ipv4", "set", "interface", "interface="+ifname, "metric=1")
	if err := netsh("interface", "ipv6", "add", "address", "interface="+ifname, "address="+tunIPv6+"/64", "store=active"); err != nil {
		debugf("ipv6 address: %v", err)
	}
	if c.gw, c.gwIf, err = defaultGateway(); err != nil {
		return c, err
	}
	for _, ip := range c.bypass {
		if err := addBypass(ip, c.gw, c.gwIf); err != nil {
			return c, err
		}
	}
	for _, r := range splitV4 {
		if err := netsh("interface", "ipv4", "add", "route", "prefix="+r, "interface="+ifname, "nexthop=0.0.0.0", "metric=1", "store=active"); err != nil {
			return c, err
		}
	}
	for _, r := range splitV6 {
		if err := netsh("interface", "ipv6", "add", "route", "prefix="+r, "interface="+ifname, "metric=1", "store=active"); err != nil {
			debugf("ipv6 route: %v", err)
		}
	}
	// DNS on the adapter: removed with it when the program stops.
	if err := netsh("interface", "ipv4", "set", "dnsservers", "name="+ifname, "source=static", "address="+dnsV4[0], "register=none", "validate=no"); err != nil {
		return c, err
	}
	_ = netsh("interface", "ipv4", "add", "dnsservers", "name="+ifname, "address="+dnsV4[1], "index=2", "validate=no")
	return c, nil
}

func (c *netConfig) refresh() {
	gw, idx, err := defaultGateway()
	if err != nil || (gw == c.gw && idx == c.gwIf) {
		return
	}
	debugf("gateway changed: %s/%s -> %s/%s", c.gw, c.gwIf, gw, idx)
	for _, ip := range c.bypass {
		_ = netsh("interface", "ipv4", "delete", "route", "prefix="+ip+"/32", "interface="+c.gwIf, "store=active")
	}
	c.gw, c.gwIf = gw, idx
	for _, ip := range c.bypass {
		_ = addBypass(ip, gw, idx)
	}
}

func (c *netConfig) restore() {
	for _, ip := range c.bypass {
		_ = netsh("interface", "ipv4", "delete", "route", "prefix="+ip+"/32", "interface="+c.gwIf, "store=active")
	}
	// The adapter's own address, routes and DNS go away with the adapter.
}

// recoverStale has nothing to do on Windows: every setting lives on the
// adapter, which goes away with the program.
func recoverStale() {}
