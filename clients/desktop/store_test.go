package main

import (
	"net"
	"reflect"
	"testing"
)

func TestParseLink(t *testing.T) {
	cases := []struct {
		in   string
		want Link
		ok   bool
	}{
		{"https://vpn.example.com/join.html#k=am_ck_x&r=https%3A%2F%2Fapi.github.com%2Fgists%2Fabc", Link{"https://vpn.example.com", "am_ck_x", "https://api.github.com/gists/abc"}, true},
		{"  https://10.0.0.5:13443/join.html#k=abc  ", Link{"https://10.0.0.5:13443", "abc", ""}, true},
		{"agentmesh://join?u=https%3A%2F%2Fvpn.example.com%2F&k=abc&r=x", Link{"https://vpn.example.com", "abc", "x"}, true},
		{"agentmesh://join?u=http%3A%2F%2Fvpn.example.com&k=abc", Link{}, false},
		{"https://vpn.example.com/join.html", Link{}, false},
		{"hydnode1", Link{}, false},
	}
	for _, c := range cases {
		got, ok := parseLink(c.in)
		if ok != c.ok || got != c.want {
			t.Errorf("parseLink(%q) = %+v, %v; want %+v, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestPairingCode(t *testing.T) {
	for in, want := range map[string]string{"123456": "123456", "123 456": "123456", "123-456": "123456", "12345": "", "12345a": "", "hydnode1": ""} {
		if got := pairingCode(in); got != want {
			t.Errorf("pairingCode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestReorder(t *testing.T) {
	got := reorder([]string{"https://x/join.html#k=1", "--ca-file", "ca.pem", "--debug"})
	want := []string{"--ca-file", "ca.pem", "--debug", "https://x/join.html#k=1"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("reorder = %v, want %v", got, want)
	}
}

func TestFromLinkNames(t *testing.T) {
	st := &Store{}
	a := st.fromLink(Link{ServerURL: "https://vpn.example.com", Key: "k1"})
	st.Profiles = append(st.Profiles, a)
	b := st.fromLink(Link{ServerURL: "https://vpn.example.com", Key: "k2"})
	if a.Name != "vpn.example.com" || b.Name != "vpn.example.com-2" {
		t.Errorf("names %q, %q", a.Name, b.Name)
	}
	if again := st.fromLink(Link{ServerURL: "https://new.example.com", Key: "k1"}); again != a || a.ServerURL != "https://new.example.com" {
		t.Errorf("same key should update the saved profile")
	}
}

func TestBypassListSkipsLocal(t *testing.T) {
	got := bypassList([]net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("203.0.113.7"), net.ParseIP("2001:db8::1")}, "none")
	if !reflect.DeepEqual(got, []string{"203.0.113.7"}) {
		t.Errorf("bypassList = %v", got)
	}
}
