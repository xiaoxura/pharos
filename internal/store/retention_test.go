package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xiaoxura/pharos/internal/model"
)

func TestTimeIndexesUsedByPruneAndScans(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "pharos.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()

	plans := map[string]string{
		`SELECT rowid FROM metrics WHERE ts < 1 LIMIT 10`:       "idx_metrics_ts",
		`SELECT rowid FROM probe_results WHERE ts < 1 LIMIT 10`: "idx_probe_results_ts",
		`SELECT 1 FROM probe_results WHERE target_id = 'x'`:     "idx_probe_results_target_ts",
	}
	for q, wantIdx := range plans {
		rows, err := st.db.Query(`EXPLAIN QUERY PLAN ` + q)
		if err != nil {
			t.Fatalf("explain %q: %v", q, err)
		}
		var plan []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		rows.Close()
		if joined := strings.Join(plan, " | "); !strings.Contains(joined, wantIdx) {
			t.Errorf("query %q should use %s, plan: %s", q, wantIdx, joined)
		}
	}
}

func TestOptimizeAvoidsFullScanForAlertWindow(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "pharos.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	node, err := st.CreateNode(ctx, NodeUpsertInput{Name: "n1"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO probe_targets (id, name, type, target, created_at) VALUES ('t1','a','tls','x',0), ('t2','b','tcp','y',0)`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20000; i++ { // ~90 days of results
		target := []string{"t1", "t2"}[i%2]
		if _, err := tx.Exec(`INSERT INTO probe_results (node_id, target_id, ts, latency_ms, success) VALUES (?, ?, ?, 1, 1)`,
			node.ID, target, now-90*86400+int64(i)*390); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := st.Optimize(ctx); err != nil {
		t.Fatalf("optimize: %v", err)
	}

	// Same shape as the RecentTLSProbeStatus subquery run every 30s.
	rows, err := st.db.Query(`EXPLAIN QUERY PLAN SELECT node_id, target_id, MAX(ts) FROM probe_results WHERE ts >= ? GROUP BY node_id, target_id`, now-86400)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	joined := strings.Join(plan, " | ")
	if !strings.Contains(joined, "SEARCH probe_results") || !strings.Contains(joined, "ts>?") {
		t.Fatalf("24h window should be a range search after Optimize, plan: %s", joined)
	}
}

func TestPruneOldMetricsDeletesAcrossBatches(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "pharos.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	node, err := st.CreateNode(ctx, NodeUpsertInput{Name: "n1"})
	if err != nil {
		t.Fatal(err)
	}

	// 2.5 batches of old rows plus some recent ones.
	const oldRows, newRows = pruneBatchSize*2 + pruneBatchSize/2, 100
	cutoff := time.Now().Add(-24 * time.Hour).Unix()
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	stmt, err := tx.Prepare(`INSERT INTO metrics (node_id, ts, cpu_percent, mem_used, mem_total, mem_percent, swap_used, swap_total,
		disk_used, disk_total, disk_percent, load1, load5, load15, net_in_speed, net_out_speed, net_in_total, net_out_total,
		uptime, process_count, tcp_conn_count, udp_conn_count) VALUES (?, ?, 0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0)`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < oldRows; i++ {
		if _, err := stmt.Exec(node.ID, cutoff-int64(oldRows)+int64(i)); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < newRows; i++ {
		if _, err := stmt.Exec(node.ID, cutoff+int64(i)); err != nil {
			t.Fatal(err)
		}
	}
	stmt.Close()
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	n, err := st.PruneOldMetrics(ctx, cutoff)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if n != oldRows {
		t.Fatalf("pruned %d rows, want %d", n, oldRows)
	}
	var left int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM metrics`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != newRows {
		t.Fatalf("%d rows left, want %d", left, newRows)
	}
}

func TestPruneResolvedAlertsKeepsActiveAndRecent(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "pharos.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	node, err := st.CreateNode(ctx, NodeUpsertInput{Name: "n1"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	mk := func(kind string, resolvedAt int64) int64 {
		a, err := st.CreateAlert(ctx, model.AlertEvent{NodeID: node.ID, Kind: kind, StartedAt: now - 100*86400})
		if err != nil {
			t.Fatal(err)
		}
		if resolvedAt > 0 {
			if err := st.ResolveAlert(ctx, a.ID, resolvedAt); err != nil {
				t.Fatal(err)
			}
		}
		return a.ID
	}
	oldResolved := mk("cpu", now-40*86400)
	recentResolved := mk("mem", now-86400)
	firing := mk("disk", 0)

	n, err := st.PruneResolvedAlerts(ctx, now-30*86400)
	if err != nil || n != 1 {
		t.Fatalf("pruned %d (err %v), want 1", n, err)
	}
	remaining := map[int64]bool{}
	rows, _ := st.db.Query(`SELECT id FROM alerts`)
	for rows.Next() {
		var id int64
		_ = rows.Scan(&id)
		remaining[id] = true
	}
	rows.Close()
	if remaining[oldResolved] || !remaining[recentResolved] || !remaining[firing] {
		t.Fatalf("unexpected remaining alerts: %v (old=%d recent=%d firing=%d)", remaining, oldResolved, recentResolved, firing)
	}
}
