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
	r.logger.Info("agent auto-update enabled",
		"current_version", version.AgentVersion,
		"source", effectiveUpdateSource(r.cfg.Agent.UpdateSource),
		"interval", updateCheckInterval.String(),
	)

	go func() {
		// Wait briefly after boot before first check so initial telemetry flows immediately.
		select {
		case <-ctx.Done():
			return
		case <-time.After(1 * time.Minute):
		}
		r.triggerUpdate(ctx, false, "")

		ticker := time.NewTicker(updateCheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				r.triggerUpdate(ctx, false, "")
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

// NormalizeUpdateSource validates an agent update source ("auto", "controller", or "github").
func NormalizeUpdateSource(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto":
		return "auto", nil
	case "controller":
		return "controller", nil
	case "github":
		return "github", nil
	default:
		return "", fmt.Errorf("invalid update source %q (must be auto, controller, or github)", raw)
	}
}

func effectiveUpdateSource(raw string) string {
	s, err := NormalizeUpdateSource(raw)
	if err != nil {
		return "auto"
	}
	return s
}

// NormalizeUpdateMirror validates an optional HTTPS GitHub mirror prefix.
func NormalizeUpdateMirror(raw string) (string, error) {
	m := strings.TrimSpace(raw)
	if m == "" {
		return "", nil
	}
	u, err := url.Parse(m)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("mirror must be a valid https:// prefix URL (no credentials or query params)")
	}
	host := strings.ToLower(strings.Trim(u.Hostname(), "[]"))
	if host == "localhost" || strings.HasSuffix(host, ".local") || isLoopbackHost(host) {
		return "", errors.New("mirror cannot point to localhost")
	}
	return strings.TrimRight(m, "/") + "/", nil
}

func (r *Runner) triggerUpdate(ctx context.Context, manual bool, sourceOverride string) {
	if !r.updating.CompareAndSwap(false, true) {
		r.logger.Info("agent update already in progress, skipping duplicate trigger")
		return
	}
	defer r.updating.Store(false)
	r.checkAndApplyUpdate(ctx, manual, sourceOverride)
}

func (r *Runner) checkAndApplyUpdate(ctx context.Context, manual bool, sourceOverride string) {
	if runtime.GOOS != "linux" {
		if manual {
			r.logger.Info("ignoring remote update trigger on non-Linux platform", "os", runtime.GOOS)
		}
		return
	}

	source := effectiveUpdateSource(r.cfg.Agent.UpdateSource)
	if strings.TrimSpace(sourceOverride) != "" {
		if s, err := NormalizeUpdateSource(sourceOverride); err == nil {
			source = s
		}
	}
	mirror, _ := NormalizeUpdateMirror(r.cfg.Agent.UpdateMirror)

	if manual {
		r.logger.Info("remote update check triggered by controller",
			"current", version.AgentVersion,
			"source", source,
		)
	}

	downloadURL, targetVersion, expectedSHA, resolvedFrom := r.resolveUpdateSource(ctx, source, mirror, false, false)
	if downloadURL == "" || !isNewerVersion(targetVersion, version.AgentVersion) {
		if manual {
			r.logger.Info("no newer agent version available",
				"current", version.AgentVersion,
				"target", targetVersion,
				"source", source,
			)
		}
		return
	}

	r.logger.Info("newer agent version detected, downloading",
		"current", version.AgentVersion,
		"target", targetVersion,
		"from", resolvedFrom,
		"url", downloadURL,
		"manual", manual,
	)

	if err := applyBinaryUpdate(ctx, downloadURL, expectedSHA, false, false, true, nil, r.logger); err != nil {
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

func fetchTextOverHTTPS(ctx context.Context, client *http.Client, rawURL string, maxBytes int64) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" {
		return ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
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
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		return ""
	}
	return string(body)
}

func (r *Runner) resolveControllerSource(ctx context.Context, allowHTTP, force bool) (downloadURL, targetVersion, expectedSHA string) {
	if strings.TrimSpace(r.cfg.Server.Host) == "" {
		return "", "", ""
	}
	if !r.cfg.Server.TLS && !isLoopbackHost(r.cfg.Server.Host) && !allowHTTP {
		return "", "", ""
	}
	latestURL := fmt.Sprintf("%s/api/agent/latest?os=%s&arch=%s", r.httpBaseURL(), runtime.GOOS, runtime.GOARCH)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestURL, nil)
	if err != nil {
		return "", "", ""
	}
	ctrlClient := newUpdateHTTPClient(15*time.Second, r.cfg.Server.TLS)
	resp, err := ctrlClient.Do(req)
	if err != nil {
		return "", "", ""
	}
	var info controllerLatestResp
	errDec := json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&info)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || errDec != nil || !info.Available {
		return "", "", ""
	}
	if !strings.HasPrefix(info.DownloadPath, "/downloads/") || strings.Contains(info.DownloadPath, "..") || !isValidSHA256Hex(info.SHA256) {
		return "", "", ""
	}
	if !force && !isNewerVersion(info.Version, version.AgentVersion) {
		return "", info.Version, ""
	}
	return r.httpBaseURL() + info.DownloadPath, info.Version, strings.ToLower(strings.TrimSpace(info.SHA256))
}

func resolveGitHubSource(ctx context.Context, mirror string, force bool) (downloadURL, targetVersion, expectedSHA string) {
	wantAsset := fmt.Sprintf("pharos-agent-%s-%s", runtime.GOOS, runtime.GOARCH)
	ghClient := newUpdateHTTPClient(20*time.Second, true)

	// When a mirror prefix is specified, pull directly from releases/latest/download
	// via the mirror without needing api.github.com access.
	if mirror != "" {
		relBase := fmt.Sprintf("https://github.com/%s/releases/latest/download", defaultGitHubRepo)
		remoteAgentVer := strings.TrimPrefix(strings.TrimSpace(fetchTextOverHTTPS(ctx, ghClient, mirror+relBase+"/agent-version.txt", 128)), "v")
		if remoteAgentVer != "" && !force && !isNewerVersion(remoteAgentVer, version.AgentVersion) {
			return "", remoteAgentVer, ""
		}
		csText := fetchTextOverHTTPS(ctx, ghClient, mirror+relBase+"/checksums.txt", 128<<10)
		sha := parseChecksumForAsset(strings.NewReader(csText), wantAsset)
		if !isValidSHA256Hex(sha) {
			return "", remoteAgentVer, ""
		}
		return mirror + relBase + "/" + wantAsset, remoteAgentVer, sha
	}

	// Direct GitHub Releases over HTTPS with mandatory checksums.txt verification.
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
	if !force && !isNewerVersion(remoteAgentVer, version.AgentVersion) {
		return "", remoteAgentVer, ""
	}

	if assetURL == "" || checksumsURL == "" {
		return "", remoteAgentVer, ""
	}
	sha := fetchGitHubAssetSHA256(ctx, ghClient, checksumsURL, wantAsset)
	if !isValidSHA256Hex(sha) {
		return "", remoteAgentVer, ""
	}
	return assetURL, remoteAgentVer, sha
}

func (r *Runner) resolveUpdateSource(ctx context.Context, source, mirror string, allowHTTP, force bool) (downloadURL, targetVersion, expectedSHA, resolvedFrom string) {
	if source == "auto" || source == "controller" {
		dl, ver, sha := r.resolveControllerSource(ctx, allowHTTP, force)
		if dl != "" {
			return dl, ver, sha, "controller"
		}
		if source == "controller" {
			return "", ver, "", "controller"
		}
	}
	if source == "auto" || source == "github" {
		dl, ver, sha := resolveGitHubSource(ctx, mirror, force)
		if dl != "" {
			if mirror != "" {
				return dl, ver, sha, "github(" + mirror + ")"
			}
			return dl, ver, sha, "github"
		}
		return "", ver, "", "github"
	}
	return "", "", "", source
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

type cliProgressWriter struct {
	out        io.Writer
	total      int64
	downloaded int64
	lastPrint  time.Time
}

func (p *cliProgressWriter) Write(b []byte) (int, error) {
	n := len(b)
	p.downloaded += int64(n)
	if p.out != nil && (p.lastPrint.IsZero() || time.Since(p.lastPrint) >= 120*time.Millisecond) {
		p.lastPrint = time.Now()
		p.render()
	}
	return n, nil
}

func (p *cliProgressWriter) render() {
	if p.out == nil {
		return
	}
	if p.total > 0 {
		pct := int(p.downloaded * 100 / p.total)
		if pct > 100 {
			pct = 100
		}
		filled := pct / 5
		bar := strings.Repeat("#", filled) + strings.Repeat("-", 20-filled)
		fmt.Fprintf(p.out, "\r  [%s] %3d%%  %.2f / %.2f MB", bar, pct, float64(p.downloaded)/(1<<20), float64(p.total)/(1<<20))
	} else {
		fmt.Fprintf(p.out, "\r  Downloading... %.2f MB", float64(p.downloaded)/(1<<20))
	}
}

func applyBinaryUpdate(ctx context.Context, downloadURL, expectedSHA string, allowHTTP, force, reexec bool, progressOut io.Writer, logger *slog.Logger) error {
	expectedSHA = strings.ToLower(strings.TrimSpace(expectedSHA))
	if !isValidSHA256Hex(expectedSHA) {
		return errors.New("refusing update without valid sha256 checksum")
	}
	parsedURL, err := url.Parse(downloadURL)
	if err != nil {
		return fmt.Errorf("invalid update url: %w", err)
	}
	if parsedURL.Scheme != "https" && !isLoopbackHost(parsedURL.Hostname()) && !allowHTTP {
		return fmt.Errorf("refusing non-HTTPS update url: %s (pass --allow-http to override)", parsedURL.Scheme)
	}

	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolved
	}

	dlCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()

	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "pharos-agent/"+version.AgentVersion)

	client := newUpdateHTTPClient(3*time.Minute, parsedURL.Scheme == "https")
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
	var writers []io.Writer
	writers = append(writers, tmpFile, hasher)
	var pw *cliProgressWriter
	if progressOut != nil {
		pw = &cliProgressWriter{out: progressOut, total: resp.ContentLength}
		writers = append(writers, pw)
	}
	n, err := io.Copy(io.MultiWriter(writers...), io.LimitReader(resp.Body, maxUpdateBinarySize+1))
	if pw != nil {
		pw.render()
		fmt.Fprintln(progressOut)
	}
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
	if !force && detectedVer != "" && !isNewerVersion(detectedVer, version.AgentVersion) {
		if logger != nil {
			logger.Info("downloaded agent binary is not newer than current, skipping replace",
				"current", version.AgentVersion,
				"downloaded", detectedVer,
			)
		}
		if progressOut != nil {
			fmt.Fprintf(progressOut, "Already up to date (current v%s, remote v%s). Pass --force to reinstall.\n", version.AgentVersion, detectedVer)
		}
		return nil
	}

	backupPath := exePath + ".bak"
	if err := copyExecutableFile(exePath, backupPath); err != nil {
		return fmt.Errorf("backup current binary: %w", err)
	}

	if err := os.Rename(tmpPath, exePath); err != nil {
		return fmt.Errorf("replace binary: %w", err)
	}

	if !reexec {
		if progressOut != nil {
			if detectedVer != "" {
				fmt.Fprintf(progressOut, "Updated pharos-agent: v%s -> v%s (%s)\n", version.AgentVersion, detectedVer, exePath)
			} else {
				fmt.Fprintf(progressOut, "Updated pharos-agent binary (%s)\n", exePath)
			}
		}
		return nil
	}

	if logger != nil {
		logger.Info("agent binary updated, restarting in place", "path", exePath)
	}
	if err := reexecSelf(exePath); err != nil {
		// Roll back to previous working binary if exec fails.
		if rbErr := os.Rename(backupPath, exePath); rbErr != nil {
			if logger != nil {
				logger.Error("agent update rollback failed", "exec_err", err, "rollback_err", rbErr)
			}
		} else if logger != nil {
			logger.Warn("agent reexec failed, rolled back binary", "err", err)
		}
		return fmt.Errorf("reexec updated binary: %w", err)
	}
	return nil
}

// ManualUpdateOptions configures a CLI-initiated agent update (`pharos-agent update`).
type ManualUpdateOptions struct {
	Config    config.AgentConfig
	Source    string // auto | controller | github (overrides Config.Agent.UpdateSource)
	Mirror    string // optional https:// GitHub mirror prefix
	Force     bool
	AllowHTTP bool
	NoRestart bool
	Out       io.Writer
}

// RunManualUpdate checks, downloads, verifies, replaces the pharos-agent binary,
// and optionally restarts the pharos-agent systemd service.
func RunManualUpdate(ctx context.Context, opts ManualUpdateOptions) error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("self-update is currently supported on Linux only (detected %s)", runtime.GOOS)
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	rawSource := opts.Source
	if strings.TrimSpace(rawSource) == "" {
		rawSource = opts.Config.Agent.UpdateSource
	}
	source, err := NormalizeUpdateSource(rawSource)
	if err != nil {
		return err
	}
	rawMirror := opts.Mirror
	if strings.TrimSpace(rawMirror) == "" {
		rawMirror = opts.Config.Agent.UpdateMirror
	}
	mirror, err := NormalizeUpdateMirror(rawMirror)
	if err != nil {
		return err
	}

	fmt.Fprintf(out, "Current pharos-agent version: v%s (%s/%s)\n", version.AgentVersion, runtime.GOOS, runtime.GOARCH)
	if mirror != "" {
		fmt.Fprintf(out, "Checking updates (source=%s, mirror=%s)...\n", source, mirror)
	} else {
		fmt.Fprintf(out, "Checking updates (source=%s)...\n", source)
	}

	runner := &Runner{cfg: opts.Config}
	downloadURL, targetVer, expectedSHA, resolvedFrom := runner.resolveUpdateSource(ctx, source, mirror, opts.AllowHTTP, opts.Force)
	if downloadURL == "" {
		if targetVer != "" && !opts.Force && !isNewerVersion(targetVer, version.AgentVersion) {
			fmt.Fprintf(out, "Already up to date (current v%s, remote v%s). Use --force to reinstall.\n", version.AgentVersion, targetVer)
			return nil
		}
		if source == "controller" && !opts.Config.Server.TLS && !isLoopbackHost(opts.Config.Server.Host) && !opts.AllowHTTP {
			return errors.New("controller uses plain HTTP; pass --allow-http to download from an HTTP controller, or use --source github")
		}
		return fmt.Errorf("failed to locate verifiable agent binary from source=%s", source)
	}

	if targetVer != "" {
		fmt.Fprintf(out, "Downloading v%s from %s:\n  %s\n", targetVer, resolvedFrom, downloadURL)
	} else {
		fmt.Fprintf(out, "Downloading from %s:\n  %s\n", resolvedFrom, downloadURL)
	}

	if err := applyBinaryUpdate(ctx, downloadURL, expectedSHA, opts.AllowHTTP, opts.Force, false, out, nil); err != nil {
		return err
	}

	if !opts.NoRestart {
		if _, err := exec.LookPath("systemctl"); err == nil {
			if exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", "pharos-agent").Run() == nil {
				fmt.Fprintln(out, "Restarting pharos-agent.service...")
				if rerr := exec.CommandContext(ctx, "systemctl", "restart", "pharos-agent").Run(); rerr != nil {
					return fmt.Errorf("binary updated, but failed to restart pharos-agent.service: %w", rerr)
				}
				fmt.Fprintln(out, "pharos-agent.service restarted.")
			}
		}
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
