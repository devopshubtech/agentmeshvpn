// Command agentmesh-connect is the AgentMesh desktop client for macOS,
// Windows and Linux: it does what the phone app does, on a laptop. It takes
// the same connect link (QR code) or 6-digit pairing code, opens a session on
// the AgentMesh server and sends all of this computer's internet traffic
// through the chosen exit node, so websites see that node's IP address.
//
// It needs administrator rights (sudo / "Run as administrator") because it
// creates a network interface, routes and DNS settings; all of them are put
// back when it stops (Ctrl+C).
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"
)

// Version is set at build time (-X main.Version=...).
var Version = "dev"

const usage = `agentmesh-connect %s (%s/%s): use an AgentMesh exit node from this computer

Usage (as administrator: sudo on macOS/Linux, "Run as administrator" on Windows):
  agentmesh-connect "<connect link>"     connect with the link from the QR code (and save it)
  agentmesh-connect 123456               connect with a 6-digit pairing code (and save it)
  agentmesh-connect                      reconnect to the server used last time
  agentmesh-connect <name>               reconnect to a saved server
  agentmesh-connect list                 show saved servers
  agentmesh-connect remove <name>        forget a saved server
  agentmesh-connect version

Options:
  --ca-file FILE   trust this CA certificate (PEM) for the server, without asking
  --debug          verbose tunnel logging

Press Ctrl+C to disconnect; the network settings are restored.
`

func main() {
	fs := flag.NewFlagSet("agentmesh-connect", flag.ExitOnError)
	caFile := fs.String("ca-file", "", "CA certificate (PEM) to trust for the server")
	debug := fs.Bool("debug", false, "verbose tunnel logging")
	fs.Usage = func() { fmt.Fprintf(os.Stderr, usage, Version, runtime.GOOS, runtime.GOARCH) }
	args := reorder(os.Args[1:])
	_ = fs.Parse(args)
	if *debug {
		os.Setenv("AGENTMESH_TUNNEL_DEBUG", "1")
	}
	if err := run(fs.Args(), *caFile); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		if runtime.GOOS == "windows" && !isTerminalLaunch() {
			fmt.Fprint(os.Stderr, "\nPress Enter to close.")
			_, _ = fmt.Scanln()
		}
		os.Exit(1)
	}
}

// reorder moves flags in front of the positional arguments, so
// `agentmesh-connect <link> --ca-file x` works too.
func reorder(in []string) []string {
	var flags, rest []string
	for i := 0; i < len(in); i++ {
		a := in[i]
		switch {
		case a == "--ca-file" || a == "-ca-file":
			flags = append(flags, a)
			if i+1 < len(in) {
				flags = append(flags, in[i+1])
				i++
			}
		case strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--ca-file="):
			flags = append(flags, a)
		case strings.HasPrefix(a, "--ca-file="):
			flags = append(flags, a)
		default:
			rest = append(rest, a)
		}
	}
	return append(flags, rest...)
}

func run(args []string, caFile string) error {
	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "version", "--version":
		fmt.Printf("agentmesh-connect %s %s/%s\n", Version, runtime.GOOS, runtime.GOARCH)
		return nil
	case "help", "-h", "--help":
		fmt.Printf(usage, Version, runtime.GOOS, runtime.GOARCH)
		return nil
	}
	if err := requireAdmin(); err != nil {
		return err
	}
	st, err := loadStore()
	if err != nil {
		return err
	}
	switch cmd {
	case "list":
		if len(st.Profiles) == 0 {
			fmt.Println("No saved servers. Connect once with a link or a 6-digit code.")
			return nil
		}
		for _, p := range st.Profiles {
			mark := " "
			if p.Name == st.Last {
				mark = "*"
			}
			fmt.Printf("%s %-20s %-40s exit node: %s\n", mark, p.Name, p.ServerURL, orDash(p.DeviceName))
		}
		return nil
	case "remove":
		if len(args) < 2 {
			return errors.New("usage: agentmesh-connect remove <name>")
		}
		if !st.remove(args[1]) {
			return fmt.Errorf("no saved server named %q (see: agentmesh-connect list)", args[1])
		}
		return st.save()
	}

	var ca string
	if caFile != "" {
		b, err := os.ReadFile(caFile)
		if err != nil {
			return err
		}
		ca = string(b)
	}

	var p *Profile
	switch {
	case cmd == "":
		p = st.get(st.Last)
		if p == nil {
			fmt.Printf(usage, Version, runtime.GOOS, runtime.GOARCH)
			return errors.New("no saved server yet: pass the connect link or a 6-digit code")
		}
	case pairingCode(cmd) != "":
		link, err := pair(st, pairingCode(cmd), ca)
		if err != nil {
			return err
		}
		p = st.fromLink(link)
	default:
		if link, ok := parseLink(cmd); ok {
			p = st.fromLink(link)
		} else if p = st.get(cmd); p == nil {
			return fmt.Errorf("%q is not a connect link, a 6-digit code or a saved server name", cmd)
		}
	}
	if ca != "" {
		p.CAPEM = ca
	}
	return connect(st, p)
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
