package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"
)

// Profile is a saved server: its address and the connect key from a link.
type Profile struct {
	Name          string    `json:"name"`
	ServerURL     string    `json:"server_url"`
	Key           string    `json:"key"`
	Rendezvous    string    `json:"rendezvous_url,omitempty"`
	DeviceName    string    `json:"device_name,omitempty"`
	CAPEM         string    `json:"ca_pem,omitempty"` // trusted private CA of this server
	LastConnected time.Time `json:"last_connected,omitempty"`
}

// Store is the client's saved state (root/Administrators only: it holds keys).
type Store struct {
	ClientID string     `json:"client_id"`
	Last     string     `json:"last,omitempty"`
	Profiles []*Profile `json:"profiles"`
	path     string
}

func stateDir() string {
	switch runtime.GOOS {
	case "darwin":
		return "/Library/Application Support/AgentMesh Connect"
	case "windows":
		pd := os.Getenv("ProgramData")
		if pd == "" {
			pd = `C:\ProgramData`
		}
		return filepath.Join(pd, "AgentMesh Connect")
	default:
		return "/etc/agentmesh-connect"
	}
}

func loadStore() (*Store, error) {
	dir := stateDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	st := &Store{path: filepath.Join(dir, "state.json")}
	b, err := os.ReadFile(st.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(b, st); err != nil {
			return nil, err
		}
	}
	if st.ClientID == "" {
		var r [16]byte
		_, _ = rand.Read(r[:])
		st.ClientID = hex.EncodeToString(r[:])
		if err := st.save(); err != nil {
			return nil, err
		}
	}
	return st, nil
}

func (s *Store) save() error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *Store) get(name string) *Profile {
	for _, p := range s.Profiles {
		if strings.EqualFold(p.Name, name) {
			return p
		}
	}
	return nil
}

func (s *Store) remove(name string) bool {
	for i, p := range s.Profiles {
		if strings.EqualFold(p.Name, name) {
			s.Profiles = append(s.Profiles[:i], s.Profiles[i+1:]...)
			if strings.EqualFold(s.Last, name) {
				s.Last = ""
			}
			return true
		}
	}
	return false
}

// fromLink returns the saved profile with this key, or a new unsaved one.
func (s *Store) fromLink(l Link) *Profile {
	for _, p := range s.Profiles {
		if p.Key == l.Key {
			p.ServerURL = l.ServerURL
			if l.Rendezvous != "" {
				p.Rendezvous = l.Rendezvous
			}
			return p
		}
	}
	u, _ := url.Parse(l.ServerURL)
	base := "server"
	if u != nil && u.Hostname() != "" {
		base = u.Hostname()
	}
	name := base
	for i := 2; s.get(name) != nil; i++ {
		name = base + "-" + itoa(i)
	}
	return &Profile{Name: name, ServerURL: l.ServerURL, Key: l.Key, Rendezvous: l.Rendezvous}
}

// upsert saves p (adding it when new) and makes it the default.
func (s *Store) upsert(p *Profile) error {
	if s.get(p.Name) == nil {
		s.Profiles = append(s.Profiles, p)
	}
	s.Last = p.Name
	return s.save()
}

func itoa(i int) string {
	b := []byte{}
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}

// Link is what a connect link carries.
type Link struct {
	ServerURL, Key, Rendezvous string
}

// parseLink accepts every form a connect link can arrive in:
//
//	https://<server>/join.html#k=<key>&r=<rendezvous>   (QR code / shared link)
//	agentmesh://join?u=<server>&k=<key>&r=<rendezvous>   (deep link)
func parseLink(raw string) (Link, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return Link{}, false
	}
	switch strings.ToLower(u.Scheme) {
	case "agentmesh":
		q := u.Query()
		srv := strings.TrimRight(q.Get("u"), "/")
		if !strings.HasPrefix(srv, "https://") || q.Get("k") == "" {
			return Link{}, false
		}
		return Link{ServerURL: srv, Key: q.Get("k"), Rendezvous: q.Get("r")}, true
	case "https":
		q, err := url.ParseQuery(u.Fragment)
		if err != nil || u.Host == "" || q.Get("k") == "" {
			return Link{}, false
		}
		return Link{ServerURL: "https://" + u.Host, Key: q.Get("k"), Rendezvous: q.Get("r")}, true
	}
	return Link{}, false
}

// pairingCode returns the 6 digits of a typed pairing code ("123 456" is fine).
func pairingCode(raw string) string {
	var d []rune
	for _, r := range raw {
		switch {
		case unicode.IsDigit(r):
			d = append(d, r)
		case r == ' ' || r == '-':
		default:
			return ""
		}
	}
	if len(d) != 6 {
		return ""
	}
	return string(d)
}
