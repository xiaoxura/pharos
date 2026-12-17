package agent

import (
	"testing"

	gnet "github.com/shirou/gopsutil/v4/net"
)

func TestSumNetCountersFiltering(t *testing.T) {
	stats := []gnet.IOCountersStat{
		{Name: "lo", BytesRecv: 9999, BytesSent: 9999},
		{Name: "eth0", BytesRecv: 1000, BytesSent: 2000},
		{Name: "eth1", BytesRecv: 300, BytesSent: 400},
		{Name: "docker0", BytesRecv: 5000, BytesSent: 5000},
		{Name: "zt3j9abc", BytesRecv: 6000, BytesSent: 6000},
		{Name: "podman0", BytesRecv: 7000, BytesSent: 7000},
		{Name: "wg0", BytesRecv: 8000, BytesSent: 8000},
	}

	// Default mode skips lo and virtual interfaces (docker, ZeroTier, podman, wg).
	inB, outB := sumNetCounters(stats, nil, nil)
	if inB != 1300 || outB != 2400 {
		t.Fatalf("default sum = (%d, %d), want (1300, 2400)", inB, outB)
	}

	// Ignore list excludes internal NIC eth1.
	inB, outB = sumNetCounters(stats, nil, []string{"eth1"})
	if inB != 1000 || outB != 2000 {
		t.Fatalf("ignore eth1 sum = (%d, %d), want (1000, 2000)", inB, outB)
	}

	// Explicit whitelist with wildcard.
	inB, outB = sumNetCounters(stats, []string{"eth0", "wg*"}, []string{"wg0"})
	if inB != 1000 || outB != 2000 {
		t.Fatalf("include+ignore sum = (%d, %d), want (1000, 2000)", inB, outB)
	}

	// Explicit whitelist can opt into a virtual interface if desired.
	inB, outB = sumNetCounters(stats, []string{"wg0"}, nil)
	if inB != 8000 || outB != 8000 {
		t.Fatalf("include wg0 sum = (%d, %d), want (8000, 8000)", inB, outB)
	}
}
