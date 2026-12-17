package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestExtractClientIP(t *testing.T) {
	type tc struct {
		name    string
		trusted []string
		header  string // client_ip_header
		remote  string
		xff     []string // one entry per header line
		extra   map[string]string
		want    string
	}
	cases := []tc{
		{name: "untrusted peer ignores all headers", remote: "203.0.113.7:5555",
			xff: []string{"198.51.100.1"}, extra: map[string]string{"X-Real-IP": "198.51.100.2", "CF-Connecting-IP": "198.51.100.3"},
			want: "203.0.113.7"},
		{name: "trusted proxy without XFF uses peer", trusted: []string{"127.0.0.1"}, remote: "127.0.0.1:4000",
			want: "127.0.0.1"},
		{name: "nginx appends real client to spoofed XFF", trusted: []string{"127.0.0.1"}, remote: "127.0.0.1:4000",
			xff: []string{"10.9.9.9, 203.0.113.50"}, want: "203.0.113.50"},
		{name: "spoofed X-Real-IP ignored by default", trusted: []string{"127.0.0.1"}, remote: "127.0.0.1:4000",
			xff: []string{"203.0.113.50"}, extra: map[string]string{"X-Real-IP": "10.1.2.3", "CF-Connecting-IP": "10.1.2.4"},
			want: "203.0.113.50"},
		{name: "chain of trusted proxies is skipped", trusted: []string{"127.0.0.1", "10.0.0.0/8"}, remote: "127.0.0.1:4000",
			xff: []string{"6.6.6.6, 203.0.113.50, 10.0.0.2, 10.0.0.1"}, want: "203.0.113.50"},
		{name: "multiple XFF header lines are joined", trusted: []string{"127.0.0.1"}, remote: "127.0.0.1:4000",
			xff: []string{"6.6.6.6", "203.0.113.50"}, want: "203.0.113.50"},
		{name: "all hops trusted returns leftmost", trusted: []string{"10.0.0.0/8", "127.0.0.1"}, remote: "127.0.0.1:4000",
			xff: []string{"10.0.0.3, 10.0.0.2"}, want: "10.0.0.3"},
		{name: "malformed hop stops the walk", trusted: []string{"127.0.0.1", "10.0.0.0/8"}, remote: "127.0.0.1:4000",
			xff: []string{"6.6.6.6, garbage, 10.0.0.1"}, want: "10.0.0.1"},
		{name: "hop with port and IPv6 brackets", trusted: []string{"::1"}, remote: "[::1]:4000",
			xff: []string{"[2001:db8::5]:1234"}, want: "2001:db8::5"},
		{name: "ipv4-mapped peer matches ipv4 trust entry", trusted: []string{"127.0.0.1"}, remote: "[::ffff:127.0.0.1]:4000",
			xff: []string{"203.0.113.50"}, want: "203.0.113.50"},
		{name: "configured header used from trusted proxy", trusted: []string{"127.0.0.1"}, header: "cf-connecting-ip", remote: "127.0.0.1:4000",
			xff: []string{"203.0.113.50"}, extra: map[string]string{"CF-Connecting-IP": "198.51.100.77"}, want: "198.51.100.77"},
		{name: "configured header invalid falls back to XFF walk", trusted: []string{"127.0.0.1"}, header: "X-Real-IP", remote: "127.0.0.1:4000",
			xff: []string{"203.0.113.50"}, extra: map[string]string{"X-Real-IP": "not-an-ip"}, want: "203.0.113.50"},
		{name: "configured header ignored from untrusted peer", header: "X-Real-IP", remote: "203.0.113.7:5555",
			extra: map[string]string{"X-Real-IP": "198.51.100.77"}, want: "203.0.113.7"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := &Server{}
			s.SetTrustedProxies(c.trusted)
			s.SetClientIPHeader(c.header)
			r := httptest.NewRequest(http.MethodGet, "http://probe.example.com/", nil)
			r.RemoteAddr = c.remote
			for _, v := range c.xff {
				r.Header.Add("X-Forwarded-For", v)
			}
			for k, v := range c.extra {
				r.Header.Set(k, v)
			}
			if got := s.extractClientIP(r); got != c.want {
				t.Fatalf("extractClientIP = %q, want %q", got, c.want)
			}
		})
	}
}

func TestForwardedHeadersRequireTrustedProxy(t *testing.T) {
	s := &Server{}
	s.SetTrustedProxies([]string{"127.0.0.1"})

	mk := func(remote string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "http://internal:28080/mcp", nil)
		r.RemoteAddr = remote
		r.Header.Set("X-Forwarded-Proto", "https, http")
		r.Header.Set("X-Forwarded-Host", "probe.example.com")
		return r
	}

	if got := s.requestBaseURL(mk("127.0.0.1:1")); got != "https://probe.example.com" {
		t.Fatalf("trusted base URL = %q", got)
	}
	if got := s.requestBaseURL(mk("203.0.113.7:1")); got != "http://internal:28080" {
		t.Fatalf("untrusted peer must not control base URL, got %q", got)
	}
	if !s.isSecureRequest(mk("127.0.0.1:1")) {
		t.Fatal("chained X-Forwarded-Proto starting with https should be secure")
	}
	if s.isSecureRequest(mk("203.0.113.7:1")) {
		t.Fatal("untrusted X-Forwarded-Proto must be ignored")
	}

	bad := mk("127.0.0.1:1")
	bad.Header.Set("X-Forwarded-Proto", "javascript")
	if got := s.requestBaseURL(bad); got != "http://probe.example.com" {
		t.Fatalf("non-http scheme must be ignored, got %q", got)
	}
}
