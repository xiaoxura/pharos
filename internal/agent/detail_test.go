package agent

import (
	"context"
	"testing"
)

func TestParseSMARTHealth(t *testing.T) {
	cases := []struct {
		name    string
		out     string
		wantOK  bool
		healthy bool
	}{
		{
			name:    "passed",
			out:     "SMART overall-health self-assessment test result: PASSED\n",
			wantOK:  true,
			healthy: true,
		},
		{
			name:    "scsi ok",
			out:     "SMART Health Status: OK\n",
			wantOK:  true,
			healthy: true,
		},
		{
			name:    "failed",
			out:     "SMART overall-health self-assessment test result: FAILED!\n",
			wantOK:  true,
			healthy: false,
		},
		{
			name:   "false positive word BROKEN/INVOKED ignored",
			out:    "smartctl invoked on /dev/sda: device is BROKEN (permission denied)\n",
			wantOK: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, healthy, ok := parseSMARTHealth(tc.out)
			if ok != tc.wantOK || (ok && healthy != tc.healthy) {
				t.Fatalf("parseSMARTHealth(%q) = (healthy=%v, ok=%v), want (healthy=%v, ok=%v)", tc.out, healthy, ok, tc.healthy, tc.wantOK)
			}
		})
	}
}

func TestRAIDDegradedPattern(t *testing.T) {
	healthy := "md_data : active raid1 sda1[0] sdb1[1]\n      1047552 blocks super 1.2 [2/2] [UU]\n"
	if raidDegradedPattern.MatchString(healthy) {
		t.Fatalf("healthy array with underscore in name must not match degraded pattern")
	}
	degraded := "md0 : active raid1 sda1[0]\n      1047552 blocks super 1.2 [2/1] [U_]\n"
	if !raidDegradedPattern.MatchString(degraded) {
		t.Fatalf("degraded array [U_] should match degraded pattern")
	}
}

func TestEnsureHostPortAndICMPValidation(t *testing.T) {
	if got := ensureHostPort("1.1.1.1", "443"); got != "1.1.1.1:443" {
		t.Fatalf("unexpected ipv4 host:port: %s", got)
	}
	if got := ensureHostPort("2606:4700:4700::1111", "53"); got != "[2606:4700:4700::1111]:53" {
		t.Fatalf("unexpected bare ipv6 host:port: %s", got)
	}
	if got := ensureHostPort("[2606:4700:4700::1111]:853", "53"); got != "[2606:4700:4700::1111]:853" {
		t.Fatalf("unexpected bracketed ipv6 host:port: %s", got)
	}
	if _, err := probeICMP(context.Background(), "-f"); err == nil {
		t.Fatalf("expected probeICMP to reject flag-like target")
	}
}
