package agent

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xiaoxura/pharos/internal/model"
)

var (
	pingTimePattern      = regexp.MustCompile(`(?:time|时间)[=<]\s*([0-9.]+)\s*ms`)
	icmpSafeTargetRegexp = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]*$`)
)

type ProbeScheduler struct {
	mu      sync.Mutex
	targets []model.ProbeTarget
	nextRun map[string]time.Time
}

func NewProbeScheduler() *ProbeScheduler {
	return &ProbeScheduler{
		nextRun: make(map[string]time.Time),
	}
}

func (p *ProbeScheduler) SetTargets(targets []model.ProbeTarget) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.targets = make([]model.ProbeTarget, len(targets))
	copy(p.targets, targets)

	now := time.Now()
	valid := make(map[string]bool, len(targets))
	for _, t := range targets {
		valid[t.ID] = true
		if _, exists := p.nextRun[t.ID]; !exists {
			// Run newly assigned probes promptly so charts populate right away.
			p.nextRun[t.ID] = now.Add(1 * time.Second)
		}
	}
	for id := range p.nextRun {
		if !valid[id] {
			delete(p.nextRun, id)
		}
	}
}

func (p *ProbeScheduler) Run(ctx context.Context, report func([]model.ProbeResult)) {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			due := p.collectDue(now)
			if len(due) == 0 {
				continue
			}
			go func(tasks []model.ProbeTarget) {
				results := runProbes(ctx, tasks)
				if len(results) > 0 && ctx.Err() == nil {
					report(results)
				}
			}(due)
		}
	}
}

func (p *ProbeScheduler) collectDue(now time.Time) []model.ProbeTarget {
	p.mu.Lock()
	defer p.mu.Unlock()
	var due []model.ProbeTarget
	for _, t := range p.targets {
		if !t.Enabled {
			continue
		}
		if next, ok := p.nextRun[t.ID]; !ok || !now.Before(next) {
			due = append(due, t)
			interval := t.IntervalSec
			if interval < 10 {
				interval = 60
			}
			p.nextRun[t.ID] = now.Add(time.Duration(interval) * time.Second)
		}
	}
	return due
}

func runProbes(ctx context.Context, tasks []model.ProbeTarget) []model.ProbeResult {
	results := make([]model.ProbeResult, len(tasks))
	var wg sync.WaitGroup
	wg.Add(len(tasks))

	for i, task := range tasks {
		go func(idx int, t model.ProbeTarget) {
			defer wg.Done()
			results[idx] = executeProbe(ctx, t)
		}(i, task)
	}
	wg.Wait()
	return results
}

func executeProbe(parent context.Context, t model.ProbeTarget) model.ProbeResult {
	ts := time.Now().Unix()
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()

	start := time.Now()
	var err error
	var extra float64
	var detail string

	switch strings.ToLower(t.Type) {
	case model.ProbeTypeHTTP:
		err = probeHTTP(ctx, t.Target, t.ExpectStatus, t.Keyword)
	case model.ProbeTypeICMP:
		var ms float64
		ms, err = probeICMP(ctx, t.Target)
		if err == nil && ms > 0 {
			return model.ProbeResult{
				TargetID: t.ID, Timestamp: ts,
				LatencyMs: math.Round(ms*100) / 100, Success: true,
			}
		}
	case model.ProbeTypeDNS:
		var ips []string
		ips, err = probeDNS(ctx, t.Target)
		extra = float64(len(ips))
		if len(ips) > 0 {
			if len(ips) > 3 {
				ips = ips[:3]
			}
			detail = strings.Join(ips, ", ")
		}
	case model.ProbeTypeTLS:
		var days float64
		var hasCert bool
		days, hasCert, err = probeTLS(ctx, t.Target)
		if hasCert {
			extra = days
			if days < 0 {
				detail = fmt.Sprintf("证书已过期 %.0f 天", -days)
			} else {
				detail = fmt.Sprintf("证书剩余 %.0f 天", days)
			}
		}
	default:
		err = probeTCP(ctx, t.Target)
	}
	elapsedMs := float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		return model.ProbeResult{
			TargetID:  t.ID,
			Timestamp: ts,
			LatencyMs: -1,
			Success:   false,
			Detail:    detail,
			Extra:     extra,
		}
	}
	return model.ProbeResult{
		TargetID:  t.ID,
		Timestamp: ts,
		LatencyMs: math.Round(elapsedMs*100) / 100,
		Success:   true,
		Detail:    detail,
		Extra:     extra,
	}
}

func probeTCP(ctx context.Context, addr string) error {
	addr = ensureHostPort(addr, "443")
	dialer := &net.Dialer{Timeout: 4 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	_ = conn.Close()
	return nil
}

func probeHTTP(ctx context.Context, rawURL string, expectStatus int, keyword string) error {
	if !strings.HasPrefix(rawURL, "http://") && !strings.HasPrefix(rawURL, "https://") {
		rawURL = "https://" + rawURL
	}
	keyword = strings.TrimSpace(keyword)
	client := &http.Client{
		Timeout: 4 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return errors.New("disallowed redirect scheme")
			}
			return nil
		},
		Transport: &http.Transport{
			Proxy:             nil,
			DisableKeepAlives: true,
		},
	}
	method := http.MethodHead
	if keyword != "" {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "pharos-probe")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if keyword != "" {
		body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
		if err != nil {
			return err
		}
		if !strings.Contains(string(body), keyword) {
			return fmt.Errorf("response body does not contain keyword")
		}
	} else {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	}
	if expectStatus > 0 {
		if resp.StatusCode != expectStatus {
			return fmt.Errorf("expected status %d, got %d", expectStatus, resp.StatusCode)
		}
		return nil
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("http status %d", resp.StatusCode)
	}
	return nil
}

func ensureHostPort(raw, defaultPort string) string {
	raw = strings.TrimSpace(raw)
	if _, _, err := net.SplitHostPort(raw); err == nil {
		return raw
	}
	return net.JoinHostPort(strings.Trim(raw, "[]"), defaultPort)
}

func probeDNS(ctx context.Context, target string) ([]string, error) {
	host := target
	resolver := net.DefaultResolver
	if h, server, ok := strings.Cut(target, "@"); ok {
		host = h
		server = ensureHostPort(server, "53")
		resolver = &net.Resolver{
			PreferGo: true,
			Dial: func(dctx context.Context, network, _ string) (net.Conn, error) {
				d := net.Dialer{Timeout: 3 * time.Second}
				return d.DialContext(dctx, "udp", server)
			},
		}
	}
	return resolver.LookupHost(ctx, strings.TrimSpace(host))
}

func probeTLS(ctx context.Context, target string) (float64, bool, error) {
	host := ensureHostPort(target, "443")
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		return 0, false, err
	}
	// Skip verification during handshake so we can still inspect expired certificates
	// and report accurate negative remaining days, then verify the chain explicitly.
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 4 * time.Second},
		Config: &tls.Config{
			ServerName:         h,
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: true, //nolint:gosec // verified explicitly below after reading NotAfter
		},
	}
	rawConn, err := dialer.DialContext(ctx, "tcp", host)
	if err != nil {
		return 0, false, err
	}
	defer rawConn.Close()
	tlsConn, ok := rawConn.(*tls.Conn)
	if !ok {
		return 0, false, errors.New("unexpected non-TLS connection")
	}
	state := tlsConn.ConnectionState()
	if len(state.PeerCertificates) == 0 {
		return 0, false, errors.New("no peer certificate")
	}
	leaf := state.PeerCertificates[0]
	days := time.Until(leaf.NotAfter).Hours() / 24
	days = math.Floor(days*10) / 10

	intermediates := x509.NewCertPool()
	for _, c := range state.PeerCertificates[1:] {
		intermediates.AddCert(c)
	}
	verifyOpts := x509.VerifyOptions{
		DNSName:       h,
		Intermediates: intermediates,
	}
	if _, verifyErr := leaf.Verify(verifyOpts); verifyErr != nil {
		return days, true, verifyErr
	}
	if days < 0 {
		return days, true, errors.New("certificate expired")
	}
	return days, true, nil
}

func probeICMP(ctx context.Context, target string) (float64, error) {
	target = strings.TrimSpace(target)
	if target == "" || strings.HasPrefix(target, "-") || !icmpSafeTargetRegexp.MatchString(target) {
		return 0, errors.New("invalid icmp target")
	}
	path, err := exec.LookPath("ping")
	if err != nil {
		return 0, errors.New("ping command not found on agent host")
	}
	var args []string
	switch runtime.GOOS {
	case "windows":
		args = []string{"-n", "1", "-w", "4000", target}
	case "darwin":
		args = []string{"-c", "1", "-W", "4000", target}
	default:
		// Omit "--" so BusyBox/Alpine ping works alongside iputils ping; target is already validated above.
		args = []string{"-c", "1", "-W", "4", target}
	}
	start := time.Now()
	out, err := exec.CommandContext(ctx, path, args...).CombinedOutput()
	if err != nil {
		return 0, err
	}
	if m := pingTimePattern.FindSubmatch(out); len(m) == 2 {
		if v, err := strconv.ParseFloat(string(m[1]), 64); err == nil && v >= 0 {
			return v, nil
		}
	}
	return float64(time.Since(start).Microseconds()) / 1000.0, nil
}
