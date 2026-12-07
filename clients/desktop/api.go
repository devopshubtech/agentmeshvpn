package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Built-in rendezvous for pairing codes (same gist as the phone apps).
const defaultRendezvous = "https://api.github.com/gists/9b876c950f541c735c8a817c96362ca9"

// APIError is a clear answer from the server.
type APIError struct {
	Status        int
	Code, Message string
}

func (e *APIError) Error() string { return e.Message }

// errPending: the owner has not approved this computer yet.
var errPending = errors.New("waiting for approval")

func clientLabel() string {
	switch runtime.GOOS {
	case "darwin":
		return "Mac (AgentMesh Connect)"
	case "windows":
		return "Windows PC (AgentMesh Connect)"
	default:
		return "Linux PC (AgentMesh Connect)"
	}
}

func userAgentString() string {
	return fmt.Sprintf("agentmesh-desktop/%s (%s)", Version, runtime.GOOS)
}

// ---- dialing: pinned to the server's IPv4 addresses (resolved before the
// tunnel is up), so API and relay connections never need DNS through the
// tunnel and always leave through the real network (bypass routes).

var pins = struct {
	sync.Mutex
	m map[string][]string
}{m: map[string][]string{}}

// pin resolves host's IPv4 addresses and remembers them for dial.
func pin(host string) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		if ip.To4() == nil {
			return nil, fmt.Errorf("%s is an IPv6 address; the server needs an IPv4 address", host)
		}
		return []net.IP{ip}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	if err != nil {
		return nil, fmt.Errorf("look up %s: %w", host, err)
	}
	var s []string
	for _, ip := range ips {
		s = append(s, ip.String())
	}
	pins.Lock()
	pins.m[host] = s
	pins.Unlock()
	return ips, nil
}

func dial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	pins.Lock()
	ips := pins.m[host]
	pins.Unlock()
	d := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	if len(ips) == 0 {
		return d.DialContext(ctx, network, addr)
	}
	var last error
	for _, ip := range ips {
		c, err := d.DialContext(ctx, "tcp4", net.JoinHostPort(ip, port))
		if err == nil {
			return c, nil
		}
		last = err
	}
	return nil, last
}

func httpClient(caPEM string, insecure bool) *http.Client {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if caPEM != "" {
		pool.AppendCertsFromPEM([]byte(caPEM))
	}
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			DialContext:         dial,
			Proxy:               http.ProxyFromEnvironment,
			TLSClientConfig:     &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12, InsecureSkipVerify: insecure}, //nolint:gosec // only to fetch the CA shown to the user for confirmation
			TLSHandshakeTimeout: 15 * time.Second,
		},
	}
}

// ---- certificate trust (first use)

// ensureTrust checks that server's certificate is trusted. A server with its
// own AgentMesh CA (domain pointed straight at port 13443) is trusted after
// the user confirms the CA fingerprint, like the phone app does; the CA is
// then saved with the profile.
func ensureTrust(server string, caPEM *string) error {
	resp, err := httpClient(*caPEM, false).Get(server + "/agentmesh-ca.pem")
	if err == nil {
		resp.Body.Close()
		return nil
	}
	var hostErr x509.HostnameError
	if errors.As(err, &hostErr) {
		return fmt.Errorf("the server's certificate does not include %s; on the server, re-run install.sh with --public-url %s", hostOf(server), server)
	}
	var unknown x509.UnknownAuthorityError
	var verr *tls.CertificateVerificationError
	if !errors.As(err, &unknown) && !errors.As(err, &verr) {
		return fmt.Errorf("cannot reach %s: %w", server, err)
	}
	// Private CA: fetch it (unverified) and let the user compare its fingerprint.
	resp, err = httpClient("", true).Get(server + "/agentmesh-ca.pem")
	if err != nil {
		return fmt.Errorf("cannot reach %s: %w", server, err)
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	blk, _ := pem.Decode(b)
	if resp.StatusCode != http.StatusOK || blk == nil {
		return fmt.Errorf("%s uses a certificate this computer does not trust, and offers no AgentMesh CA; use --ca-file", server)
	}
	cert, err := x509.ParseCertificate(blk.Bytes)
	if err != nil || !cert.IsCA {
		return fmt.Errorf("%s offers an invalid CA certificate; use --ca-file", server)
	}
	sum := sha256.Sum256(cert.Raw)
	fmt.Printf("\n%s uses a private certificate authority (AgentMesh CA).\n", hostOf(server))
	fmt.Printf("  SHA-256 fingerprint: %s\n", fingerprint(sum[:]))
	fmt.Println("  Compare it with the one shown on the server (amctl dev-certs / the dashboard).")
	fmt.Print("Trust this server? [y/N]: ")
	ans, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(ans)); a != "y" && a != "yes" {
		return errors.New("server not trusted")
	}
	ca := string(b)
	resp, err = httpClient(ca, false).Get(server + "/agentmesh-ca.pem")
	if err != nil {
		return fmt.Errorf("the server's certificate is not signed by that CA: %w", err)
	}
	resp.Body.Close()
	*caPEM = ca
	return nil
}

func fingerprint(b []byte) string {
	var sb strings.Builder
	for i, c := range b {
		if i > 0 {
			sb.WriteByte(':')
		}
		fmt.Fprintf(&sb, "%02X", c)
	}
	return sb.String()
}

func hostOf(server string) string {
	u, err := url.Parse(server)
	if err != nil {
		return server
	}
	return u.Hostname()
}

// ---- API calls

func post(c *http.Client, u string, body any, headers map[string]string) (int, map[string]any, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequest(http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgentString())
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	var o map[string]any
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&o)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		if e, ok := o["error"].(map[string]any); ok {
			msg, _ := e["message"].(string)
			code, _ := e["code"].(string)
			if msg != "" {
				return resp.StatusCode, o, &APIError{Status: resp.StatusCode, Code: code, Message: msg}
			}
		}
		return resp.StatusCode, o, fmt.Errorf("server unreachable (HTTP %d)", resp.StatusCode)
	}
	return resp.StatusCode, o, nil
}

// Grant is an opened exit-node session.
type Grant struct {
	RelayURL, Ticket, DeviceName string
}

func openSession(p *Profile, clientID string, reconnect bool) (*Grant, error) {
	host, _ := os.Hostname()
	status, o, err := post(httpClient(p.CAPEM, false), p.ServerURL+"/v1/connect/session",
		map[string]any{"client_label": clientLabel(), "client_id": clientID, "client_name": host, "reconnect": reconnect},
		map[string]string{"X-AgentMesh-Connect-Key": p.Key})
	if err != nil {
		return nil, err
	}
	if status == http.StatusAccepted || o["status"] == "pending" {
		return nil, errPending
	}
	ticket, _ := o["ticket"].(string)
	if ticket == "" {
		return nil, errors.New("the server sent an invalid answer")
	}
	name, _ := o["device_name"].(string)
	// The address that just answered works from this network.
	return &Grant{RelayURL: p.ServerURL + "/v1/relay", Ticket: ticket, DeviceName: name}, nil
}

// pair exchanges a 6-digit code for a connect link. The address of the
// server is not known yet: try the one published at the rendezvous, then
// the saved servers.
func pair(st *Store, code, ca string) (Link, error) {
	var servers []string
	add := func(s string) {
		if s == "" {
			return
		}
		for _, x := range servers {
			if x == s {
				return
			}
		}
		servers = append(servers, s)
	}
	add(resolveRendezvous(defaultRendezvous))
	for _, p := range st.Profiles {
		if p.Rendezvous != "" {
			add(resolveRendezvous(p.Rendezvous))
		}
		add(p.ServerURL)
	}
	if len(servers) == 0 {
		return Link{}, errors.New("could not find the AgentMesh server for this code; use the connect link instead")
	}
	var last error
	for _, s := range servers {
		caPEM := ca
		if p := profileFor(st, s); p != nil && caPEM == "" {
			caPEM = p.CAPEM
		}
		if err := ensureTrust(s, &caPEM); err != nil {
			last = err
			continue
		}
		_, o, err := post(httpClient(caPEM, false), s+"/v1/connect/pair", map[string]any{"code": code, "client_label": clientLabel()}, nil)
		if err != nil {
			if last == nil || errors.As(err, new(*APIError)) {
				last = err
			}
			continue
		}
		raw, _ := o["link"].(string)
		l, ok := parseLink(raw)
		if !ok {
			return Link{}, errors.New("the server sent an invalid link")
		}
		l.ServerURL = s
		if caPEM != "" {
			pendingCA[l.Key] = caPEM
		}
		return l, nil
	}
	return Link{}, last
}

// pendingCA carries a CA trusted while pairing over to the new profile.
var pendingCA = map[string]string{}

func profileFor(st *Store, server string) *Profile {
	for _, p := range st.Profiles {
		if p.ServerURL == server {
			return p
		}
	}
	return nil
}

// resolveRendezvous reads {"url": ...} directly or from a GitHub gist.
func resolveRendezvous(u string) string {
	c := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", userAgentString())
	resp, err := c.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var root map[string]any
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&root) != nil {
		return ""
	}
	doc := root
	if files, ok := root["files"].(map[string]any); ok {
		if f, ok := files["agentmesh-endpoint.json"].(map[string]any); ok {
			if content, ok := f["content"].(string); ok {
				var inner map[string]any
				if json.Unmarshal([]byte(content), &inner) == nil {
					doc = inner
				}
			}
		}
	}
	s, _ := doc["url"].(string)
	if !strings.HasPrefix(s, "https://") {
		return ""
	}
	return strings.TrimRight(s, "/")
}
