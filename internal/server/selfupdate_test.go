package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xiaoxura/pharos/internal/store"
)

func TestValidateMirrorPrefix(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", "", false},
		{"   ", "", false},
		{"https://gh-proxy.com", "https://gh-proxy.com/", false},
		{"https://gh-proxy.com/", "https://gh-proxy.com/", false},
		{"https://mirror.example.com/gh", "https://mirror.example.com/gh/", false},
		{"http://gh-proxy.com/", "", true},
		{"https://localhost/", "", true},
		{"https://foo.local/", "", true},
		{"https://user:pass@gh-proxy.com/", "", true},
		{"https://gh-proxy.com/?a=1", "", true},
		{"not-a-url", "", true},
	}
	for _, tc := range cases {
		got, err := validateMirrorPrefix(tc.in)
		if (err != nil) != tc.wantErr {
			t.Errorf("validateMirrorPrefix(%q): err=%v, wantErr=%v", tc.in, err, tc.wantErr)
			continue
		}
		if !tc.wantErr && got != tc.want {
			t.Errorf("validateMirrorPrefix(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		cand string
		cur  string
		want bool
	}{
		{"0.1.2", "0.1.1", true},
		{"v0.2.0", "0.1.9", true},
		{"1.0.0", "0.9.9", true},
		{"0.1.1", "0.1.1", false},
		{"v0.1.1", "0.1.1", false},
		{"0.1.0", "0.1.1", false},
		{"0.1.2-rc1", "0.1.1", true},
	}
	for _, tc := range cases {
		if got := compareSemver(tc.cand, tc.cur); got != tc.want {
			t.Errorf("compareSemver(%q, %q) = %v, want %v", tc.cand, tc.cur, got, tc.want)
		}
	}
}

func TestParseChecksumsMap(t *testing.T) {
	sum1 := strings.Repeat("a", 64)
	sum2 := strings.Repeat("B", 64)
	raw := sum1 + "  pharos-linux-amd64\n" +
		sum2 + " *pharos-agent-linux-arm64\n" +
		"short pharos-bad\n" +
		strings.Repeat("z", 64) + " pharos-nonhex\n"

	got := parseChecksumsMap(strings.NewReader(raw))
	if got["pharos-linux-amd64"] != sum1 {
		t.Fatalf("expected sum1 for pharos-linux-amd64, got %q", got["pharos-linux-amd64"])
	}
	if got["pharos-agent-linux-arm64"] != strings.ToLower(sum2) {
		t.Fatalf("expected lowercased sum2 for pharos-agent-linux-arm64, got %q", got["pharos-agent-linux-arm64"])
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 valid checksum entries, got %d", len(got))
	}
}

func TestValidateAgentMagic(t *testing.T) {
	if err := validateAgentMagic("pharos-agent-linux-amd64", []byte{0x7f, 'E', 'L', 'F', 2}); err != nil {
		t.Fatalf("valid ELF rejected: %v", err)
	}
	if err := validateAgentMagic("pharos-agent-linux-amd64", []byte{'M', 'Z', 0, 0}); err == nil {
		t.Fatalf("expected PE magic to be rejected for linux agent")
	}
	if err := validateAgentMagic("pharos-agent-windows-amd64.exe", []byte{'M', 'Z', 0x90, 0x00}); err != nil {
		t.Fatalf("valid PE rejected: %v", err)
	}
	if err := validateAgentMagic("pharos-agent-darwin-arm64", []byte{0xcf, 0xfa, 0xed, 0xfe}); err != nil {
		t.Fatalf("valid Mach-O rejected: %v", err)
	}
	if err := validateAgentMagic("pharos-agent-darwin-arm64", []byte{0x00, 0x01, 0x02, 0x03}); err == nil {
		t.Fatalf("expected invalid Mach-O to be rejected")
	}
}

func TestAdminUpdateInfoAndAgentUpload(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(st, logger, nil)
	agentsDir := filepath.Join(dir, "agents")
	srv.SetAgentAssetDirs(agentsDir, dir)

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	// Setup admin session
	resp, err := client.Post(ts.URL+"/api/setup", "application/json", strings.NewReader(`{"username":"admin","password":"password123","site_name":"Pharos"}`))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("setup failed: status=%v err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()

	// 1. Update info returns expected fields
	resp, err = client.Get(ts.URL + "/api/admin/system/update/info")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("update info failed: status=%v err=%v", resp.StatusCode, err)
	}
	var info struct {
		CurrentVersion string            `json:"current_version"`
		OS             string            `json:"os"`
		Arch           string            `json:"arch"`
		HostedAgents   []hostedAgentInfo `json:"hosted_agents"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		t.Fatalf("decode info: %v", err)
	}
	resp.Body.Close()
	if info.CurrentVersion == "" || info.OS == "" || info.Arch == "" {
		t.Fatalf("unexpected update info: %+v", info)
	}

	uploadAgent := func(name string, payload []byte) *http.Response {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		_ = w.WriteField("name", name)
		part, err := w.CreateFormFile("file", name)
		if err != nil {
			t.Fatalf("create form file: %v", err)
		}
		_, _ = part.Write(payload)
		_ = w.Close()

		req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/admin/system/agents/upload", &body)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Content-Type", w.FormDataContentType())
		req.Header.Set("Origin", ts.URL)
		r, err := client.Do(req)
		if err != nil {
			t.Fatalf("upload request: %v", err)
		}
		return r
	}

	// 2. Reject invalid filename
	resp = uploadAgent("pharos-agent-evil", []byte{0x7f, 'E', 'L', 'F', 1, 2, 3, 4})
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid agent name, got %d", resp.StatusCode)
	}

	// 3. Reject invalid ELF magic
	resp = uploadAgent("pharos-agent-linux-amd64", []byte("not-an-elf-binary"))
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad ELF magic, got %d", resp.StatusCode)
	}

	// 4. Accept valid ELF binary and verify it shows up in hosted_agents and /api/agent/latest
	elfBytes := append([]byte{0x7f, 'E', 'L', 'F'}, bytes.Repeat([]byte{0x42}, 128)...)
	resp = uploadAgent("pharos-agent-linux-amd64", elfBytes)
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("expected 200 for valid ELF upload, got %d: %s", resp.StatusCode, string(b))
	}
	var uploadRes struct {
		OK           bool              `json:"ok"`
		Name         string            `json:"name"`
		SHA256       string            `json:"sha256"`
		HostedAgents []hostedAgentInfo `json:"hosted_agents"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&uploadRes)
	resp.Body.Close()
	if !uploadRes.OK || uploadRes.Name != "pharos-agent-linux-amd64" || len(uploadRes.HostedAgents) != 1 {
		t.Fatalf("unexpected upload response: %+v", uploadRes)
	}

	resp, err = client.Get(ts.URL + "/api/agent/latest?os=linux&arch=amd64")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("agent latest failed: status=%v err=%v", resp.StatusCode, err)
	}
	var latest struct {
		Available bool   `json:"available"`
		SHA256    string `json:"sha256"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&latest)
	resp.Body.Close()
	if !latest.Available || latest.SHA256 != uploadRes.SHA256 {
		t.Fatalf("expected /api/agent/latest to match uploaded agent, got %+v", latest)
	}
}

func TestParseVersionFromLDFlagsAndTargetPlatform(t *testing.T) {
	cases := []struct {
		ldflags string
		want    string
	}{
		{"-s -w -X github.com/xiaoxura/pharos/internal/version.Version=0.1.2 -X github.com/xiaoxura/pharos/internal/version.Commit=56e1c05", "0.1.2"},
		{"-s -w -X github.com/xiaoxura/pharos/internal/version.Version=0.2.0 -X github.com/xiaoxura/pharos/internal/version.AgentVersion=0.1.7 -X github.com/xiaoxura/pharos/internal/version.Commit=56e1c05", "0.1.7"},
		{"-X 'github.com/xiaoxura/pharos/internal/version.AgentVersion=v0.1.9'", "0.1.9"},
		{"-X 'github.com/xiaoxura/pharos/internal/version.Version=v0.2.0'", "0.2.0"},
		{"-s -w", ""},
	}
	for _, tc := range cases {
		if got := parseVersionFromLDFlags(tc.ldflags); got != tc.want {
			t.Errorf("parseVersionFromLDFlags(%q) = %q, want %q", tc.ldflags, got, tc.want)
		}
	}

	osName, archName := parseAgentTargetPlatform("pharos-agent-windows-amd64.exe")
	if osName != "windows" || archName != "amd64" {
		t.Fatalf("unexpected platform parsed: %s/%s", osName, archName)
	}
	osName, archName = parseAgentTargetPlatform("pharos-agent-linux-arm64")
	if osName != "linux" || archName != "arm64" {
		t.Fatalf("unexpected platform parsed: %s/%s", osName, archName)
	}
}

func TestShouldSkipHostedAgentSync(t *testing.T) {
	shaA := strings.Repeat("a", 64)
	shaB := strings.Repeat("b", 64)

	// Matching SHA always skips
	if !shouldSkipHostedAgentSync(shaA, shaA, "", "") {
		t.Fatalf("expected matching SHA to skip")
	}
	// Different SHA (rebuilt in newer controller release), but same AgentVersion -> skip!
	if !shouldSkipHostedAgentSync(shaA, shaB, "0.1.9", "0.1.9") {
		t.Fatalf("expected unchanged AgentVersion 0.1.9 to skip even when SHA differs")
	}
	if !shouldSkipHostedAgentSync(shaA, shaB, "v0.1.9", "0.1.9") {
		t.Fatalf("expected v0.1.9 vs 0.1.9 to skip")
	}
	// Local hosted agent already newer than target -> skip
	if !shouldSkipHostedAgentSync(shaA, shaB, "0.1.10", "0.1.9") {
		t.Fatalf("expected newer local AgentVersion to skip")
	}
	// Remote AgentVersion advanced -> must NOT skip
	if shouldSkipHostedAgentSync(shaA, shaB, "0.1.9", "0.1.10") {
		t.Fatalf("expected newer target AgentVersion 0.1.10 to require sync")
	}
	// Unknown local version with different SHA -> must NOT skip
	if shouldSkipHostedAgentSync(shaA, shaB, "", "0.1.9") {
		t.Fatalf("expected unknown local version with differing SHA to sync")
	}
}

func TestSyncAgentTargetsAndDelete(t *testing.T) {
	// Validate version tag helper
	if got, err := validateReleaseVersionTag(""); err != nil || got != "latest" {
		t.Fatalf("empty tag = %q, err=%v", got, err)
	}
	if got, err := validateReleaseVersionTag("0.1.5"); err != nil || got != "v0.1.5" {
		t.Fatalf("0.1.5 tag = %q, err=%v", got, err)
	}
	if _, err := validateReleaseVersionTag("bad/tag"); err == nil {
		t.Fatalf("expected invalid tag to error")
	}

	// Mock release server serving checksums.txt + 2 valid platform binaries
	linuxBin := append([]byte{0x7f, 'E', 'L', 'F'}, bytes.Repeat([]byte{0x01}, 64)...)
	winBin := append([]byte{'M', 'Z', 0x90, 0x00}, bytes.Repeat([]byte{0x02}, 64)...)
	sumHex := func(b []byte) string {
		h := sha256.Sum256(b)
		return hex.EncodeToString(h[:])
	}
	checksumsBody := fmt.Sprintf("%s  pharos-agent-linux-amd64\n%s  pharos-agent-windows-amd64.exe\n",
		sumHex(linuxBin), sumHex(winBin))

	relSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/checksums.txt":
			_, _ = w.Write([]byte(checksumsBody))
		case "/pharos-agent-linux-amd64":
			_, _ = w.Write(linuxBin)
		case "/pharos-agent-windows-amd64.exe":
			_, _ = w.Write(winBin)
		default:
			http.NotFound(w, r)
		}
	}))
	defer relSrv.Close()

	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	srv := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	srv.SetAgentAssetDirs(filepath.Join(dir, "agents"), dir)

	var events []agentSyncEvent
	synced, skipped, failed, err := srv.syncAgentTargetsFromBaseWithProgress(
		context.Background(),
		relSrv.Client(),
		relSrv.URL,
		"",
		[]string{"pharos-agent-linux-amd64", "pharos-agent-windows-amd64.exe", "pharos-agent-darwin-arm64"},
		false,
		func(ev agentSyncEvent) { events = append(events, ev) },
	)
	if err != nil {
		t.Fatalf("syncAgentTargetsFromBaseWithProgress: %v", err)
	}
	if len(synced) != 2 || len(skipped) != 0 || len(failed) != 1 || failed[0].Name != "pharos-agent-darwin-arm64" {
		t.Fatalf("unexpected sync result: synced=%v skipped=%v failed=%+v", synced, skipped, failed)
	}
	seenTypes := map[string]int{}
	for _, ev := range events {
		seenTypes[ev.Type]++
	}
	for _, wantType := range []string{"start", "checksums", "file_start", "file_progress", "file_verifying", "file_done"} {
		if seenTypes[wantType] == 0 {
			t.Fatalf("expected progress event %q, got counts %+v", wantType, seenTypes)
		}
	}

	// Second batch sync with skipUnchanged=true should skip already-matching SHA-256 files without re-downloading.
	synced2, skipped2, failed2, err := srv.syncAgentTargetsFromBaseWithProgress(
		context.Background(),
		relSrv.Client(),
		relSrv.URL,
		"",
		[]string{"pharos-agent-linux-amd64", "pharos-agent-windows-amd64.exe"},
		true,
		nil,
	)
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if len(synced2) != 0 || len(skipped2) != 2 || len(failed2) != 0 {
		t.Fatalf("expected 2 skipped unchanged files, got synced=%v skipped=%v failed=%+v", synced2, skipped2, failed2)
	}
	if hosted := srv.listHostedAgents(); len(hosted) != 2 {
		t.Fatalf("expected 2 hosted agents, got %d", len(hosted))
	}

	// Verify DELETE endpoint removes one hosted agent
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	resp, err := client.Post(ts.URL+"/api/setup", "application/json", strings.NewReader(`{"username":"admin","password":"password123","site_name":"Pharos"}`))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("setup: %v %v", resp.StatusCode, err)
	}
	resp.Body.Close()

	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/admin/system/agents/pharos-agent-windows-amd64.exe", nil)
	delResp, err := client.Do(delReq)
	if err != nil || delResp.StatusCode != http.StatusOK {
		t.Fatalf("delete hosted agent: status=%v err=%v", delResp.StatusCode, err)
	}
	delResp.Body.Close()

	hostedAfter := srv.listHostedAgents()
	if len(hostedAfter) != 1 || hostedAfter[0].Name != "pharos-agent-linux-amd64" {
		t.Fatalf("expected only linux-amd64 remaining, got %+v", hostedAfter)
	}
}
