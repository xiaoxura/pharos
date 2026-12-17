package agent

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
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
	r.logger.Info("agent auto-update enabled", "current_version", version.AgentVersion, "interval", updateCheckInterval.String())

	go func() {
		// Wait briefly after boot before first check so initial telemetry flows immediately.
		select {
		case <-ctx.Done():
			return
		case <-time.After(1 * time.Minute):
		}
		r.triggerUpdate(ctx, false)

		ticker := time.NewTicker(updateCheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				r.triggerUpdate(ctx, false)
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

func (r *Runner) triggerUpdate(ctx context.Context, manual bool) {
	if !r.updating.CompareAndSwap(false, true) {
		r.logger.Info("agent update already in progress, skipping duplicate trigger")
		return
	}
	defer r.updating.Store(false)
	r.checkAndApplyUpdate(ctx, manual)
}

func (r *Runner) checkAndApplyUpdate(ctx context.Context, manual bool) {
	if runtime.GOOS != "linux" {
		if manual {
			r.logger.Info("ignoring remote update trigger on non-Linux platform", "os", runtime.GOOS)
		}
		return
	}

	if manual {
		r.logger.Info("remote update check triggered by controller", "current", version.AgentVersion)
	}

	downloadURL, targetVersion, expectedSHA := r.resolveUpdateSource(ctx)
	if downloadURL == "" || !isNewerVersion(targetVersion, version.AgentVersion) {
		if manual {
			r.logger.Info("no newer agent version available", "current", version.AgentVersion, "target", targetVersion)
		}
		return
	}

	r.logger.Info("newer agent version detected, downloading",
		"current", version.AgentVersion,
		"target", targetVersion,
		"url", downloadURL,
		"manual", manual,
	)

	if err := applyBinaryUpdate(ctx, downloadURL, expectedSHA, r.logger); err != nil {
		r.logger.Warn("agent update failed", "err", err)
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

func newUpdateHTTPClient(timeout time.Duration, requireHTTPS bool) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			if requireHTTPS && req.URL.Scheme != "https" {
				return fmt.Errorf("refusing redirect to non-HTTPS URL: %s", req.URL.Scheme)
			}
			return nil
		},
	}
}

func isValidSHA256Hex(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func parseChecksumForAsset(r io.Reader, assetName string) string {
	sc := bufio.NewScanner(io.LimitReader(r, 64<<10))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		hash := strings.TrimSpace(fields[0])
		name := strings.TrimPrefix(strings.TrimSpace(fields[1]), "*")
		if name == assetName && isValidSHA256Hex(hash) {
			return strings.ToLower(hash)
		}
	}
	return ""
}

func fetchGitHubAssetSHA256(ctx context.Context, client *http.Client, checksumsURL, assetName string) string {
	if !isTrustedGitHubDownloadURL(checksumsURL) {
		return ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, checksumsURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "pharos-agent/"+version.AgentVersion)
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	return parseChecksumForAsset(resp.Body, assetName)
}

func fetchGitHubAgentVersion(ctx context.Context, client *http.Client, assetURL string) string {
	if !isTrustedGitHubDownloadURL(assetURL) {
		return ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "pharos-agent/"+version.AgentVersion)
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 128))
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(string(body)), "v")
}

func (r *Runner) resolveUpdateSource(ctx context.Context) (downloadURL, targetVersion, expectedSHA string) {
	// 1. Prefer controller-hosted agent binary only over TLS (or loopback in local dev) to prevent HTTP MITM binary tampering.
	if r.cfg.Server.TLS || isLoopbackHost(r.cfg.Server.Host) {
		latestURL := fmt.Sprintf("%s/api/agent/latest?os=%s&arch=%s", r.httpBaseURL(), runtime.GOOS, runtime.GOARCH)
		if req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestURL, nil); err == nil {
			ctrlClient := newUpdateHTTPClient(15*time.Second, r.cfg.Server.TLS)
			if resp, err := ctrlClient.Do(req); err == nil {
				var info controllerLatestResp
				errDec := json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&info)
				resp.Body.Close()
				if resp.StatusCode == http.StatusOK && errDec == nil && info.Available &&
					strings.HasPrefix(info.DownloadPath, "/downloads/") &&
					!strings.Contains(info.DownloadPath, "..") &&
					isValidSHA256Hex(info.SHA256) &&
					isNewerVersion(info.Version, version.AgentVersion) {
					return r.httpBaseURL() + info.DownloadPath, info.Version, strings.ToLower(strings.TrimSpace(info.SHA256))
				}
			}
		}
	}

	// 2. Fallback to GitHub Releases over HTTPS with mandatory checksums.txt verification.
	ghClient := newUpdateHTTPClient(15*time.Second, true)
	ghURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", defaultGitHubRepo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ghURL, nil)
	if err != nil {
		return "", "", ""
	}
	req.Header.Set("User-Agent", "pharos-agent/"+version.AgentVersion)
	resp, err := ghClient.Do(req)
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

	wantAsset := fmt.Sprintf("pharos-agent-%s-%s", runtime.GOOS, runtime.GOARCH)
	var assetURL, checksumsURL, agentVerURL string
	for _, a := range rel.Assets {
		if a.Name == wantAsset && isTrustedGitHubDownloadURL(a.BrowserDownloadURL) {
			assetURL = a.BrowserDownloadURL
		}
		if a.Name == "checksums.txt" && isTrustedGitHubDownloadURL(a.BrowserDownloadURL) {
			checksumsURL = a.BrowserDownloadURL
		}
		if a.Name == "agent-version.txt" && isTrustedGitHubDownloadURL(a.BrowserDownloadURL) {
			agentVerURL = a.BrowserDownloadURL
		}
	}

	remoteAgentVer := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	if agentVerURL != "" {
		if v := fetchGitHubAgentVersion(ctx, ghClient, agentVerURL); v != "" {
			remoteAgentVer = v
		}
	}
	if !isNewerVersion(remoteAgentVer, version.AgentVersion) {
		return "", "", ""
	}

	if assetURL == "" || checksumsURL == "" {
		return "", "", ""
	}
	sha := fetchGitHubAssetSHA256(ctx, ghClient, checksumsURL, wantAsset)
	if !isValidSHA256Hex(sha) {
		return "", "", ""
	}
	return assetURL, remoteAgentVer, sha
}

func copyExecutableFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func verifyBinaryHealth(ctx context.Context, binPath string) (string, error) {
	hctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(hctx, binPath, "--version").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("new binary health check failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	line := strings.TrimSpace(string(out))
	if strings.HasPrefix(line, "pharos-agent ") {
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			return strings.TrimPrefix(fields[1], "v"), nil
		}
	}
	return "", nil
}

func applyBinaryUpdate(ctx context.Context, downloadURL, expectedSHA string, logger *slog.Logger) error {
	expectedSHA = strings.ToLower(strings.TrimSpace(expectedSHA))
	if !isValidSHA256Hex(expectedSHA) {
		return errors.New("refusing update without valid sha256 checksum")
	}
	parsedURL, err := url.Parse(downloadURL)
	if err != nil {
		return fmt.Errorf("invalid update url: %w", err)
	}
	if parsedURL.Scheme != "https" && !isLoopbackHost(parsedURL.Hostname()) {
		return fmt.Errorf("refusing non-HTTPS update url: %s", parsedURL.Scheme)
	}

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
	req.Header.Set("User-Agent", "pharos-agent/"+version.AgentVersion)

	client := newUpdateHTTPClient(2*time.Minute, parsedURL.Scheme == "https")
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
	if err := tmpFile.Sync(); err != nil {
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

	gotSHA := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(gotSHA, expectedSHA) {
		return fmt.Errorf("sha256 mismatch: expected %s got %s", expectedSHA, gotSHA)
	}

	detectedVer, err := verifyBinaryHealth(dlCtx, tmpPath)
	if err != nil {
		return err
	}
	if detectedVer != "" && !isNewerVersion(detectedVer, version.AgentVersion) {
		logger.Info("downloaded agent binary is not newer than current, skipping replace",
			"current", version.AgentVersion,
			"downloaded", detectedVer,
		)
		return nil
	}

	backupPath := exePath + ".bak"
	if err := copyExecutableFile(exePath, backupPath); err != nil {
		return fmt.Errorf("backup current binary: %w", err)
	}

	if err := os.Rename(tmpPath, exePath); err != nil {
		return fmt.Errorf("replace binary: %w", err)
	}

	logger.Info("agent binary updated, restarting in place", "path", exePath)
	if err := reexecSelf(exePath); err != nil {
		// Roll back to previous working binary if exec fails.
		if rbErr := os.Rename(backupPath, exePath); rbErr != nil {
			logger.Error("agent update rollback failed", "exec_err", err, "rollback_err", rbErr)
		} else {
			logger.Warn("agent reexec failed, rolled back binary", "err", err)
		}
		return fmt.Errorf("reexec updated binary: %w", err)
	}
	return nil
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
