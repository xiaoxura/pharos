package store

import (
	"context"
	"database/sql"
	"math"
	"strings"
	"unicode"

	"github.com/xiaoxura/pharos/internal/model"
)

const (
	DefaultProbeCardBars = 18
	maxProbeCardLines    = 3

	ProbeCardModeThreeNet = "three_net"
	ProbeCardModeCustom   = "custom"
)

type rawProbePoint struct {
	latencyMs float64
	success   bool
}

type probeCardGroup struct {
	key     string
	name    string
	targets []model.ProbeTarget
}

var carrierOrder = []struct {
	key  string
	name string
}{
	{key: "cu", name: "联通"},
	{key: "ct", name: "电信"},
	{key: "cm", name: "移动"},
}

// detectProbeCarrier classifies a probe target name into "cu" (China Unicom),
// "ct" (China Telecom), "cm" (China Mobile), or "" when non-carrier.
func detectProbeCarrier(name string) string {
	s := strings.TrimSpace(name)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)

	if strings.Contains(s, "联通") || strings.Contains(lower, "unicom") {
		return "cu"
	}
	if strings.Contains(s, "电信") || strings.Contains(lower, "telecom") || strings.Contains(lower, "chinanet") {
		return "ct"
	}
	if strings.Contains(s, "移动") || strings.Contains(lower, "cmcc") || strings.Contains(lower, "china mobile") {
		return "cm"
	}

	tokens := strings.FieldsFunc(lower, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for _, tok := range tokens {
		switch tok {
		case "cu", "9929", "10099":
			return "cu"
		case "ct", "cn2", "163":
			return "ct"
		case "cm", "cmi":
			return "cm"
		}
	}
	return ""
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

// RecentNodeProbeCards computes compact dashboard card probe summaries (up to 3 rows,
// each carrying up to maxBars recent status slots) for the given node IDs.
// Nodes without any assigned enabled probe targets are omitted from the returned map.
func (s *Store) RecentNodeProbeCards(ctx context.Context, nodeIDs []string, maxBars int) (map[string]*model.NodeProbeSummary, error) {
	out := make(map[string]*model.NodeProbeSummary, len(nodeIDs))
	if len(nodeIDs) == 0 {
		return out, nil
	}
	if maxBars <= 0 {
		maxBars = DefaultProbeCardBars
	}

	s.dbMu.RLock()
	defer s.dbMu.RUnlock()

	targets, err := s.listProbeTargetsLocked(ctx, true)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return out, nil
	}

	// Uses PRIMARY KEY (node_id, target_id, ts) backward scan: touches at most maxBars rows per pair.
	stmt, err := s.db.PrepareContext(ctx, `
SELECT latency_ms, success
FROM probe_results
WHERE node_id = ? AND target_id = ?
ORDER BY ts DESC
LIMIT ?`)
	if err != nil {
		return nil, err
	}
	defer stmt.Close()

	for _, nodeID := range nodeIDs {
		applicable := make([]model.ProbeTarget, 0, len(targets))
		nonTLS := make([]model.ProbeTarget, 0, len(targets))
		for _, t := range targets {
			if !t.AppliesToNode(nodeID) {
				continue
			}
			applicable = append(applicable, t)
			if t.Type != model.ProbeTypeTLS {
				nonTLS = append(nonTLS, t)
			}
		}
		if len(applicable) == 0 {
			continue
		}
		chosen := applicable
		if len(nonTLS) > 0 {
			chosen = nonTLS
		}

		mode, groups := buildProbeCardGroups(chosen)
		if len(groups) == 0 {
			continue
		}

		lines := make([]model.ProbeCardLine, 0, len(groups))
		for _, g := range groups {
			line, err := buildProbeCardLine(ctx, stmt, nodeID, g, maxBars)
			if err != nil {
				return nil, err
			}
			lines = append(lines, line)
		}
		out[nodeID] = &model.NodeProbeSummary{
			Mode:  mode,
			Lines: lines,
		}
	}
	return out, nil
}

func buildProbeCardGroups(targets []model.ProbeTarget) (string, []probeCardGroup) {
	byCarrier := make(map[string][]model.ProbeTarget, 3)
	var other []model.ProbeTarget

	for _, t := range targets {
		c := detectProbeCarrier(t.Name)
		if c != "" {
			byCarrier[c] = append(byCarrier[c], t)
		} else {
			other = append(other, t)
		}
	}

	distinctCarriers := len(byCarrier)
	if distinctCarriers >= 2 || (distinctCarriers == 1 && len(other) == 0) {
		groups := make([]probeCardGroup, 0, 3)
		for _, co := range carrierOrder {
			if list := byCarrier[co.key]; len(list) > 0 {
				groups = append(groups, probeCardGroup{
					key:     co.key,
					name:    co.name,
					targets: list,
				})
			}
		}
		mode := ProbeCardModeCustom
		if distinctCarriers == 3 {
			mode = ProbeCardModeThreeNet
		}
		return mode, groups
	}

	limit := len(targets)
	if limit > maxProbeCardLines {
		limit = maxProbeCardLines
	}
	groups := make([]probeCardGroup, 0, limit)
	for i := 0; i < limit; i++ {
		t := targets[i]
		groups = append(groups, probeCardGroup{
			key:     t.ID,
			name:    t.Name,
			targets: []model.ProbeTarget{t},
		})
	}
	return ProbeCardModeCustom, groups
}

func buildProbeCardLine(ctx context.Context, stmt *sql.Stmt, nodeID string, g probeCardGroup, maxBars int) (model.ProbeCardLine, error) {
	series := make([][]rawProbePoint, 0, len(g.targets))
	maxLen := 0
	totalAll := 0
	failAll := 0
	var succSumAll float64
	succCntAll := 0

	for _, t := range g.targets {
		pts, err := queryRecentProbePoints(ctx, stmt, nodeID, t.ID, maxBars)
		if err != nil {
			return model.ProbeCardLine{}, err
		}
		if len(pts) > maxLen {
			maxLen = len(pts)
		}
		for _, p := range pts {
			totalAll++
			if p.success && p.latencyMs >= 0 {
				succSumAll += p.latencyMs
				succCntAll++
			} else {
				failAll++
			}
		}
		series = append(series, pts)
	}

	line := model.ProbeCardLine{
		Key:       g.key,
		Name:      g.name,
		LatencyMs: -1,
		Bars:      make([]model.ProbeBarSlot, 0, maxLen),
	}
	if totalAll == 0 {
		return line, nil
	}

	line.HasData = true
	line.LossPercent = round1(float64(failAll) / float64(totalAll) * 100)

	// Right-align each target's chronological series so index (maxLen-1) is always the newest reading.
	for slot := 0; slot < maxLen; slot++ {
		offsetFromEnd := maxLen - 1 - slot
		slotTotal := 0
		slotFail := 0
		var slotLatSum float64
		slotSucc := 0

		for _, pts := range series {
			idx := len(pts) - 1 - offsetFromEnd
			if idx < 0 || idx >= len(pts) {
				continue
			}
			slotTotal++
			p := pts[idx]
			if p.success && p.latencyMs >= 0 {
				slotLatSum += p.latencyMs
				slotSucc++
			} else {
				slotFail++
			}
		}
		if slotTotal == 0 {
			continue
		}
		bar := model.ProbeBarSlot{
			LatencyMs:   -1,
			LossPercent: round1(float64(slotFail) / float64(slotTotal) * 100),
		}
		if slotSucc > 0 {
			bar.LatencyMs = round1(slotLatSum / float64(slotSucc))
		}
		line.Bars = append(line.Bars, bar)
	}

	if n := len(line.Bars); n > 0 && line.Bars[n-1].LatencyMs >= 0 {
		line.LatencyMs = line.Bars[n-1].LatencyMs
	} else if succCntAll > 0 {
		line.LatencyMs = round1(succSumAll / float64(succCntAll))
	}
	return line, nil
}

func queryRecentProbePoints(ctx context.Context, stmt *sql.Stmt, nodeID, targetID string, maxBars int) ([]rawProbePoint, error) {
	rows, err := stmt.QueryContext(ctx, nodeID, targetID, maxBars)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	pts := make([]rawProbePoint, 0, maxBars)
	for rows.Next() {
		var p rawProbePoint
		var ok int
		if err := rows.Scan(&p.latencyMs, &ok); err != nil {
			return nil, err
		}
		p.success = ok == 1
		pts = append(pts, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Reverse DESC rows into chronological order (oldest -> newest).
	for i, j := 0, len(pts)-1; i < j; i, j = i+1, j-1 {
		pts[i], pts[j] = pts[j], pts[i]
	}
	return pts, nil
}
