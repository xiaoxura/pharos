package agent

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
)

func TestIsNewerVersion(t *testing.T) {
	cases := []struct {
		remote  string
		current string
		want    bool
	}{
		{"0.1.1", "0.1.0", true},
		{"v0.2.0", "0.1.9", true},
		{"v1.0.0", "v0.9.9", true},
		{"0.1.0", "0.1.0", false},
		{"v0.1.0", "0.1.0", false},
		{"0.0.9", "0.1.0", false},
		{"dev", "0.1.0", false},
		{"0.2.0-beta.1", "0.1.9", true},
	}
	for _, tc := range cases {
		if got := isNewerVersion(tc.remote, tc.current); got != tc.want {
			t.Errorf("isNewerVersion(%q, %q) = %v, want %v", tc.remote, tc.current, got, tc.want)
		}
	}
}

func TestParseChecksumForAsset(t *testing.T) {
	validHash := strings.Repeat("a", 64)
	otherHash := strings.Repeat("b", 64)
	body := otherHash + "  pharos-linux-amd64\n" +
		validHash + " *pharos-agent-linux-amd64\n" +
		"deadbeef  pharos-agent-linux-arm64\n"

	if got := parseChecksumForAsset(strings.NewReader(body), "pharos-agent-linux-amd64"); got != validHash {
		t.Fatalf("got %q, want %q", got, validHash)
	}
	if got := parseChecksumForAsset(strings.NewReader(body), "pharos-agent-linux-arm64"); got != "" {
		t.Fatalf("expected short hash to be rejected, got %q", got)
	}
	if got := parseChecksumForAsset(strings.NewReader(body), "missing"); got != "" {
		t.Fatalf("expected empty for missing asset, got %q", got)
	}
}

func TestApplyBinaryUpdateSecurityGates(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.Background()
	validHash := strings.Repeat("0", 64)

	if err := applyBinaryUpdate(ctx, "https://github.com/xiaoxura/pharos/releases/latest/download/pharos-agent-linux-amd64", "", false, false, false, nil, logger); err == nil {
		t.Fatalf("expected empty sha256 to be rejected")
	}
	if err := applyBinaryUpdate(ctx, "http://example.com/downloads/pharos-agent-linux-amd64", validHash, false, false, false, nil, logger); err == nil {
		t.Fatalf("expected non-HTTPS remote URL to be rejected")
	}
}
