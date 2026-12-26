package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/xiaoxura/pharos/internal/model"
)

func TestRecentNodeProbeCardsThreeNetMerge(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "probe_cards.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	n1, err := st.CreateNode(ctx, NodeUpsertInput{Name: "LAX-1", Region: "US"})
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	n2, err := st.CreateNode(ctx, NodeUpsertInput{Name: "NoProbes", Region: "SG"})
	if err != nil {
		t.Fatalf("CreateNode n2: %v", err)
	}

	// Import all 6 domestic 3-carrier presets scoped to n1, plus 1 global probe.
	ctGD, _ := st.CreateProbeTargetScoped(ctx, "广东电信", model.ProbeTypeICMP, "202.96.128.86", 60, true, 0, "", false, []string{n1.ID})
	ctSH, _ := st.CreateProbeTargetScoped(ctx, "上海电信", model.ProbeTypeICMP, "202.96.209.133", 60, true, 0, "", false, []string{n1.ID})
	cuBJ, _ := st.CreateProbeTargetScoped(ctx, "北京联通", model.ProbeTypeICMP, "123.125.81.6", 60, true, 0, "", false, []string{n1.ID})
	cuGD, _ := st.CreateProbeTargetScoped(ctx, "广东联通", model.ProbeTypeICMP, "221.5.88.88", 60, true, 0, "", false, []string{n1.ID})
	cmBJ, _ := st.CreateProbeTargetScoped(ctx, "北京移动", model.ProbeTypeICMP, "221.179.155.161", 60, true, 0, "", false, []string{n1.ID})
	_, _ = st.CreateProbeTargetScoped(ctx, "Cloudflare", model.ProbeTypeTCP, "1.1.1.1:443", 60, true, 0, "", false, []string{n1.ID})

	var results []model.ProbeResult
	baseTS := int64(1700000000)
	for i := 0; i < 20; i++ {
		ts := baseTS + int64(i*60)
		results = append(results,
			model.ProbeResult{TargetID: ctGD.ID, Timestamp: ts, LatencyMs: 170, Success: true},
			model.ProbeResult{TargetID: ctSH.ID, Timestamp: ts, LatencyMs: 174, Success: true},
			model.ProbeResult{TargetID: cuBJ.ID, Timestamp: ts, LatencyMs: 168, Success: true},
			model.ProbeResult{TargetID: cmBJ.ID, Timestamp: ts, LatencyMs: 165, Success: true},
		)
		// Drop the newest sample on cuGD to verify partial loss (1 fail out of 36 Unicom samples in 18-bar window).
		if i == 19 {
			results = append(results, model.ProbeResult{TargetID: cuGD.ID, Timestamp: ts, LatencyMs: -1, Success: false})
		} else {
			results = append(results, model.ProbeResult{TargetID: cuGD.ID, Timestamp: ts, LatencyMs: 172, Success: true})
		}
	}
	if err := st.InsertProbeResults(ctx, n1.ID, results); err != nil {
		t.Fatalf("InsertProbeResults: %v", err)
	}

	cards, err := st.RecentNodeProbeCards(ctx, []string{n1.ID, n2.ID}, 18)
	if err != nil {
		t.Fatalf("RecentNodeProbeCards: %v", err)
	}
	if _, exists := cards[n2.ID]; exists {
		t.Fatalf("expected node without assigned probes to be omitted")
	}

	sum := cards[n1.ID]
	if sum == nil {
		t.Fatalf("expected summary for n1")
	}
	if sum.Mode != ProbeCardModeThreeNet {
		t.Fatalf("expected mode=%q, got %q", ProbeCardModeThreeNet, sum.Mode)
	}
	if len(sum.Lines) != 3 {
		t.Fatalf("expected 3 carrier lines, got %d", len(sum.Lines))
	}

	// Order must match screenshot: 联通 (cu), 电信 (ct), 移动 (cm).
	if sum.Lines[0].Key != "cu" || sum.Lines[0].Name != "联通" {
		t.Fatalf("unexpected line[0]: %+v", sum.Lines[0])
	}
	if sum.Lines[1].Key != "ct" || sum.Lines[1].Name != "电信" {
		t.Fatalf("unexpected line[1]: %+v", sum.Lines[1])
	}
	if sum.Lines[2].Key != "cm" || sum.Lines[2].Name != "移动" {
		t.Fatalf("unexpected line[2]: %+v", sum.Lines[2])
	}

	// Telecom: average of 170 and 174 = 172ms, 0% loss, 18 bars.
	ctLine := sum.Lines[1]
	if ctLine.LatencyMs != 172 || ctLine.LossPercent != 0 || len(ctLine.Bars) != 18 {
		t.Fatalf("unexpected ct line: %+v", ctLine)
	}

	// Unicom: newest slot has cuBJ=168ms ok & cuGD=failed => 168ms, 50% slot loss; 1/36 = 2.8% window loss.
	cuLine := sum.Lines[0]
	if len(cuLine.Bars) != 18 {
		t.Fatalf("expected 18 bars on cu, got %d", len(cuLine.Bars))
	}
	lastBar := cuLine.Bars[17]
	if lastBar.LatencyMs != 168 || lastBar.LossPercent != 50 {
		t.Fatalf("expected newest cu bar ms=168 loss=50, got %+v", lastBar)
	}
	if cuLine.LossPercent != 2.8 {
		t.Fatalf("expected cu loss_percent=2.8, got %v", cuLine.LossPercent)
	}
}

func TestRecentNodeProbeCardsCustomFallback(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "probe_cards_custom.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	n1, _ := st.CreateNode(ctx, NodeUpsertInput{Name: "Tokyo", Region: "JP"})
	p1, _ := st.CreateProbeTarget(ctx, "Cloudflare", model.ProbeTypeTCP, "1.1.1.1:443", 60, true, 0, "")
	p2, _ := st.CreateProbeTarget(ctx, "Google DNS", model.ProbeTypeTCP, "8.8.8.8:443", 60, true, 0, "")
	_, _ = st.CreateProbeTarget(ctx, "GitHub", model.ProbeTypeTCP, "github.com:443", 60, true, 0, "")
	_, _ = st.CreateProbeTarget(ctx, "FourthIgnored", model.ProbeTypeTCP, "9.9.9.9:443", 60, true, 0, "")

	_ = st.InsertProbeResults(ctx, n1.ID, []model.ProbeResult{
		{TargetID: p1.ID, Timestamp: 100, LatencyMs: 12.4, Success: true},
		{TargetID: p2.ID, Timestamp: 100, LatencyMs: -1, Success: false},
	})

	cards, err := st.RecentNodeProbeCards(ctx, []string{n1.ID}, 18)
	if err != nil {
		t.Fatalf("RecentNodeProbeCards: %v", err)
	}
	sum := cards[n1.ID]
	if sum == nil || sum.Mode != ProbeCardModeCustom || len(sum.Lines) != 3 {
		t.Fatalf("unexpected custom summary: %+v", sum)
	}
	if sum.Lines[0].Name != "Cloudflare" || !sum.Lines[0].HasData || sum.Lines[0].LatencyMs != 12.4 {
		t.Fatalf("unexpected line 0: %+v", sum.Lines[0])
	}
	if sum.Lines[1].Name != "Google DNS" || !sum.Lines[1].HasData || sum.Lines[1].LatencyMs != -1 || sum.Lines[1].LossPercent != 100 {
		t.Fatalf("unexpected line 1: %+v", sum.Lines[1])
	}
	// GitHub has no results yet -> HasData=false, placeholder ready.
	if sum.Lines[2].Name != "GitHub" || sum.Lines[2].HasData || len(sum.Lines[2].Bars) != 0 {
		t.Fatalf("unexpected line 2: %+v", sum.Lines[2])
	}
}
