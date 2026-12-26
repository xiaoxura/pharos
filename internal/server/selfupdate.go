package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xiaoxura/pharos/internal/store"
	"github.com/xiaoxura/pharos/internal/version"
)

const (
	defaultPharosGitHubRepo = "xiaoxura/pharos"
	maxControllerUploadSize = 128 << 20 // 128 MiB
	maxAgentUploadSize      = 64 << 20  // 64 MiB
)

var (
	selfUpdateInProgress atomic.Bool
	agentSyncInProgress  atomic.Bool
)

var allAgentTargets = []string{
	"pharos-agent-linux-amd64",
	"pharos-agent-linux-arm64",
	"pharos-agent-darwin-amd64",
	"pharos-agent-darwin-arm64",
	"pharos-agent-windows-amd64.exe",
}

func isAllowedAgentTarget(name string) bool {
	for _, t := range allAgentTargets {
		if t == name {
			return true
		}
	}
	return false
}

type hostedAgentInfo struct {
	Name      string `json:"name"`
	Version   string `json:"version,omitempty"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
	UpdatedAt int64  `json:"updated_at"`
}

type cachedAgentMeta struct {
	size    int64
	modNano int64
	sha256  string
	version string
}

func (s *Server) SetSelfRestartHandler(fn func()) {
	s.selfRestart = fn
}

func (s *Server) triggerSelfRestart() {
	if s.selfRestart != nil {
		s.selfRestart()
	}
}

func resolveControllerExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		return resolved, nil
	}
	return exe, nil
}

func canSelfUpdateExecutable() (string, bool, string) {
	if runtime.GOOS != "linux" {
		return "", false, fmt.Sprintf("仅支持 Linux 平台在线热替换（当前为 %s）", runtime.GOOS)
	}
	exePath, err := resolveControllerExecutable()
	if err != nil || exePath == "" {
		return "", false, "无法定位当前主控可执行文件路径"
	}
	dir := filepath.Dir(exePath)
	probe, err := os.CreateTemp(dir, ".pharos-perm-check-*")
	if err != nil {
		return exePath, false, "当前主控所在目录无写入权限，无法在线替换"
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return exePath, true, ""
}

func parseAgentTargetPlatform(assetName string) (goos, goarch string) {
	trimmed := strings.TrimPrefix(assetName, "pharos-agent-")
	trimmed = strings.TrimSuffix(trimmed, ".exe")
	parts := strings.Split(trimmed, "-")
	if len(parts) == 2 {
		return parts[0], parts[1]
	}
	return "", ""
}

func parseVersionFromLDFlags(ldflags string) string {
	// Prefer AgentVersion (used by decoupled agent builds), falling back to Version
	// for legacy agent binaries built before version decoupling.
	for _, key := range []string{"internal/version.AgentVersion=", "internal/version.Version="} {
		idx := strings.Index(ldflags, key)
		if idx < 0 {
			continue
		}
		rest := ldflags[idx+len(key):]
		end := strings.IndexAny(rest, " \t'\"\r\n")
		if end >= 0 {
			rest = rest[:end]
		}
		if v := strings.TrimPrefix(strings.TrimSpace(rest), "v"); v != "" {
			return v
		}
	}
	return ""
}

// extractEmbeddedAgentVersion reads internal/version.AgentVersion directly from a compiled
// controller binary's Go buildinfo -ldflags (ignoring internal/version.Version, which on a
// controller binary is the controller version rather than the agent version).
func extractEmbeddedAgentVersion(binPath string) string {
	bi, err := buildinfo.ReadFile(binPath)
	if err != nil {
		return ""
	}
	const key = "internal/version.AgentVersion="
	for _, s := range bi.Settings {
		if s.Key != "-ldflags" {
			continue
		}
		idx := strings.Index(s.Value, key)
		if idx < 0 {
			continue
		}
		rest := s.Value[idx+len(key):]
		if end := strings.IndexAny(rest, " \t'\"\r\n"); end >= 0 {
			rest = rest[:end]
		}
		if v := strings.TrimPrefix(strings.TrimSpace(rest), "v"); v != "" {
			return v
		}
	}
	return ""
}

// shouldSkipHostedAgentSync reports whether an existing hosted agent binary can be skipped
// because either its SHA-256 already matches checksums.txt OR its detected AgentVersion is
// already at (or newer than) the release's target AgentVersion.
func shouldSkipHostedAgentSync(curSHA, wantSHA, curVer, targetAgentVer string) bool {
	if curSHA != "" && wantSHA != "" && strings.EqualFold(curSHA, wantSHA) {
		return true
	}
	cleanCur := strings.TrimPrefix(strings.TrimSpace(curVer), "v")
	cleanTarget := strings.TrimPrefix(strings.TrimSpace(targetAgentVer), "v")
	if cleanCur != "" && cleanTarget != "" && !compareSemver(cleanTarget, cleanCur) {
		return true
	}
	return false
}

func inspectGoAgentBuildInfo(path, assetName string) (detectedVer string, isGoBin bool, err error) {
	bi, rerr := buildinfo.ReadFile(path)
	if rerr != nil {
		return "", false, nil
	}
	if bi.Path != "" && !strings.HasSuffix(bi.Path, "/cmd/pharos-agent") {
		return "", true, fmt.Errorf("上传的文件不是 pharos-agent 二进制（检测到 %s）", bi.Path)
	}
	wantOS, wantArch := parseAgentTargetPlatform(assetName)
	var gotOS, gotArch, ldflags string
	for _, s := range bi.Settings {
		switch s.Key {
		case "GOOS":
			gotOS = s.Value
		case "GOARCH":
			gotArch = s.Value
		case "-ldflags":
			ldflags = s.Value
		}
	}
	if wantOS != "" && gotOS != "" && gotOS != wantOS {
		return "", true, fmt.Errorf("二进制平台不匹配：期望 %s，实际为 %s", wantOS, gotOS)
	}
	if wantArch != "" && gotArch != "" && gotArch != wantArch {
		return "", true, fmt.Errorf("二进制架构不匹配：期望 %s，实际为 %s", wantArch, gotArch)
	}
	return parseVersionFromLDFlags(ldflags), true, nil
}

func detectAgentVersionExec(path string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "version").CombinedOutput()
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(out))
	if !strings.HasPrefix(line, "pharos-agent ") {
		return ""
	}
	fields := strings.Fields(line)
	if len(fields) >= 2 {
		return strings.TrimPrefix(fields[1], "v")
	}
	return ""
}

func detectHostedAgentVersion(path, assetName string) string {
	ver, isGoBin, err := inspectGoAgentBuildInfo(path, assetName)
	if err != nil {
		return ""
	}
	if ver != "" {
		return ver
	}
	wantOS, wantArch := parseAgentTargetPlatform(assetName)
	if isGoBin && wantOS == runtime.GOOS && wantArch == runtime.GOARCH {
		return detectAgentVersionExec(path)
	}
	return ""
}

func (s *Server) inspectHostedAgent(path, assetName string) (sum string, agentVer string, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", "", err
	}
	s.agentMetaMu.Lock()
	if s.agentMetaCache != nil {
		if c, ok := s.agentMetaCache[path]; ok && c.size == info.Size() && c.modNano == info.ModTime().UnixNano() {
			s.agentMetaMu.Unlock()
			return c.sha256, c.version, nil
		}
	}
	s.agentMetaMu.Unlock()

	sum, err = fileSHA256(path)
	if err != nil {
		return "", "", err
	}
	agentVer = detectHostedAgentVersion(path, assetName)

	s.agentMetaMu.Lock()
	if s.agentMetaCache == nil {
		s.agentMetaCache = make(map[string]cachedAgentMeta)
	}
	s.agentMetaCache[path] = cachedAgentMeta{
		size:    info.Size(),
		modNano: info.ModTime().UnixNano(),
		sha256:  sum,
		version: agentVer,
	}
	s.agentMetaMu.Unlock()
	return sum, agentVer, nil
}

func (s *Server) listHostedAgents() []hostedAgentInfo {
	out := make([]hostedAgentInfo, 0, len(allAgentTargets))
	if s.agentsDir == "" {
		return out
	}
	for _, name := range allAgentTargets {
		p := filepath.Join(s.agentsDir, name)
		info, err := os.Stat(p)
		if err != nil || info.IsDir() {
			continue
		}
		sum, ver, _ := s.inspectHostedAgent(p, name)
		out = append(out, hostedAgentInfo{
			Name:      name,
			Version:   ver,
			SizeBytes: info.Size(),
			SHA256:    sum,
			UpdatedAt: info.ModTime().Unix(),
		})
	}
	return out
}

func (s *Server) handleAdminUpdateInfo(w http.ResponseWriter, r *http.Request) {
	exePath, canUpdate, reason := canSelfUpdateExecutable()
	writeJSON(w, http.StatusOK, map[string]any{
		"current_version": version.Version,
		"agent_version":   version.AgentVersion,
		"commit":          version.Commit,
		"os":              runtime.GOOS,
		"arch":            runtime.GOARCH,
		"executable":      exePath,
		"can_self_update": canUpdate,
		"reason":          reason,
		"hosted_agents":   s.listHostedAgents(),
	})
}

func validateMirrorPrefix(raw string) (string, error) {
	return store.NormalizeGitHubMirror(raw)
}

func applyMirror(mirrorPrefix, rawURL string) string {
	if mirrorPrefix == "" {
		return rawURL
	}
	return mirrorPrefix + rawURL
}

type githubReleaseResp struct {
	TagName     string `json:"tag_name"`
	HTMLURL     string `json:"html_url"`
	PublishedAt string `json:"published_at"`
	Body        string `json:"body"`
	Assets      []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
		Size               int64  `json:"size"`
	} `json:"assets"`
}

func fetchLatestGitHubRelease(ctx context.Context) (*githubReleaseResp, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+defaultPharosGitHubRepo+"/releases/latest", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "pharos/"+version.Version)
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("无法连接 GitHub API: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub API 返回 HTTP %d", resp.StatusCode)
	}
	var rel githubReleaseResp
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return nil, fmt.Errorf("解析 Release 信息失败: %w", err)
	}
	return &rel, nil
}

func compareSemver(candidate, current string) bool {
	parse := func(v string) [3]int {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		if idx := strings.IndexAny(v, "-+"); idx >= 0 {
			v = v[:idx]
		}
		var out [3]int
		for i, p := range strings.Split(v, ".") {
			if i >= 3 {
				break
			}
			n, _ := strconv.Atoi(p)
			out[i] = n
		}
		return out
	}
	c := parse(candidate)
	cur := parse(current)
	for i := 0; i < 3; i++ {
		if c[i] != cur[i] {
			return c[i] > cur[i]
		}
	}
	return false
}

func (s *Server) handleAdminUpdateCheck(w http.ResponseWriter, r *http.Request) {
	rel, err := fetchLatestGitHubRelease(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	wantAsset := fmt.Sprintf("pharos-%s-%s", runtime.GOOS, runtime.GOARCH)
	assetAvailable := false
	checksumsAvailable := false
	agentVersionURL := ""
	availableAgents := make([]string, 0, len(allAgentTargets))
	for _, a := range rel.Assets {
		if a.Name == wantAsset {
			assetAvailable = true
		}
		if a.Name == "checksums.txt" {
			checksumsAvailable = true
		}
		if a.Name == "agent-version.txt" {
			agentVersionURL = a.BrowserDownloadURL
		}
		if isAllowedAgentTarget(a.Name) {
			availableAgents = append(availableAgents, a.Name)
		}
	}
	latestVer := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	latestAgentVer := latestVer
	if agentVersionURL != "" {
		mirrorPrefix := ""
		if cfg, err := s.store.GetSettings(r.Context()); err == nil {
			mirrorPrefix = cfg.GitHubMirror
		}
		if v := fetchRemoteAgentVersion(r.Context(), applyMirror(mirrorPrefix, agentVersionURL)); v != "" {
			latestAgentVer = v
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"current_version":       version.Version,
		"latest_version":        latestVer,
		"current_agent_version": version.AgentVersion,
		"latest_agent_version":  latestAgentVer,
		"agent_has_update":      compareSemver(latestAgentVer, version.AgentVersion),
		"tag_name":              rel.TagName,
		"has_update":            compareSemver(latestVer, version.Version),
		"release_url":           rel.HTMLURL,
		"published_at":          rel.PublishedAt,
		"notes":                 rel.Body,
		"asset_name":            wantAsset,
		"asset_available":       assetAvailable && checksumsAvailable,
		"available_agents":      availableAgents,
	})
}

func fetchRemoteAgentVersion(ctx context.Context, rawURL string) string {
	return fetchRemoteAgentVersionWithClient(ctx, &http.Client{Timeout: 8 * time.Second}, rawURL)
}

func fetchRemoteAgentVersionWithClient(ctx context.Context, client *http.Client, rawURL string) string {
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	rctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "pharos/"+version.Version)
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 128))
	if err != nil {
		return ""
	}
	v := strings.TrimPrefix(strings.TrimSpace(string(b)), "v")
	if v == "" || strings.ContainsAny(v, " \t\r\n") {
		return ""
	}
	return v
}

func parseChecksumsMap(r io.Reader) map[string]string {
	out := make(map[string]string)
	sc := bufio.NewScanner(io.LimitReader(r, 128<<10))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		sum := strings.ToLower(strings.TrimSpace(fields[0]))
		if len(sum) != 64 {
			continue
		}
		if _, err := hex.DecodeString(sum); err != nil {
			continue
		}
		name := strings.TrimPrefix(strings.TrimSpace(fields[1]), "*")
		out[name] = sum
	}
	return out
}

type downloadProgressFunc func(downloaded, total int64)

type progressWriter struct {
	total      int64
	downloaded int64
	lastSent   time.Time
	lastBytes  int64
	cb         downloadProgressFunc
}

func (pw *progressWriter) Write(p []byte) (int, error) {
	n := len(p)
	pw.downloaded += int64(n)
	if pw.cb != nil {
		now := time.Now()
		if pw.lastSent.IsZero() || now.Sub(pw.lastSent) >= 120*time.Millisecond || pw.downloaded-pw.lastBytes >= 256<<10 {
			pw.lastSent = now
			pw.lastBytes = pw.downloaded
			pw.cb(pw.downloaded, pw.total)
		}
	}
	return n, nil
}

func downloadVerifiedToTemp(ctx context.Context, client *http.Client, rawURL, expectedSHA, dir, pattern string, maxBytes int64) (string, string, error) {
	return downloadVerifiedToTempWithProgress(ctx, client, rawURL, expectedSHA, dir, pattern, maxBytes, nil)
}

func formatDownloadStatusError(statusCode int) error {
	switch statusCode {
	case http.StatusGatewayTimeout:
		return errors.New("HTTP 504 网关超时（镜像响应超时，建议切换其他镜像源或直连重试）")
	case http.StatusBadGateway:
		return errors.New("HTTP 502 网关错误（镜像节点异常，建议切换其他镜像源重试）")
	case http.StatusServiceUnavailable:
		return errors.New("HTTP 503 服务暂不可用（镜像节点过载，请稍后或切换镜像重试）")
	case http.StatusTooManyRequests:
		return errors.New("HTTP 429 请求过于频繁（当前镜像或 GitHub 触发限流，请切换镜像重试）")
	default:
		return fmt.Errorf("下载返回 HTTP %d", statusCode)
	}
}

func downloadVerifiedToTempWithProgress(ctx context.Context, client *http.Client, rawURL, expectedSHA, dir, pattern string, maxBytes int64, onProgress downloadProgressFunc) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", "pharos/"+version.Version)
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", formatDownloadStatusError(resp.StatusCode)
	}

	tmp, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", "", err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	h := sha256.New()
	totalBytes := resp.ContentLength
	if totalBytes < 0 {
		totalBytes = 0
	}
	pw := &progressWriter{total: totalBytes, cb: onProgress}
	n, err := io.Copy(io.MultiWriter(tmp, h, pw), io.LimitReader(resp.Body, maxBytes+1))
	closeErr := tmp.Close()
	if err != nil {
		return "", "", err
	}
	if closeErr != nil {
		return "", "", closeErr
	}
	if n == 0 || n > maxBytes {
		return "", "", fmt.Errorf("invalid binary size (%d bytes)", n)
	}
	if onProgress != nil {
		finalTotal := totalBytes
		if finalTotal == 0 {
			finalTotal = n
		}
		onProgress(n, finalTotal)
	}
	actual := hex.EncodeToString(h.Sum(nil))
	if expectedSHA != "" && !strings.EqualFold(actual, expectedSHA) {
		return "", "", fmt.Errorf("SHA-256 校验失败（期望 %s，实际 %s）", expectedSHA, actual)
	}
	cleanup = false
	return tmpPath, actual, nil
}

func verifyControllerBinary(ctx context.Context, binPath string) (string, error) {
	f, err := os.Open(binPath)
	if err != nil {
		return "", err
	}
	var magic [4]byte
	_, err = io.ReadFull(f, magic[:])
	_ = f.Close()
	if err != nil || !bytes.Equal(magic[:], []byte{0x7f, 'E', 'L', 'F'}) {
		return "", errors.New("上传或下载的文件不是有效的 Linux ELF 可执行文件")
	}
	if err := os.Chmod(binPath, 0o755); err != nil {
		return "", err
	}
	checkCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := exec.CommandContext(checkCtx, binPath, "version").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("新二进制自检失败（可能架构不匹配或文件损坏）: %w", err)
	}
	line := strings.TrimSpace(string(out))
	if !strings.HasPrefix(line, "pharos ") {
		return "", fmt.Errorf("该文件不是 Pharos 主控二进制（version 输出：%q）", line)
	}
	fields := strings.Fields(line)
	if len(fields) >= 2 {
		return strings.TrimPrefix(fields[1], "v"), nil
	}
	return line, nil
}

func copyFileMode(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

func atomicReplaceExecutable(exePath, newBinPath string) error {
	backupPath := exePath + ".prev"
	if err := copyFileMode(exePath, backupPath, 0o755); err != nil {
		return fmt.Errorf("备份旧版本二进制失败: %w", err)
	}
	if err := os.Chmod(newBinPath, 0o755); err != nil {
		return err
	}
	if err := os.Rename(newBinPath, exePath); err != nil {
		return fmt.Errorf("原子替换主控二进制失败: %w", err)
	}
	return nil
}

type controllerUpdateEvent struct {
	Type         string   `json:"type"`
	Stage        string   `json:"stage,omitempty"`
	Name         string   `json:"name,omitempty"`
	Index        int      `json:"index,omitempty"`
	Total        int      `json:"total,omitempty"`
	Downloaded   int64    `json:"downloaded,omitempty"`
	TotalBytes   int64    `json:"total_bytes,omitempty"`
	Percent      int      `json:"percent,omitempty"`
	OK           bool     `json:"ok,omitempty"`
	FromVersion  string   `json:"from_version,omitempty"`
	ToVersion    string   `json:"to_version,omitempty"`
	SyncedAgents []string `json:"synced_agents,omitempty"`
	Restarting   bool     `json:"restarting,omitempty"`
	Error        string   `json:"error,omitempty"`
}

func (s *Server) handleAdminUpdateFromGitHub(w http.ResponseWriter, r *http.Request) {
	exePath, canUpdate, reason := canSelfUpdateExecutable()
	if !canUpdate {
		writeError(w, http.StatusBadRequest, reason)
		return
	}
	var req struct {
		Mirror     *string `json:"mirror"`
		SyncAgents bool    `json:"sync_agents"`
		Force      bool    `json:"force"`
	}
	_ = decodeJSON(r, &req)
	rawMirror := ""
	if req.Mirror != nil {
		rawMirror = *req.Mirror
	} else if cfg, err := s.store.GetSettings(r.Context()); err == nil {
		rawMirror = cfg.GitHubMirror
	}
	mirrorPrefix, err := validateMirrorPrefix(rawMirror)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if !selfUpdateInProgress.CompareAndSwap(false, true) {
		writeError(w, http.StatusConflict, "已有更新任务正在进行中，请稍候")
		return
	}
	defer selfUpdateInProgress.Store(false)

	wantStream := r.URL.Query().Get("stream") == "1" || strings.Contains(r.Header.Get("Accept"), "application/x-ndjson")
	var flusher http.Flusher
	var emitMu sync.Mutex
	if wantStream {
		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			flusher = f
			flusher.Flush()
		}
	}
	emit := func(ev controllerUpdateEvent) {
		if !wantStream {
			return
		}
		emitMu.Lock()
		defer emitMu.Unlock()
		b, err := json.Marshal(ev)
		if err != nil {
			return
		}
		_, _ = w.Write(append(b, '\n'))
		if flusher != nil {
			flusher.Flush()
		}
	}
	fail := func(code int, msg string) {
		if wantStream {
			emit(controllerUpdateEvent{Type: "error", Error: msg})
			return
		}
		writeError(w, code, msg)
	}

	relBase := "https://github.com/" + defaultPharosGitHubRepo + "/releases/latest/download"
	client := &http.Client{Timeout: 180 * time.Second}

	emit(controllerUpdateEvent{Type: "stage", Stage: "checksums"})
	// Fetch checksums.txt (via mirror if specified)
	csReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, applyMirror(mirrorPrefix, relBase+"/checksums.txt"), nil)
	if err != nil {
		fail(http.StatusInternalServerError, err.Error())
		return
	}
	csReq.Header.Set("User-Agent", "pharos/"+version.Version)
	csResp, err := client.Do(csReq)
	if err != nil {
		fail(http.StatusBadGateway, fmt.Sprintf("下载 checksums.txt 失败: %v", err))
		return
	}
	checksums := parseChecksumsMap(csResp.Body)
	_ = csResp.Body.Close()
	if csResp.StatusCode != http.StatusOK || len(checksums) == 0 {
		if csResp.StatusCode != http.StatusOK {
			fail(http.StatusBadGateway, fmt.Sprintf("获取校验清单失败：%v", formatDownloadStatusError(csResp.StatusCode)))
		} else {
			fail(http.StatusBadGateway, "无法获取有效的 Release checksums.txt")
		}
		return
	}

	assetName := fmt.Sprintf("pharos-linux-%s", runtime.GOARCH)
	wantSHA := checksums[assetName]
	if wantSHA == "" {
		fail(http.StatusBadGateway, fmt.Sprintf("checksums.txt 中未找到 %s", assetName))
		return
	}

	emit(controllerUpdateEvent{Type: "progress", Stage: "downloading", Name: assetName, Percent: 0})
	exeDir := filepath.Dir(exePath)
	tmpPath, _, err := downloadVerifiedToTempWithProgress(
		r.Context(),
		client,
		applyMirror(mirrorPrefix, relBase+"/"+assetName),
		wantSHA,
		exeDir,
		".pharos-update-*",
		maxControllerUploadSize,
		func(downloaded, total int64) {
			pct := 0
			if total > 0 {
				pct = int(min(100, downloaded*100/total))
			}
			emit(controllerUpdateEvent{
				Type:       "progress",
				Stage:      "downloading",
				Name:       assetName,
				Downloaded: downloaded,
				TotalBytes: total,
				Percent:    pct,
			})
		},
	)
	if err != nil {
		fail(http.StatusBadGateway, fmt.Sprintf("下载主控二进制失败: %v", err))
		return
	}
	defer func() {
		if tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
	}()

	emit(controllerUpdateEvent{Type: "stage", Stage: "verifying", Name: assetName, Percent: 100})
	detectedVer, err := verifyControllerBinary(r.Context(), tmpPath)
	if err != nil {
		fail(http.StatusBadRequest, err.Error())
		return
	}
	if !req.Force && !compareSemver(detectedVer, version.Version) {
		fail(http.StatusBadRequest, fmt.Sprintf("当前已是最新版本 v%s（远端 v%s）", version.Version, detectedVer))
		return
	}

	// Optionally sync already-hosted agent binaries before restarting, skipping altogether
	// when the release's AgentVersion has not advanced past the hosted binaries' version.
	syncedAgents := make([]string, 0, len(allAgentTargets))
	if req.SyncAgents && s.agentsDir != "" {
		hosted := s.listHostedAgents()
		if len(hosted) > 0 {
			hostedMap := make(map[string]hostedAgentInfo, len(hosted))
			for _, h := range hosted {
				if isAllowedAgentTarget(h.Name) {
					hostedMap[h.Name] = h
				}
			}
			releaseAgentVer := extractEmbeddedAgentVersion(tmpPath)
			if releaseAgentVer == "" {
				releaseAgentVer = fetchRemoteAgentVersionWithClient(
					r.Context(),
					client,
					applyMirror(mirrorPrefix, relBase+"/agent-version.txt"),
				)
			}
			pendingAgents := make([]string, 0, len(hostedMap))
			for _, agName := range allAgentTargets {
				cur, ok := hostedMap[agName]
				if !ok {
					continue
				}
				agSHA := checksums[agName]
				if agSHA == "" {
					continue
				}
				if shouldSkipHostedAgentSync(cur.SHA256, agSHA, cur.Version, releaseAgentVer) {
					continue
				}
				pendingAgents = append(pendingAgents, agName)
			}
			for idx, agName := range pendingAgents {
				agSHA := checksums[agName]
				dest := filepath.Join(s.agentsDir, agName)
				emit(controllerUpdateEvent{
					Type:    "progress",
					Stage:   "syncing_agent",
					Name:    agName,
					Index:   idx + 1,
					Total:   len(pendingAgents),
					Percent: 0,
				})
				agTmp, _, err := downloadVerifiedToTempWithProgress(
					r.Context(),
					client,
					applyMirror(mirrorPrefix, relBase+"/"+agName),
					agSHA,
					s.agentsDir,
					".agent-sync-*",
					maxAgentUploadSize,
					func(downloaded, total int64) {
						pct := 0
						if total > 0 {
							pct = int(min(100, downloaded*100/total))
						}
						emit(controllerUpdateEvent{
							Type:       "progress",
							Stage:      "syncing_agent",
							Name:       agName,
							Index:      idx + 1,
							Total:      len(pendingAgents),
							Downloaded: downloaded,
							TotalBytes: total,
							Percent:    pct,
						})
					},
				)
				if err != nil {
					continue
				}
				if err := os.Chmod(agTmp, 0o755); err == nil {
					if err := os.Rename(agTmp, dest); err == nil {
						s.agentMetaMu.Lock()
						delete(s.agentMetaCache, dest)
						s.agentMetaMu.Unlock()
						syncedAgents = append(syncedAgents, agName)
						continue
					}
				}
				_ = os.Remove(agTmp)
			}
		}
	}

	emit(controllerUpdateEvent{Type: "stage", Stage: "applying", Name: assetName, Percent: 100})
	if err := atomicReplaceExecutable(exePath, tmpPath); err != nil {
		fail(http.StatusInternalServerError, err.Error())
		return
	}
	tmpPath = "" // renamed successfully

	s.logger.Info("controller binary updated from GitHub, scheduling graceful restart",
		"from", version.Version, "to", detectedVer, "synced_agents", syncedAgents)

	if wantStream {
		emit(controllerUpdateEvent{
			Type:         "done",
			OK:           true,
			FromVersion:  version.Version,
			ToVersion:    detectedVer,
			SyncedAgents: syncedAgents,
			Restarting:   true,
		})
	} else {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"from_version":  version.Version,
			"to_version":    detectedVer,
			"synced_agents": syncedAgents,
			"restarting":    true,
		})
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}
	go func() {
		time.Sleep(450 * time.Millisecond)
		s.triggerSelfRestart()
	}()
}

func (s *Server) handleAdminUpdateUpload(w http.ResponseWriter, r *http.Request) {
	exePath, canUpdate, reason := canSelfUpdateExecutable()
	if !canUpdate {
		writeError(w, http.StatusBadRequest, reason)
		return
	}
	if !selfUpdateInProgress.CompareAndSwap(false, true) {
		writeError(w, http.StatusConflict, "已有更新任务正在进行中，请稍候")
		return
	}
	defer selfUpdateInProgress.Store(false)

	r.Body = http.MaxBytesReader(w, r.Body, maxControllerUploadSize)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "解析上传文件失败（最大支持 128 MB）")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "请选择主控二进制文件")
		return
	}
	defer file.Close()

	exeDir := filepath.Dir(exePath)
	tmp, err := os.CreateTemp(exeDir, ".pharos-upload-*")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "无法创建临时文件")
		return
	}
	tmpPath := tmp.Name()
	defer func() {
		if tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmp, file); err != nil {
		_ = tmp.Close()
		writeError(w, http.StatusInternalServerError, "写入上传文件失败")
		return
	}
	if err := tmp.Close(); err != nil {
		writeError(w, http.StatusInternalServerError, "保存上传文件失败")
		return
	}

	detectedVer, err := verifyControllerBinary(r.Context(), tmpPath)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := atomicReplaceExecutable(exePath, tmpPath); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	tmpPath = ""

	s.logger.Info("controller binary updated via upload, scheduling graceful restart",
		"from", version.Version, "to", detectedVer)

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"from_version": version.Version,
		"to_version":   detectedVer,
		"restarting":   true,
	})
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	go func() {
		time.Sleep(450 * time.Millisecond)
		s.triggerSelfRestart()
	}()
}

func validateAgentMagic(name string, head []byte) error {
	if len(head) < 4 {
		return errors.New("文件过小，不是有效的二进制文件")
	}
	switch {
	case strings.HasPrefix(name, "pharos-agent-linux-"):
		if !bytes.Equal(head[:4], []byte{0x7f, 'E', 'L', 'F'}) {
			return errors.New("Linux Agent 必须是有效的 ELF 二进制文件")
		}
	case strings.HasPrefix(name, "pharos-agent-windows-"):
		if head[0] != 'M' || head[1] != 'Z' {
			return errors.New("Windows Agent 必须是有效的 PE (.exe) 二进制文件")
		}
	case strings.HasPrefix(name, "pharos-agent-darwin-"):
		macho := bytes.Equal(head[:4], []byte{0xcf, 0xfa, 0xed, 0xfe}) ||
			bytes.Equal(head[:4], []byte{0xce, 0xfa, 0xed, 0xfe}) ||
			bytes.Equal(head[:4], []byte{0xfe, 0xed, 0xfa, 0xcf}) ||
			bytes.Equal(head[:4], []byte{0xca, 0xfe, 0xba, 0xbe})
		if !macho {
			return errors.New("macOS Agent 必须是有效的 Mach-O 二进制文件")
		}
	}
	return nil
}

func (s *Server) handleAdminUploadAgentBinary(w http.ResponseWriter, r *http.Request) {
	if s.agentsDir == "" {
		writeError(w, http.StatusBadRequest, "主控未配置 Agent 托管目录")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAgentUploadSize)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "解析上传文件失败（最大支持 64 MB）")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "请选择 Agent 二进制文件")
		return
	}
	defer file.Close()

	targetName := strings.TrimSpace(r.FormValue("name"))
	if targetName == "" && header != nil {
		targetName = filepath.Base(header.Filename)
	}
	if !isAllowedAgentTarget(targetName) {
		writeError(w, http.StatusBadRequest, "目标文件名不受支持，请选择对应平台与架构")
		return
	}

	if err := os.MkdirAll(s.agentsDir, 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, "无法创建 agents 目录")
		return
	}
	tmp, err := os.CreateTemp(s.agentsDir, ".agent-upload-*")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "无法创建临时文件")
		return
	}
	tmpPath := tmp.Name()
	defer func() {
		if tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
	}()

	h := sha256.New()
	var headBuf bytes.Buffer
	mw := io.MultiWriter(tmp, h)
	n, err := io.Copy(mw, io.TeeReader(file, &limitedWriter{w: &headBuf, rem: 8}))
	closeErr := tmp.Close()
	if err != nil || closeErr != nil || n == 0 {
		writeError(w, http.StatusInternalServerError, "保存 Agent 二进制失败")
		return
	}
	if err := validateAgentMagic(targetName, headBuf.Bytes()); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	detectedVer, isGoBin, err := inspectGoAgentBuildInfo(tmpPath, targetName)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, "设置文件权限失败")
		return
	}
	if detectedVer == "" && isGoBin {
		wantOS, wantArch := parseAgentTargetPlatform(targetName)
		if wantOS == runtime.GOOS && wantArch == runtime.GOARCH {
			detectedVer = detectAgentVersionExec(tmpPath)
		}
	}
	dest := filepath.Join(s.agentsDir, targetName)
	if err := os.Rename(tmpPath, dest); err != nil {
		writeError(w, http.StatusInternalServerError, "写入 Agent 目录失败")
		return
	}
	tmpPath = ""

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"name":          targetName,
		"version":       detectedVer,
		"size_bytes":    n,
		"sha256":        hex.EncodeToString(h.Sum(nil)),
		"hosted_agents": s.listHostedAgents(),
	})
}

type agentSyncFailure struct {
	Name  string `json:"name"`
	Error string `json:"error"`
}

type agentSyncEvent struct {
	Type         string             `json:"type"`
	Stage        string             `json:"stage,omitempty"`
	Name         string             `json:"name,omitempty"`
	Index        int                `json:"index,omitempty"`
	Total        int                `json:"total,omitempty"`
	Downloaded   int64              `json:"downloaded,omitempty"`
	TotalBytes   int64              `json:"total_bytes,omitempty"`
	Percent      int                `json:"percent,omitempty"`
	OK           bool               `json:"ok,omitempty"`
	Skipped      bool               `json:"skipped,omitempty"`
	Error        string             `json:"error,omitempty"`
	Targets      []string           `json:"targets,omitempty"`
	Synced       []string           `json:"synced,omitempty"`
	SkippedList  []string           `json:"skipped_list,omitempty"`
	Failed       []agentSyncFailure `json:"failed,omitempty"`
	HostedAgents []hostedAgentInfo  `json:"hosted_agents,omitempty"`
}

func validateReleaseVersionTag(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" || strings.EqualFold(v, "latest") {
		return "latest", nil
	}
	v = strings.TrimPrefix(v, "v")
	parts := strings.Split(v, ".")
	if len(parts) < 3 {
		return "", errors.New("版本号格式不合法（例如 0.1.5 或 latest）")
	}
	for i := 0; i < 3; i++ {
		seg := parts[i]
		if i == 2 {
			if idx := strings.IndexAny(seg, "-+"); idx >= 0 {
				seg = seg[:idx]
			}
		}
		if seg == "" {
			return "", errors.New("版本号格式不合法")
		}
		if _, err := strconv.Atoi(seg); err != nil {
			return "", errors.New("版本号格式不合法")
		}
	}
	for _, r := range v {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '.' || r == '-' || r == '_') {
			return "", errors.New("版本号包含非法字符")
		}
	}
	return "v" + v, nil
}

func (s *Server) syncAgentTargetsFromBase(ctx context.Context, client *http.Client, relBase, mirrorPrefix string, targets []string) (synced []string, failed []agentSyncFailure, err error) {
	synced, _, failed, err = s.syncAgentTargetsFromBaseWithProgress(ctx, client, relBase, mirrorPrefix, targets, false, nil)
	return synced, failed, err
}

func (s *Server) syncAgentTargetsFromBaseWithProgress(ctx context.Context, client *http.Client, relBase, mirrorPrefix string, targets []string, skipUnchanged bool, onEvent func(agentSyncEvent)) (synced []string, skipped []string, failed []agentSyncFailure, err error) {
	emit := func(ev agentSyncEvent) {
		if onEvent != nil {
			onEvent(ev)
		}
	}
	totalTargets := len(targets)
	emit(agentSyncEvent{Type: "start", Total: totalTargets, Targets: targets})

	if err := os.MkdirAll(s.agentsDir, 0o755); err != nil {
		return nil, nil, nil, fmt.Errorf("无法创建 agents 目录: %w", err)
	}
	emit(agentSyncEvent{Type: "checksums", Stage: "fetching", Total: totalTargets})
	csReq, err := http.NewRequestWithContext(ctx, http.MethodGet, applyMirror(mirrorPrefix, relBase+"/checksums.txt"), nil)
	if err != nil {
		return nil, nil, nil, err
	}
	csReq.Header.Set("User-Agent", "pharos/"+version.Version)
	csResp, err := client.Do(csReq)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("下载 checksums.txt 失败: %w", err)
	}
	checksums := parseChecksumsMap(csResp.Body)
	_ = csResp.Body.Close()
	if csResp.StatusCode != http.StatusOK || len(checksums) == 0 {
		return nil, nil, nil, fmt.Errorf("无法获取有效的 Release checksums.txt（HTTP %d）", csResp.StatusCode)
	}
	emit(agentSyncEvent{Type: "checksums", Stage: "ready", Total: totalTargets})

	remoteAgentVer := ""
	if skipUnchanged {
		remoteAgentVer = fetchRemoteAgentVersionWithClient(ctx, client, applyMirror(mirrorPrefix, relBase+"/agent-version.txt"))
	}

	synced = make([]string, 0, len(targets))
	skipped = make([]string, 0)
	failed = make([]agentSyncFailure, 0)

	for i, name := range targets {
		idx := i + 1
		wantSHA := checksums[name]
		if wantSHA == "" {
			emit(agentSyncEvent{Type: "file_start", Name: name, Index: idx, Total: totalTargets})
			errMsg := "checksums.txt 中未包含该架构"
			failed = append(failed, agentSyncFailure{Name: name, Error: errMsg})
			emit(agentSyncEvent{Type: "file_done", Name: name, Index: idx, Total: totalTargets, OK: false, Error: errMsg})
			continue
		}
		dest := filepath.Join(s.agentsDir, name)
		if skipUnchanged {
			if curSHA, curVer, ierr := s.inspectHostedAgent(dest, name); ierr == nil && shouldSkipHostedAgentSync(curSHA, wantSHA, curVer, remoteAgentVer) {
				skipped = append(skipped, name)
				emit(agentSyncEvent{
					Type:    "file_done",
					Name:    name,
					Index:   idx,
					Total:   totalTargets,
					Percent: 100,
					OK:      true,
					Skipped: true,
				})
				continue
			}
		}
		emit(agentSyncEvent{Type: "file_start", Name: name, Index: idx, Total: totalTargets})
		tmpPath, _, derr := downloadVerifiedToTempWithProgress(
			ctx,
			client,
			applyMirror(mirrorPrefix, relBase+"/"+name),
			wantSHA,
			s.agentsDir,
			".agent-sync-*",
			maxAgentUploadSize,
			func(downloaded, totalBytes int64) {
				pct := 0
				if totalBytes > 0 {
					pct = int(downloaded * 100 / totalBytes)
					if pct > 100 {
						pct = 100
					}
				}
				emit(agentSyncEvent{
					Type:       "file_progress",
					Name:       name,
					Index:      idx,
					Total:      totalTargets,
					Downloaded: downloaded,
					TotalBytes: totalBytes,
					Percent:    pct,
				})
			},
		)
		if derr != nil {
			failed = append(failed, agentSyncFailure{Name: name, Error: derr.Error()})
			emit(agentSyncEvent{Type: "file_done", Name: name, Index: idx, Total: totalTargets, OK: false, Error: derr.Error()})
			continue
		}

		emit(agentSyncEvent{Type: "file_verifying", Name: name, Index: idx, Total: totalTargets, Percent: 100})

		// Verify platform binary magic & Go buildinfo before atomically installing.
		head := make([]byte, 8)
		f, ferr := os.Open(tmpPath)
		if ferr != nil {
			_ = os.Remove(tmpPath)
			failed = append(failed, agentSyncFailure{Name: name, Error: ferr.Error()})
			emit(agentSyncEvent{Type: "file_done", Name: name, Index: idx, Total: totalTargets, OK: false, Error: ferr.Error()})
			continue
		}
		hn, _ := io.ReadFull(f, head)
		_ = f.Close()
		if merr := validateAgentMagic(name, head[:hn]); merr != nil {
			_ = os.Remove(tmpPath)
			failed = append(failed, agentSyncFailure{Name: name, Error: merr.Error()})
			emit(agentSyncEvent{Type: "file_done", Name: name, Index: idx, Total: totalTargets, OK: false, Error: merr.Error()})
			continue
		}
		if _, _, berr := inspectGoAgentBuildInfo(tmpPath, name); berr != nil {
			_ = os.Remove(tmpPath)
			failed = append(failed, agentSyncFailure{Name: name, Error: berr.Error()})
			emit(agentSyncEvent{Type: "file_done", Name: name, Index: idx, Total: totalTargets, OK: false, Error: berr.Error()})
			continue
		}
		if cerr := os.Chmod(tmpPath, 0o755); cerr != nil {
			_ = os.Remove(tmpPath)
			failed = append(failed, agentSyncFailure{Name: name, Error: cerr.Error()})
			emit(agentSyncEvent{Type: "file_done", Name: name, Index: idx, Total: totalTargets, OK: false, Error: cerr.Error()})
			continue
		}
		if rerr := os.Rename(tmpPath, dest); rerr != nil {
			_ = os.Remove(tmpPath)
			failed = append(failed, agentSyncFailure{Name: name, Error: rerr.Error()})
			emit(agentSyncEvent{Type: "file_done", Name: name, Index: idx, Total: totalTargets, OK: false, Error: rerr.Error()})
			continue
		}
		s.agentMetaMu.Lock()
		delete(s.agentMetaCache, dest)
		s.agentMetaMu.Unlock()
		synced = append(synced, name)
		emit(agentSyncEvent{
			Type:         "file_done",
			Name:         name,
			Index:        idx,
			Total:        totalTargets,
			Percent:      100,
			OK:           true,
			HostedAgents: s.listHostedAgents(),
		})
	}
	return synced, skipped, failed, nil
}

func (s *Server) handleAdminSyncAgents(w http.ResponseWriter, r *http.Request) {
	if s.agentsDir == "" {
		writeError(w, http.StatusBadRequest, "主控未配置 Agent 托管目录")
		return
	}
	var req struct {
		Targets []string `json:"targets"`
		Mirror  *string  `json:"mirror"`
		Version string   `json:"version"`
		Force   bool     `json:"force"`
	}
	_ = decodeJSON(r, &req)

	rawMirror := ""
	if req.Mirror != nil {
		rawMirror = *req.Mirror
	} else if cfg, err := s.store.GetSettings(r.Context()); err == nil {
		rawMirror = cfg.GitHubMirror
	}
	mirrorPrefix, err := validateMirrorPrefix(rawMirror)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	verTag, err := validateReleaseVersionTag(req.Version)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var targets []string
	if len(req.Targets) == 0 {
		targets = append([]string(nil), allAgentTargets...)
	} else {
		seen := make(map[string]bool, len(req.Targets))
		for _, t := range req.Targets {
			t = strings.TrimSpace(t)
			if !isAllowedAgentTarget(t) {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("不支持的子节点文件名：%s", t))
				return
			}
			if !seen[t] {
				seen[t] = true
				targets = append(targets, t)
			}
		}
	}

	if !agentSyncInProgress.CompareAndSwap(false, true) {
		writeError(w, http.StatusConflict, "已有子节点二进制拉取任务正在进行，请稍候")
		return
	}
	defer agentSyncInProgress.Store(false)

	relBase := "https://github.com/" + defaultPharosGitHubRepo + "/releases/latest/download"
	if verTag != "latest" {
		relBase = "https://github.com/" + defaultPharosGitHubRepo + "/releases/download/" + verTag
	}
	client := &http.Client{Timeout: 240 * time.Second}
	skipUnchanged := !req.Force && len(targets) > 1
	streamMode := r.URL.Query().Get("stream") == "1" || strings.Contains(r.Header.Get("Accept"), "application/x-ndjson")

	if streamMode {
		rc := http.NewResponseController(w)
		_ = rc.SetWriteDeadline(time.Now().Add(5 * time.Minute))
		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)

		writeEvent := func(ev agentSyncEvent) {
			b, merr := json.Marshal(ev)
			if merr != nil {
				return
			}
			_, _ = w.Write(append(b, '\n'))
			_ = rc.Flush()
		}

		synced, skipped, failed, err := s.syncAgentTargetsFromBaseWithProgress(r.Context(), client, relBase, mirrorPrefix, targets, skipUnchanged, writeEvent)
		if err != nil {
			writeEvent(agentSyncEvent{Type: "error", Error: err.Error()})
			return
		}
		if len(synced) == 0 && len(skipped) == 0 && len(failed) > 0 {
			writeEvent(agentSyncEvent{
				Type:         "error",
				Error:        fmt.Sprintf("拉取失败：%s (%s)", failed[0].Name, failed[0].Error),
				Synced:       synced,
				SkippedList:  skipped,
				Failed:       failed,
				HostedAgents: s.listHostedAgents(),
			})
			return
		}
		writeEvent(agentSyncEvent{
			Type:         "done",
			OK:           true,
			Synced:       synced,
			SkippedList:  skipped,
			Failed:       failed,
			HostedAgents: s.listHostedAgents(),
		})
		return
	}

	synced, skipped, failed, err := s.syncAgentTargetsFromBaseWithProgress(r.Context(), client, relBase, mirrorPrefix, targets, skipUnchanged, nil)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if len(synced) == 0 && len(skipped) == 0 && len(failed) > 0 {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("拉取失败：%s (%s)", failed[0].Name, failed[0].Error))
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"synced":        synced,
		"skipped":       skipped,
		"failed":        failed,
		"hosted_agents": s.listHostedAgents(),
	})
}

func (s *Server) handleAdminDeleteAgentBinary(w http.ResponseWriter, r *http.Request) {
	if s.agentsDir == "" {
		writeError(w, http.StatusBadRequest, "主控未配置 Agent 托管目录")
		return
	}
	name := strings.TrimSpace(r.PathValue("name"))
	if !isAllowedAgentTarget(name) {
		writeError(w, http.StatusBadRequest, "不支持的子节点文件名")
		return
	}
	dest := filepath.Join(s.agentsDir, name)
	if err := os.Remove(dest); errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "未找到该托管子节点文件")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "删除托管子节点文件失败")
		return
	}
	s.agentMetaMu.Lock()
	delete(s.agentMetaCache, dest)
	s.agentMetaMu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"name":          name,
		"hosted_agents": s.listHostedAgents(),
	})
}

type limitedWriter struct {
	w   io.Writer
	rem int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	if l.rem <= 0 {
		return len(p), nil
	}
	n := len(p)
	if n > l.rem {
		n = l.rem
	}
	if _, err := l.w.Write(p[:n]); err != nil {
		return 0, err
	}
	l.rem -= n
	return len(p), nil
}
