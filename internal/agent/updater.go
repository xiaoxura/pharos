package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/xiaoxura/pharos/internal/config"
	"github.com/xiaoxura/pharos/internal/version"
)

const (
	defaultGitHubRepo   = "xiaoxura/pharos"
	updateCheckInterval = 6 * time.Hour
	maxUpdateBinarySize = 64 << 20 // 64 MiB safety cap
)

type controllerLatestResp struct {
	Version      string `json:"version"`
	DownloadPath string `json:"download_path"`
	SHA256       string `json:"sha256"`
	Available    bool   `json:"available"`
}

func (r *Runner) startAutoUpdater(ctx context.Context) {
	if !r.cfg.Agent.AutoUpdate {
		return
	}
	r.logger.Info("agent auto-update enabled", "current_version", version.Version, "interval", updateCheckInterval.String())

	go func() {
		// Wait briefly after boot before first check so initial telemetry flows immediately.
		select {
		case <-ctx.Done():
			return
		case <-time.After(1 * time.Minute):
		}
		r.checkAndApplyUpdate(ctx)

		ticker := time.NewTicker(updateCheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				r.checkAndApplyUpdate(ctx)
			}
		}
	}()
}

func (r *Runner) httpBaseURL() string {
	scheme := "http"
	if r.cfg.Server.TLS {
		scheme = "https"
	}
	u := url.URL{
		Scheme: scheme,
		Host:   net.JoinHostPort(r.cfg.Server.Host, strconv.Itoa(r.cfg.Server.Port)),
	}
	return u.String()
}

func (r *Runner) checkAndApplyUpdate(ctx context.Context) {
	if runtime.GOOS != "linux" {
		return
	}

	downloadURL, targetVersion, expectedSHA := r.resolveUpdateSource(ctx)
	if downloadURL == "" || !isNewerVersion(targetVersion, version.Version) {
		return
	}

	r.logger.Info("newer agent version detected, downloading",
		"current", version.Version,
		"target", targetVersion,
		"url", downloadURL,
	)

	if err := applyBinaryUpdate(ctx, downloadURL, expectedSHA, r.logger); err != nil {
		r.logger.Warn("agent auto-update failed", "err", err)
	}
}

func isLoopbackHost(host string) bool {
	h := strings.Trim(strings.ToLower(strings.TrimSpace(host)), "[]")
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func isTrustedGitHubDownloadURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "github.com" || strings.HasSuffix(h, ".githubusercontent.com")
}

func (r *Runner) resolveUpdateSource(ctx context.Context) (downloadURL, targetVersion, expectedSHA string) {
	client := &http.Client{Timeout: 15 * time.Second}

	// 1. Prefer controller-hosted agent binary only over TLS (or loopback in local dev) to prevent HTTP MITM binary tampering.
	if r.cfg.Server.TLS || isLoopbackHost(r.cfg.Server.Host) {
		latestURL := fmt.Sprintf("%s/api/agent/latest?os=%s&arch=%s", r.httpBaseURL(), runtime.GOOS, runtime.GOARCH)
		if req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestURL, nil); err == nil {
			if resp, err := client.Do(req); err == nil {
				var info controllerLatestResp
				errDec := json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&info)
				resp.Body.Close()
				if resp.StatusCode == http.StatusOK && errDec == nil && info.Available &&
					strings.HasPrefix(info.DownloadPath, "/downloads/") &&
					!strings.Contains(info.DownloadPath, "..") &&
					len(strings.TrimSpace(info.SHA256)) == 64 &&
					isNewerVersion(info.Version, version.Version) {
					return r.httpBaseURL() + info.DownloadPath, info.Version, info.SHA256
				}
			}
		}
	}

	// 2. Fallback to GitHub Releases over HTTPS.
	ghURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", defaultGitHubRepo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ghURL, nil)
	if err != nil {
		return "", "", ""
	}
	req.Header.Set("User-Agent", "pharos-agent/"+version.Version)
	resp, err := client.Do(req)
	if err != nil {
		return "", "", ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", ""
	}

	var rel struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return "", "", ""
	}
	if !isNewerVersion(rel.TagName, version.Version) {
		return "", "", ""
	}

	wantAsset := fmt.Sprintf("pharos-agent-%s-%s", runtime.GOOS, runtime.GOARCH)
	for _, a := range rel.Assets {
		if a.Name == wantAsset && isTrustedGitHubDownloadURL(a.BrowserDownloadURL) {
			return a.BrowserDownloadURL, strings.TrimPrefix(rel.TagName, "v"), ""
		}
	}
	return "", "", ""
}

func applyBinaryUpdate(ctx context.Context, downloadURL, expectedSHA string, logger *slog.Logger) error {
	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolved
	}

	dlCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "pharos-agent/"+version.Version)

	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download update: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download update: http %d", resp.StatusCode)
	}

	tmpFile, err := os.CreateTemp(filepath.Dir(exePath), ".pharos-agent-update-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer func() {
		_ = os.Remove(tmpPath)
	}()

	hasher := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmpFile, hasher), io.LimitReader(resp.Body, maxUpdateBinarySize+1))
	if err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write update: %w", err)
	}
	if n > maxUpdateBinarySize {
		_ = tmpFile.Close()
		return fmt.Errorf("downloaded file exceeds %d byte cap", maxUpdateBinarySize)
	}
	if err := tmpFile.Chmod(0o755); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if n < 1024 {
		return fmt.Errorf("downloaded file too small (%d bytes)", n)
	}

	// Verify ELF header on Linux.
	header := make([]byte, 4)
	f, err := os.Open(tmpPath)
	if err != nil {
		return err
	}
	_, err = io.ReadFull(f, header)
	_ = f.Close()
	if err != nil || !bytes.Equal(header, []byte{0x7f, 'E', 'L', 'F'}) {
		return fmt.Errorf("downloaded file is not a valid ELF binary")
	}

	if expectedSHA != "" {
		gotSHA := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(gotSHA, strings.TrimSpace(expectedSHA)) {
			return fmt.Errorf("sha256 mismatch: expected %s got %s", expectedSHA, gotSHA)
		}
	}

	if err := os.Rename(tmpPath, exePath); err != nil {
		return fmt.Errorf("replace binary: %w", err)
	}

	logger.Info("agent binary updated, restarting in place", "path", exePath)
	return reexecSelf(exePath)
}

// isNewerVersion compares simple dot-separated semver strings (e.g. "v0.2.0" > "0.1.0").
func isNewerVersion(remote, current string) bool {
	rParts, rOK := parseSemver(remote)
	cParts, cOK := parseSemver(current)
	if !rOK || !cOK {
		return false
	}
	for i := 0; i < 3; i++ {
		if rParts[i] != cParts[i] {
			return rParts[i] > cParts[i]
		}
	}
	return false
}

func parseSemver(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V"))
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// Ensure config import stays referenced for Runner.cfg.
var _ config.AgentConfig
