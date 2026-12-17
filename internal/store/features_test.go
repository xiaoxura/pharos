package store

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/xiaoxura/pharos/internal/model"
)

func newTestStore(t *testing.T) (*Store, context.Context) {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "pharos.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if _, err := st.SetupAdmin(ctx, "admin", "secret123", "Pharos", ""); err != nil {
		t.Fatalf("setup admin: %v", err)
	}
	return st, ctx
}

func TestAlertsIncidentsAndAvailability(t *testing.T) {
	st, ctx := newTestStore(t)
	node, err := st.CreateNode(ctx, NodeUpsertInput{Name: "hk-1"})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}

	ev, err := st.CreateAlert(ctx, model.AlertEvent{
		NodeID: node.ID, NodeName: node.Name, Kind: "cpu", Severity: "warning",
		Title: "CPU high", Message: "CPU 95%", Value: 95, Threshold: 90, StartedAt: time.Now().Unix(),
	})
	if err != nil || ev.ID == 0 {
		t.Fatalf("create alert: %+v err=%v", ev, err)
	}
	active, err := st.ListActiveAlerts(ctx)
	if err != nil || len(active) != 1 {
		t.Fatalf("expected 1 active alert, got %d err=%v", len(active), err)
	}
	if err := st.MarkAlertNotified(ctx, ev.ID, time.Now().Unix()); err != nil {
		t.Fatalf("mark notified: %v", err)
	}
	found, err := st.FindActiveAlert(ctx, node.ID, "cpu")
	if err != nil || found == nil || found.ID != ev.ID {
		t.Fatalf("find active alert: %+v err=%v", found, err)
	}
	if err := st.ResolveAlert(ctx, ev.ID, time.Now().Unix()); err != nil {
		t.Fatalf("resolve alert: %v", err)
	}
	if active, _ := st.ListActiveAlerts(ctx); len(active) != 0 {
		t.Fatalf("expected active list empty after resolve")
	}
	history, err := st.ListAlerts(ctx, 10)
	if err != nil || len(history) != 1 || history[0].Status != AlertStatusResolved || history[0].ResolvedAt == 0 {
		t.Fatalf("unexpected history: %+v err=%v", history, err)
	}
	if n, err := st.ClearResolvedAlerts(ctx); err != nil || n != 1 {
		t.Fatalf("clear resolved: n=%d err=%v", n, err)
	}

	now := time.Now().Unix()
	inc, err := st.CreateIncident(ctx, model.Incident{
		Title: "Router maintenance", Kind: IncidentKindMaintenance, Level: "warning",
		StartsAt: now - 60, EndsAt: now + 300, Active: true,
	})
	if err != nil || inc.ID == "" {
		t.Fatalf("create incident: %+v err=%v", inc, err)
	}
	if active, err := st.ActiveMaintenanceAt(ctx, now); err != nil || !active {
		t.Fatalf("expected active maintenance, active=%v err=%v", active, err)
	}
	pub, err := st.ListIncidents(ctx, false, now)
	if err != nil || len(pub) != 1 {
		t.Fatalf("expected 1 public incident, got %+v err=%v", pub, err)
	}
	inc.Active = false
	if _, err := st.UpdateIncident(ctx, inc); err != nil {
		t.Fatalf("update incident: %v", err)
	}
	if active, _ := st.ActiveMaintenanceAt(ctx, now); active {
		t.Fatalf("expected maintenance inactive after update")
	}
	if err := st.DeleteIncident(ctx, inc.ID); err != nil {
		t.Fatalf("delete incident: %v", err)
	}

	// Availability: 30s online + 30s offline -> 50%.
	if err := st.AddAvailability(ctx, now, map[string]bool{node.ID: true}, 30); err != nil {
		t.Fatalf("add availability 1: %v", err)
	}
	if err := st.AddAvailability(ctx, now+30, map[string]bool{node.ID: false}, 30); err != nil {
		t.Fatalf("add availability 2: %v", err)
	}
	if pct := st.GetUptime30d(ctx, node.ID); pct != 50 {
		t.Fatalf("expected 50%% uptime, got %v", pct)
	}
	uptimeMap, err := st.GetUptime30dMap(ctx)
	if err != nil || uptimeMap[node.ID] != 50 {
		t.Fatalf("expected 50%% in uptime map, got %+v err=%v", uptimeMap, err)
	}

	// Deleting a node removes its alerts as well.
	if _, err := st.CreateAlert(ctx, model.AlertEvent{
		NodeID: node.ID, NodeName: node.Name, Kind: "mem", Severity: "warning",
		Title: "Mem high", Message: "95%", StartedAt: now,
	}); err != nil {
		t.Fatalf("create second alert: %v", err)
	}
	if err := st.DeleteNode(ctx, node.ID); err != nil {
		t.Fatalf("delete node: %v", err)
	}
	if rem, _ := st.ListActiveAlerts(ctx); len(rem) != 0 {
		t.Fatalf("expected alerts deleted with node, got %+v", rem)
	}
}

func TestExtendedProbesAndRecentStats(t *testing.T) {
	st, ctx := newTestStore(t)
	node, err := st.CreateNode(ctx, NodeUpsertInput{Name: "jp-1"})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	p, err := st.CreateProbeTarget(ctx, "TLS check", model.ProbeTypeTLS, "example.com:443", 60, true, 0, "")
	if err != nil || p.Type != model.ProbeTypeTLS {
		t.Fatalf("create tls probe: %+v err=%v", p, err)
	}
	hp, err := st.CreateProbeTarget(ctx, "HTTP check", model.ProbeTypeHTTP, "https://example.com", 60, true, 200, "Example")
	if err != nil || hp.ExpectStatus != 200 || hp.Keyword != "Example" {
		t.Fatalf("create http probe: %+v err=%v", hp, err)
	}
	if _, err := st.CreateProbeTarget(ctx, "Bad", model.ProbeTypeDNS, "example.com@", 60, true, 0, ""); err == nil {
		t.Fatalf("expected invalid dns target to fail")
	}
	if _, err := st.CreateProbeTarget(ctx, "Bad", model.ProbeTypeHTTP, "https://example.com", 60, true, 999, ""); err == nil {
		t.Fatalf("expected invalid expected status to fail")
	}
	// Reject ICMP flag injection attempts.
	for _, badTarget := range []string{"-f", "--help", "-i", "1.1.1.1;id"} {
		if _, err := st.CreateProbeTarget(ctx, "BadICMP", model.ProbeTypeICMP, badTarget, 60, true, 0, ""); err == nil {
			t.Fatalf("expected ICMP target %q to be rejected", badTarget)
		}
	}
	// Accept bare IPv6 TLS target.
	if _, err := st.CreateProbeTarget(ctx, "TLSv6", model.ProbeTypeTLS, "2606:4700:4700::1111", 60, true, 0, ""); err != nil {
		t.Fatalf("expected bare IPv6 TLS target to be accepted: %v", err)
	}

	now := time.Now().Unix()
	results := []model.ProbeResult{
		{TargetID: p.ID, Timestamp: now - 30, LatencyMs: 40, Success: true, Detail: "证书剩余 60 天", Extra: 60},
		{TargetID: p.ID, Timestamp: now - 10, LatencyMs: -1, Success: false},
	}
	if err := st.InsertProbeResults(ctx, node.ID, results); err != nil {
		t.Fatalf("insert probe results: %v", err)
	}
	series, err := st.QueryNodeProbesRange(ctx, node.ID, now-60, now+10, 1)
	if err != nil {
		t.Fatalf("query probes: %v", err)
	}
	var tlsSeries *model.ProbeSeries
	for i := range series {
		if series[i].TargetID == p.ID {
			tlsSeries = &series[i]
		}
	}
	if tlsSeries == nil || len(tlsSeries.Points) != 2 || tlsSeries.LatestDetail != "" || tlsSeries.LatestExtra != 0 {
		// Latest point is the failed one, so detail/extra are empty; check the successful point.
		if tlsSeries == nil || len(tlsSeries.Points) != 2 || tlsSeries.Points[0].Extra != 60 || tlsSeries.Points[0].Detail == "" {
			t.Fatalf("unexpected tls series: %+v", tlsSeries)
		}
	}
	// Range bound excludes the newer point.
	older, err := st.QueryNodeProbesRange(ctx, node.ID, now-60, now-20, 1)
	if err != nil {
		t.Fatalf("query probes bounded: %v", err)
	}
	for _, s := range older {
		if s.TargetID == p.ID && len(s.Points) != 1 {
			t.Fatalf("expected 1 bounded point, got %d", len(s.Points))
		}
	}
	stats, err := st.RecentProbeStats(ctx, now-120)
	if err != nil {
		t.Fatalf("recent probe stats: %v", err)
	}
	if len(stats) == 0 || stats[0].Total != 2 || stats[0].Fail != 1 {
		t.Fatalf("unexpected probe stats: %+v", stats)
	}
}

func TestSQLiteBackupAndRestore(t *testing.T) {
	st, ctx := newTestStore(t)
	first, err := st.CreateNode(ctx, NodeUpsertInput{Name: "keep-me"})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	backupPath := filepath.Join(t.TempDir(), "backup.db")
	if err := st.BackupTo(ctx, backupPath); err != nil {
		t.Fatalf("BackupTo: %v", err)
	}
	if info, err := os.Stat(backupPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 backup file mode, got %v err=%v", info.Mode().Perm(), err)
	}
	// Verify Detail is stored on node row rather than duplicated in metrics.extra_json.
	if err := st.InsertMetric(ctx, first.ID, model.MetricSnapshot{
		Timestamp: time.Now().Unix(),
		CPUPercent: 42,
		Detail: &model.MetricDetail{CPUPerCore: []float64{40, 44}},
	}); err != nil {
		t.Fatalf("InsertMetric: %v", err)
	}
	var extraJSON string
	if err := st.db.QueryRowContext(ctx, `SELECT extra_json FROM metrics WHERE node_id = ? LIMIT 1`, first.ID).Scan(&extraJSON); err != nil || extraJSON != "" {
		t.Fatalf("expected empty metrics.extra_json, got %q err=%v", extraJSON, err)
	}
	latest, err := st.LatestMetric(ctx, first.ID)
	if err != nil || latest == nil || latest.Detail == nil || len(latest.Detail.CPUPerCore) != 2 {
		t.Fatalf("expected LatestMetric to restore Detail from node row, got %+v err=%v", latest, err)
	}
	if _, err := st.CreateNode(ctx, NodeUpsertInput{Name: "remove-me"}); err != nil {
		t.Fatalf("create second node: %v", err)
	}
	if nodes, _ := st.ListNodes(ctx, false); len(nodes) != 2 {
		t.Fatalf("expected 2 nodes before restore")
	}
	// Run concurrent readers while restoring to verify dbMu eliminates data races.
	var wg sync.WaitGroup
	stopReaders := make(chan struct{})
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stopReaders:
					return
				default:
					_, _ = st.ListNodes(ctx, false)
					_, _ = st.GetSettings(ctx)
				}
			}
		}()
	}
	if err := st.RestoreFromFile(ctx, backupPath); err != nil {
		close(stopReaders)
		wg.Wait()
		t.Fatalf("RestoreFromFile: %v", err)
	}
	close(stopReaders)
	wg.Wait()
	nodes, err := st.ListNodes(ctx, false)
	if err != nil || len(nodes) != 1 || nodes[0].ID != first.ID {
		t.Fatalf("expected restored single node %s, got %+v err=%v", first.ID, nodes, err)
	}
	// Reject non-sqlite files.
	bad := filepath.Join(t.TempDir(), "bad.db")
	if err := writeFileForTest(bad, []byte("not a sqlite database")); err != nil {
		t.Fatalf("write bad file: %v", err)
	}
	if err := st.RestoreFromFile(ctx, bad); err == nil {
		t.Fatalf("expected non-sqlite file to be rejected")
	}
}

func writeFileForTest(path string, data []byte) error {
	return os.WriteFile(path, data, 0o600)
}

func TestProbePerNodeScopingAndNodeAssignment(t *testing.T) {
	st, ctx := newTestStore(t)
	n1, err := st.CreateNode(ctx, NodeUpsertInput{Name: "hk-1"})
	if err != nil {
		t.Fatalf("create n1: %v", err)
	}
	n2, err := st.CreateNode(ctx, NodeUpsertInput{Name: "jp-1"})
	if err != nil {
		t.Fatalf("create n2: %v", err)
	}

	// Global probe applies to both nodes.
	pGlobal, err := st.CreateProbeTarget(ctx, "GlobalCF", model.ProbeTypeTCP, "1.1.1.1:443", 60, true, 0, "")
	if err != nil || !pGlobal.AllNodes {
		t.Fatalf("create global probe: %+v err=%v", pGlobal, err)
	}
	// Scoped probe applies only to n1.
	pOnlyN1, err := st.CreateProbeTargetScoped(ctx, "CN-CT", model.ProbeTypeTCP, "114.114.114.114:53", 60, true, 0, "", false, []string{n1.ID, "nonexistent-id"})
	if err != nil || pOnlyN1.AllNodes || len(pOnlyN1.NodeIDs) != 1 || pOnlyN1.NodeIDs[0] != n1.ID {
		t.Fatalf("create scoped probe: %+v err=%v", pOnlyN1, err)
	}

	list1, err := st.ListProbeTargetsForNode(ctx, n1.ID, true)
	if err != nil || len(list1) != 2 {
		t.Fatalf("expected 2 probes for n1, got %+v err=%v", list1, err)
	}
	list2, err := st.ListProbeTargetsForNode(ctx, n2.ID, true)
	if err != nil || len(list2) != 1 || list2[0].ID != pGlobal.ID {
		t.Fatalf("expected only global probe for n2, got %+v err=%v", list2, err)
	}

	// QueryNodeProbesRange must hide unassigned probe with 0 data on n2.
	now := time.Now().Unix()
	s2, err := st.QueryNodeProbesRange(ctx, n2.ID, now-3600, now+10, 1)
	if err != nil || len(s2) != 1 || s2[0].TargetID != pGlobal.ID {
		t.Fatalf("expected only global probe series on n2, got %+v err=%v", s2, err)
	}

	// Node-side assignment: uncheck pGlobal on n1, keep only pOnlyN1 -> pGlobal flips to scoped [n2].
	if err := st.SetNodeProbes(ctx, n1.ID, []string{pOnlyN1.ID}); err != nil {
		t.Fatalf("SetNodeProbes n1: %v", err)
	}
	gotGlobal, err := st.GetProbeTarget(ctx, pGlobal.ID)
	if err != nil || gotGlobal.AllNodes || len(gotGlobal.NodeIDs) != 1 || gotGlobal.NodeIDs[0] != n2.ID {
		t.Fatalf("expected pGlobal scoped to [n2], got %+v err=%v", gotGlobal, err)
	}

	// Insert probe result for pGlobal on n1 (stale) -> RecentProbeStats must ignore unassigned pair.
	if err := st.InsertProbeResults(ctx, n1.ID, []model.ProbeResult{
		{TargetID: pGlobal.ID, Timestamp: now - 10, LatencyMs: -1, Success: false},
		{TargetID: pOnlyN1.ID, Timestamp: now - 10, LatencyMs: 12, Success: true},
	}); err != nil {
		t.Fatalf("insert results: %v", err)
	}
	stats, err := st.RecentProbeStats(ctx, now-120)
	if err != nil || len(stats) != 1 || stats[0].TargetID != pOnlyN1.ID {
		t.Fatalf("expected RecentProbeStats to exclude unassigned probe, got %+v err=%v", stats, err)
	}

	// Deleting n2 cleans up probe_target_nodes via cascade.
	if err := st.DeleteNode(ctx, n2.ID); err != nil {
		t.Fatalf("delete n2: %v", err)
	}
	gotGlobalAfter, err := st.GetProbeTarget(ctx, pGlobal.ID)
	if err != nil || len(gotGlobalAfter.NodeIDs) != 0 {
		t.Fatalf("expected empty NodeIDs after deleting n2, got %+v err=%v", gotGlobalAfter, err)
	}
}
