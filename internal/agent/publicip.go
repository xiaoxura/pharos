package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

type PublicNetInfo struct {
	IPv4        string
	IPv6        string
	CountryCode string
}

// DetectPublicNet resolves the host's public IPv4, IPv6 and ISO 3166-1 alpha-2 country code.
// It explicitly disables env HTTP proxies, prefers direct-friendly IPv4 probes first,
// and resolves country code by querying the detected IP explicitly so TUN proxies don't skew GeoIP.
func DetectPublicNet(parent context.Context) PublicNetInfo {
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()

	var info PublicNetInfo
	var wg sync.WaitGroup

	wg.Add(2)
	go func() {
		defer wg.Done()
		// Domestic/direct-friendly endpoints first so machines with split-tunnel proxies
		// still report their real WAN IP, while overseas VPSs work identically on all endpoints.
		info.IPv4 = fetchPublicIP(ctx, "tcp4", []string{
			"https://myip.ipip.net/s",
			"https://ip.3322.net",
			"https://api.ipify.org",
			"https://ipv4.icanhazip.com",
			"https://ifconfig.me/ip",
		})
	}()

	go func() {
		defer wg.Done()
		info.IPv6 = fetchPublicIP(ctx, "tcp6", []string{
			"https://6.ipw.cn",
			"https://api6.ipify.org",
			"https://ipv6.icanhazip.com",
		})
	}()

	wg.Wait()

	targetIP := info.IPv4
	if targetIP == "" {
		targetIP = info.IPv6
	}
	if targetIP != "" {
		info.CountryCode = fetchCountryForIP(ctx, targetIP)
	}
	return info
}

func newDirectHTTPClient(network string) *http.Client {
	dialer := &net.Dialer{Timeout: 3 * time.Second}
	tr := &http.Transport{
		Proxy:             nil, // Ignore HTTP_PROXY / HTTPS_PROXY env vars
		DisableKeepAlives: true,
	}
	if network != "" {
		tr.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, addr)
		}
	} else {
		tr.DialContext = dialer.DialContext
	}
	return &http.Client{
		Transport: tr,
		Timeout:   4 * time.Second,
	}
}

func fetchPublicIP(ctx context.Context, network string, endpoints []string) string {
	client := newDirectHTTPClient(network)
	for _, ep := range endpoints {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "curl/8.0")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 128))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			continue
		}
		addr, err := netip.ParseAddr(strings.TrimSpace(string(body)))
		if err != nil {
			continue
		}
		if network == "tcp4" && !addr.Is4() {
			continue
		}
		if network == "tcp6" && !addr.Is6() {
			continue
		}
		if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsUnspecified() {
			continue
		}
		return addr.String()
	}
	return ""
}

// fetchCountryForIP queries GeoIP for the explicitly detected IP address rather than
// the requester's egress IP, avoiding proxy/TUN mismatch.
func fetchCountryForIP(ctx context.Context, ip string) string {
	client := newDirectHTTPClient("")

	// 1. ipinfo.io/<ip>/country -> plain 2-letter ISO code
	if code := fetchPlainCountry(ctx, client, fmt.Sprintf("https://ipinfo.io/%s/country", ip)); code != "" {
		return code
	}

	// 2. api.country.is/<ip> -> {"ip":"...","country":"CN"}
	if req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("https://api.country.is/%s", ip), nil); err == nil {
		req.Header.Set("User-Agent", "pharos-agent")
		if resp, err := client.Do(req); err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var parsed struct {
					Country string `json:"country"`
				}
				if json.Unmarshal(body, &parsed) == nil {
					if code := validISO2(parsed.Country); code != "" {
						return code
					}
				}
			}
		}
	}

	// 3. ipapi.co/<ip>/country_code -> plain 2-letter ISO code
	if code := fetchPlainCountry(ctx, client, fmt.Sprintf("https://ipapi.co/%s/country_code", ip)); code != "" {
		return code
	}

	return ""
}

func fetchPlainCountry(ctx context.Context, client *http.Client, url string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "curl/8.0")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 32))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	return validISO2(string(body))
}

func validISO2(s string) string {
	code := strings.ToUpper(strings.TrimSpace(s))
	if code == "UK" {
		return "GB"
	}
	if len(code) == 2 && code[0] >= 'A' && code[0] <= 'Z' && code[1] >= 'A' && code[1] <= 'Z' {
		return code
	}
	return ""
}
