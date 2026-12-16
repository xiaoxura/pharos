package agent

import (
	"context"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/xiaoxura/pharos/internal/model"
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
	if strings.EqualFold(t.Type, model.ProbeTypeHTTP) {
		err = probeHTTP(ctx, t.Target)
	} else {
		err = probeTCP(ctx, t.Target)
	}
	elapsedMs := float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		return model.ProbeResult{
			TargetID:  t.ID,
			Timestamp: ts,
			LatencyMs: -1,
			Success:   false,
		}
	}
	return model.ProbeResult{
		TargetID:  t.ID,
		Timestamp: ts,
		LatencyMs: math.Round(elapsedMs*100) / 100,
		Success:   true,
	}
}

func probeTCP(ctx context.Context, addr string) error {
	if !strings.Contains(addr, ":") {
		addr = net.JoinHostPort(addr, "443")
	}
	dialer := &net.Dialer{Timeout: 4 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	_ = conn.Close()
	return nil
}

func probeHTTP(ctx context.Context, rawURL string) error {
	if !strings.HasPrefix(rawURL, "http://") && !strings.HasPrefix(rawURL, "https://") {
		rawURL = "https://" + rawURL
	}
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
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "pharos-probe")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.StatusCode >= 500 {
		return net.UnknownNetworkError("http 5xx")
	}
	return nil
}
