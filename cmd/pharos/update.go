package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/xiaoxura/pharos/internal/store"
	"github.com/xiaoxura/pharos/internal/version"
)

const defaultControllerGitHubRepo = "xiaoxura/pharos"

var defaultControllerMirrors = []string{
	"https://gh-proxy.org/",
	"https://gh-proxy.com/",
	"https://hk.gh-proxy.org/",
	"https://cdn.gh-proxy.org/",
	"https://edgeone.gh-proxy.org/",
	"https://v6.gh-proxy.org/",
	"https://tvv.tw/",
	"https://git.yylx.win/",
	"https://gh.dpik.top/",
	"https://wget.la/",
	"https://ghfile.geekertao.top/",
	"https://gh.nxnow.top/",
}

func runControllerUpdate(args []string) error {
	fs := flag.NewFlagSet("pharos update", flag.ContinueOnError)
	mirrorFlag := fs.String("mirror", "auto", "GitHub mirror prefix: auto | none | https://...")
	verFlag := fs.String("version", "latest", "target release version (e.g. v0.1.9 or latest)")
	force := fs.Bool("force", false, "reinstall even if already at target version")
	noRestart := fs.Bool("no-restart", false, "replace binary without restarting pharos.service")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if runtime.GOOS != "linux" {
		return fmt.Errorf("pharos update is currently supported on Linux only (detected %s)", runtime.GOOS)
	}

	var candidates []string
	mRaw := strings.TrimSpace(*mirrorFlag)
	switch strings.ToLower(mRaw) {
	case "", "auto":
		candidates = append([]string{""}, defaultControllerMirrors...)
	case "none", "direct":
		candidates = []string{""}
	default:
		norm, err := store.NormalizeGitHubMirror(mRaw)
		if err != nil {
			return err
		}
		candidates = []string{norm}
	}

	relBase := fmt.Sprintf("https://github.com/%s/releases/latest/download", defaultControllerGitHubRepo)
	vRaw := strings.TrimSpace(*verFlag)
	if vRaw != "" && !strings.EqualFold(vRaw, "latest") {
		if !strings.HasPrefix(vRaw, "v") {
			vRaw = "v" + vRaw
		}
		relBase = fmt.Sprintf("https://github.com/%s/releases/download/%s", defaultControllerGitHubRepo, vRaw)
	}

	assetName := fmt.Sprintf("pharos-linux-%s", runtime.GOARCH)
	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolved
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	fmt.Printf("Current pharos controller version: v%s (%s/%s)\n", version.Version, runtime.GOOS, runtime.GOARCH)
	fmt.Println("Fetching release checksums.txt...")

	csClient := &http.Client{Timeout: 20 * time.Second}
	var wantSHA, activeMirror string
	for _, prefix := range candidates {
		csURL := prefix + relBase + "/checksums.txt"
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, csURL, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "pharos/"+version.Version)
		resp, err := csClient.Do(req)
		if err != nil {
			continue
		}
		if resp.StatusCode == http.StatusOK {
			wantSHA = lookupChecksumInReader(resp.Body, assetName)
		}
		_ = resp.Body.Close()
		if wantSHA != "" {
			activeMirror = prefix
			if prefix != "" {
				fmt.Printf("Using GitHub mirror: %s\n", prefix)
			}
			break
		}
	}
	if wantSHA == "" {
		return fmt.Errorf("failed to fetch checksums.txt for %s (try --mirror https://gh-proxy.org/)", assetName)
	}

	binURL := activeMirror + relBase + "/" + assetName
	fmt.Printf("Downloading %s:\n  %s\n", assetName, binURL)

	dlClient := &http.Client{Timeout: 5 * time.Minute}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, binURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "pharos/"+version.Version)
	resp, err := dlClient.Do(req)
	if err != nil {
		return fmt.Errorf("download binary: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download binary: HTTP %d", resp.StatusCode)
	}

	tmp, err := os.CreateTemp(filepath.Dir(exePath), ".pharos-cli-update-*")
	if err != nil {
		return fmt.Errorf("create temp file (do you need sudo?): %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	h := sha256.New()
	pw := &ctrlProgressWriter{total: resp.ContentLength}
	_, err = io.Copy(io.MultiWriter(tmp, h, pw), io.LimitReader(resp.Body, 128<<20))
	pw.render()
	fmt.Println()
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("save binary: %w", err)
	}

	actualSHA := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(actualSHA, wantSHA) {
		return fmt.Errorf("SHA-256 mismatch: expected %s, got %s", wantSHA, actualSHA)
	}

	header := make([]byte, 4)
	f, err := os.Open(tmpPath)
	if err != nil {
		return err
	}
	_, err = io.ReadFull(f, header)
	_ = f.Close()
	if err != nil || !bytes.Equal(header, []byte{0x7f, 'E', 'L', 'F'}) {
		return errors.New("downloaded file is not a valid Linux ELF binary")
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		return err
	}

	out, err := exec.CommandContext(ctx, tmpPath, "version").CombinedOutput()
	if err != nil {
		return fmt.Errorf("new binary self-check failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	line := strings.TrimSpace(string(out))
	fields := strings.Fields(line)
	if len(fields) < 2 || fields[0] != "pharos" {
		return fmt.Errorf("unexpected version output: %q", line)
	}
	detectedVer := strings.TrimPrefix(fields[1], "v")
	if !*force && detectedVer == strings.TrimPrefix(version.Version, "v") {
		fmt.Printf("Already at v%s. Pass --force to reinstall.\n", detectedVer)
		return nil
	}

	// Backup previous binary and atomically replace
	backupPath := exePath + ".prev"
	if in, err := os.Open(exePath); err == nil {
		if bk, berr := os.OpenFile(backupPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755); berr == nil {
			_, _ = io.Copy(bk, in)
			_ = bk.Close()
		}
		_ = in.Close()
	}
	if err := os.Rename(tmpPath, exePath); err != nil {
		return fmt.Errorf("replace binary: %w", err)
	}
	cleanup = false
	fmt.Printf("Updated pharos controller: v%s -> v%s (%s)\n", version.Version, detectedVer, exePath)

	if !*noRestart {
		if _, err := exec.LookPath("systemctl"); err == nil {
			if exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", "pharos").Run() == nil {
				fmt.Println("Restarting pharos.service...")
				if rerr := exec.CommandContext(ctx, "systemctl", "restart", "pharos").Run(); rerr != nil {
					return fmt.Errorf("binary updated, but failed to restart pharos.service: %w", rerr)
				}
				fmt.Println("pharos.service restarted.")
			}
		}
	}
	return nil
}

func lookupChecksumInReader(r io.Reader, asset string) string {
	sc := bufio.NewScanner(io.LimitReader(r, 128<<10))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		sum := strings.ToLower(strings.TrimSpace(fields[0]))
		name := strings.TrimPrefix(strings.TrimSpace(fields[1]), "*")
		if name == asset && len(sum) == 64 {
			if _, err := hex.DecodeString(sum); err == nil {
				return sum
			}
		}
	}
	return ""
}

type ctrlProgressWriter struct {
	total      int64
	downloaded int64
	lastPrint  time.Time
}

func (p *ctrlProgressWriter) Write(b []byte) (int, error) {
	n := len(b)
	p.downloaded += int64(n)
	if p.lastPrint.IsZero() || time.Since(p.lastPrint) >= 120*time.Millisecond {
		p.lastPrint = time.Now()
		p.render()
	}
	return n, nil
}

func (p *ctrlProgressWriter) render() {
	if p.total > 0 {
		pct := int(p.downloaded * 100 / p.total)
		if pct > 100 {
			pct = 100
		}
		filled := pct / 5
		bar := strings.Repeat("#", filled) + strings.Repeat("-", 20-filled)
		fmt.Printf("\r  [%s] %3d%%  %.2f / %.2f MB", bar, pct, float64(p.downloaded)/(1<<20), float64(p.total)/(1<<20))
	} else {
		fmt.Printf("\r  Downloading... %.2f MB", float64(p.downloaded)/(1<<20))
	}
}
